package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/MontFerret/ferretd/client"
)

func TestExternalDaemonOwnershipInVim(t *testing.T) {
	pinned := os.Getenv("EDITORIUM_VIM_DAEMON")
	bridge := os.Getenv("EDITORIUM_VIM_BUILT")
	runtimePath := os.Getenv("EDITORIUM_VIM_RUNTIME")
	if pinned == "" || bridge == "" || runtimePath == "" {
		t.Skip("real Vim runtime inputs are supplied by make test vim")
	}
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vim.fql", "other.fql"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("WAIT(60s)\nRETURN true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	endpoint, token := externalDaemon(t, ctx, pinned)
	owner, err := dialDaemon(ctx, endpoint, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop, done := control()
		defer done()
		_ = owner.conn.Shutdown(stop)
		_ = owner.conn.Close()
	})
	other, err := dialDaemon(ctx, endpoint, token)
	if err != nil {
		t.Fatal(err)
	}
	defer other.conn.Close()
	workspace, err := owner.conn.Workspaces().Open(ctx, directory)
	if err != nil {
		t.Fatal(err)
	}

	session, err := other.conn.Executions().CreateSession(ctx, client.CreateSessionRequest{
		WorkspaceID: workspace.ID, RelativePath: "other.fql", RuntimeName: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	execution, err := other.conn.Executions().CreateExecution(ctx, client.CreateExecutionRequest{SessionID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.conn.Executions().RunExecution(ctx, execution.ID); err != nil {
		t.Fatal(err)
	}

	runExternalVim(t, ctx, directory, runtimePath, bridge, endpoint, token, "registered")
	t.Run("registered symlink alongside physical root", func(t *testing.T) {
		alias := filepath.Join(t.TempDir(), "linked workspace")
		if err := os.Symlink(directory, alias); err != nil {
			if goruntime.GOOS != "windows" {
				t.Fatal(err)
			}
			// A directory junction also preserves the lexical registration, and
			// does not require the Windows symbolic-link privilege.
			if output, junctionErr := exec.CommandContext(ctx, "cmd", "/c", "mklink", "/J", alias, directory).CombinedOutput(); junctionErr != nil {
				t.Fatalf("create directory alias: %v; junction: %v\n%s", err, junctionErr, output)
			}
		}
		linked, err := owner.conn.Workspaces().Open(ctx, alias)
		if err != nil || linked.ID == workspace.ID {
			t.Fatalf("expected a distinct external registration: %+v, %v", linked, err)
		}
		t.Logf("registered alias %q, physical root %q", linked.Root, workspace.Root)
		runExternalVim(t, ctx, alias, runtimePath, bridge, endpoint, token, "registered")
		if err := owner.conn.Workspaces().Close(ctx, linked.ID); err != nil {
			t.Fatal(err)
		}
		// The physical registration still exists. It cannot substitute for the alias.
		runExternalVim(t, ctx, alias, runtimePath, bridge, endpoint, token, "removed")
	})
	got, err := other.conn.Workspaces().Get(ctx, workspace.ID)
	if err != nil || got.ID != workspace.ID {
		t.Fatalf("Vim changed the external workspace: %+v, %v", got, err)
	}
	survivor, err := other.conn.Executions().GetExecution(ctx, execution.ID)
	if err != nil || survivor.State != client.ExecutionStateRunning {
		t.Fatalf("Vim disturbed another client's execution: %+v, %v", survivor, err)
	}
	if err := owner.conn.Workspaces().Close(ctx, workspace.ID); err != nil {
		t.Fatal(err)
	}
	runExternalVim(t, ctx, directory, runtimePath, bridge, endpoint, token, "removed")
	remaining, err := owner.conn.Workspaces().List(ctx)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("Vim recreated an external workspace: %+v, %v", remaining, err)
	}
}

func externalDaemon(t *testing.T, ctx context.Context, executable string) (string, string) {
	t.Helper()
	token := fmt.Sprintf("%x", randomBytes())
	cmd := exec.CommandContext(ctx, executable, "serve", "--endpoint", "tcp://127.0.0.1:0", "--auth-token-env", daemonToken)
	cmd.Env = append(cmd.Environ(), daemonToken+"="+token)
	pipe, err := cmd.StderrPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan daemonReady, 1)
	stopped := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(pipe)
		for scanner.Scan() {
			var event daemonReady
			if json.Unmarshal(scanner.Bytes(), &event) == nil && event.Event == "ferretd.ready" {
				events <- event
			}
		}
		_ = cmd.Wait()
		close(stopped)
	}()
	t.Cleanup(func() {
		select {
		case <-stopped:
		default:
			_ = cmd.Process.Kill()
			<-stopped
		}
	})
	select {
	case event := <-events:
		return event.Endpoint, token
	case <-stopped:
		t.Fatal("external ferretd exited before readiness")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return "", ""
}

func runExternalVim(t *testing.T, ctx context.Context, directory, runtimePath, bridge, endpoint, token, mode string) {
	t.Helper()
	vim := os.Getenv("EDITORIUM_VIM")
	if vim == "" {
		vim = "vim"
	}
	tests := filepath.Join(runtimePath, "test")
	cmd := exec.CommandContext(ctx, vim, "-N", "-u", filepath.Join(tests, "startup.vim"),
		"-U", "NONE", "-i", "NONE", "-n", "-es", "-V1", "-S", filepath.Join(tests, "external.vim"))
	cmd.Dir = directory
	cmd.Env = append(cmd.Environ(), "HOME="+directory, "USERPROFILE="+directory, "EDITORIUM_VIM_RUNTIME="+runtimePath,
		"EDITORIUM_VIM_PACKPATH=", "EDITORIUM_VIM_BUILT="+bridge, "EDITORIUM_VIM_EXTERNAL_ENDPOINT="+endpoint,
		"EDITORIUM_VIM_EXTERNAL_TOKEN="+token, "EDITORIUM_VIM_EXTERNAL_MODE="+mode, "EDITORIUM_VIM_EXTERNAL_ROOT="+directory)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Vim external ownership %s: %v\n%s", mode, err, strings.ReplaceAll(string(output), token, "[redacted]"))
	}
}

func TestOwnedDaemonLossInVim(t *testing.T) {
	pinned := os.Getenv("EDITORIUM_VIM_DAEMON")
	bridge := os.Getenv("EDITORIUM_VIM_BUILT")
	runtimePath := os.Getenv("EDITORIUM_VIM_RUNTIME")
	if pinned == "" || bridge == "" || runtimePath == "" {
		t.Skip("real Vim runtime inputs are supplied by make test vim")
	}
	directory := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	vim := os.Getenv("EDITORIUM_VIM")
	if vim == "" {
		vim = "vim"
	}
	tests := filepath.Join(runtimePath, "test")
	cmd := exec.CommandContext(ctx, vim, "-N", "-u", filepath.Join(tests, "startup.vim"), "-U", "NONE",
		"-i", "NONE", "-n", "-es", "-V1", "-S", filepath.Join(tests, "daemon_loss.vim"))
	cmd.Dir = directory
	cmd.Env = append(cmd.Environ(), "HOME="+directory, "USERPROFILE="+directory, "EDITORIUM_VIM_RUNTIME="+runtimePath,
		"EDITORIUM_VIM_PACKPATH=", "EDITORIUM_VIM_BUILT="+bridge, "EDITORIUM_VIM_DAEMON="+pinned)
	done := make(chan error, 1)
	go func() {
		if output, err := cmd.CombinedOutput(); err != nil {
			done <- fmt.Errorf("%w\n%s", err, output)
			return
		}
		done <- nil
	}()
	marker := filepath.Join(directory, "daemon.pid")
	timer := time.NewTicker(15 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case err := <-done:
			t.Fatalf("Vim exited before reporting a daemon PID: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-timer.C:
			data, err := os.ReadFile(marker)
			if err != nil {
				continue
			}
			var pid int
			if _, err := fmt.Sscan(string(data), &pid); err != nil || pid <= 1 {
				continue
			}
			process, err := os.FindProcess(pid)
			if err != nil {
				t.Fatal(err)
			}
			if err := process.Kill(); err != nil {
				_ = process.Release()
				t.Fatal(err)
			}
			_ = process.Release()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			return
		}
	}
}
