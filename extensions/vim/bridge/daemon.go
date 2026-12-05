package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MontFerret/ferretd/client"
)

const daemonToken = "EDITORIUM_VIM_OWNED_TOKEN"

var errReapedChild = errors.New("ferretd exited unsuccessfully")

type daemon struct {
	conn    *client.Client
	info    client.ServerInfo
	process *ownedProcess

	workspaces sync.Mutex
	registered map[string]client.Workspace
}

type daemonReady struct {
	Event, Endpoint, Version string
	PID                      int
}

type ownedProcess struct {
	input io.WriteCloser
	done  chan struct{}
	err   error

	mu         sync.Mutex
	pid        int
	diagnostic string
}

func startDaemon(ctx context.Context, config settings) (_ *daemon, err error) {
	if config.Endpoint != "" {
		token := ""
		if config.TokenEnv != "" {
			token = os.Getenv(config.TokenEnv)
			if token == "" {
				return nil, fmt.Errorf("daemon token environment variable %s is empty", config.TokenEnv)
			}
		}
		return dialDaemon(ctx, config.Endpoint, token)
	}

	if config.Executable == "" {
		return nil, errors.New("ferretd is missing; install a runtime ZIP or set g:ferret.daemon_path")
	}
	token := hex.EncodeToString(randomBytes())
	process, ready, err := launchDaemon(ctx, config, token)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, process.stop())
		}
	}()
	if config.Bundled && (bundledVersion == "" || ready.Version != bundledVersion) {
		return nil, fmt.Errorf("bundled ferretd version %q, expected %q", ready.Version, bundledVersion)
	}
	result, err := dialDaemon(ctx, ready.Endpoint, token)
	if err != nil {
		return nil, err
	}
	if result.info.Version != ready.Version {
		_ = result.conn.Close()
		return nil, errors.New("ferretd version differs between readiness and API negotiation")
	}
	result.process = process
	return result, nil
}

func dialDaemon(ctx context.Context, endpointText, token string) (*daemon, error) {
	endpoint, err := client.ParseEndpoint(endpointText)
	if err != nil {
		return nil, err
	}
	options := []client.Option{client.WithEndpoint(endpoint)}
	if token != "" {
		options = append(options, client.WithBearerToken(token))
	}
	conn, err := client.Dial(ctx, options...)
	if err != nil {
		return nil, fmt.Errorf("ferretd connection to %s: %w", endpoint, err)
	}
	info, err := conn.Info(ctx)
	if err == nil && (info.APIVersion.Major != 1 || info.APIVersion.Minor < 4 || info.InstanceID == "" || info.Version == "") {
		err = fmt.Errorf("ferretd API %d.%d (%s) is incompatible; Vim requires API 1.4 or later in major 1",
			info.APIVersion.Major, info.APIVersion.Minor, info.Version)
	}
	if err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return &daemon{conn: conn, info: info, registered: make(map[string]client.Workspace)}, nil
}

func randomBytes() []byte {
	data := make([]byte, 32)
	_, _ = rand.Read(data) // crypto/rand.Read terminates the process on failure.
	return data
}

func launchDaemon(ctx context.Context, config settings, token string) (*ownedProcess, daemonReady, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, daemonReady{}, err
	}
	args := []string{"supervise", config.Executable, "serve", "--endpoint", "tcp://127.0.0.1:0", "--auth-token-env", daemonToken}
	if config.ConfigPath != "" {
		args = append(args, "--runtime-config", config.ConfigPath)
	}
	cmd := exec.Command(self, args...)
	cmd.Env = append(cmd.Environ(), daemonToken+"="+token)
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, daemonReady{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = input.Close()
		return nil, daemonReady{}, err
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		_ = stderr.Close()
		return nil, daemonReady{}, err
	}
	process := &ownedProcess{input: input, done: make(chan struct{})}
	ready := make(chan daemonReady, 1)
	go process.collect(cmd, stderr, token, ready)
	select {
	case record := <-ready:
		return process, record, nil
	case <-ctx.Done():
		err = errors.Join(ctx.Err(), process.stop())
	case <-process.done:
		err = errors.Join(errors.New("ferretd exited before readiness"), process.err)
	}
	return nil, daemonReady{}, fmt.Errorf("ferretd terminated or failed to become ready: %s: %w", process.details(), err)
}

func (p *ownedProcess) collect(cmd *exec.Cmd, stderr io.Reader, token string, ready chan<- daemonReady) {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 4096), frameLimit)
	var pending daemonReady
	announced := false
	for scanner.Scan() {
		line := scanner.Text()
		var record daemonReady
		switch {
		case json.Unmarshal(scanner.Bytes(), &record) == nil && record.Event == "ferretd.ready":
			pending = record
		case record.Event == "vim.daemon.pid":
			p.mu.Lock()
			p.pid = record.PID
			p.mu.Unlock()
		default:
			p.mu.Lock()
			text := p.diagnostic + "\n" + strings.ReplaceAll(line, token, "[redacted]")
			if len(text) > 4096 {
				text = text[len(text)-4096:]
			}
			p.diagnostic = strings.TrimSpace(boundedText(text, 4096))
			p.mu.Unlock()
		}
		if !announced && p.pid > 0 && pending.Endpoint != "" && pending.Version != "" {
			announced = true
			ready <- pending
		}
	}
	if scanner.Err() != nil {
		// Keep draining so an oversized diagnostic cannot wedge the child.
		_, _ = io.Copy(io.Discard, stderr)
	}
	waitErr := cmd.Wait()
	if exit, ok := waitErr.(*exec.ExitError); ok && exit.ExitCode() == reapedChildExit && scanner.Err() == nil {
		waitErr = errReapedChild
	}
	p.err = errors.Join(scanner.Err(), waitErr)
	close(p.done)
}

func (p *ownedProcess) details() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.diagnostic
}

func (p *ownedProcess) stop() error {
	_ = p.input.Close()
	select {
	case <-p.done:
		if p.err != nil {
			if diagnostic := p.details(); diagnostic != "" {
				return fmt.Errorf("%w: %s", p.err, diagnostic)
			}
		}
		return p.err
	case <-time.After(8 * time.Second):
		return errors.New("owned ferretd did not exit after its supervisor closed")
	}
}

func (d *daemon) close(replacing bool) error {
	if d == nil {
		return nil
	}
	var err error
	if d.process != nil {
		select {
		case <-d.process.done:
		default:
			ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
			err = d.conn.Shutdown(ctx)
			cancel()
			select {
			case <-d.process.done:
			case <-time.After(controlTimeout):
				replacing = false // parent EOF will initiate supervisor fallback
			}
		}
		stopErr := d.process.stop()
		// A lost Wire host can make ferretd report an error while releasing
		// the runtime. Once the child is reaped, Reload can start its successor.
		if replacing && err == nil && errors.Is(stopErr, errReapedChild) {
			fmt.Fprintln(os.Stderr, "Previous ferretd exited with a warning:", stopErr)
			stopErr = nil
		}
		err = errors.Join(err, stopErr)
	}
	return errors.Join(err, d.conn.Close())
}

func supervise(args []string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stderr = os.Stderr
	release, err := startOwned(cmd)
	if err != nil {
		return err
	}
	defer release()
	fmt.Fprintln(os.Stderr, `{"event":"vim.daemon.pid","pid":`+strconv.Itoa(cmd.Process.Pid)+"}")
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	parentClosed := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(parentClosed)
	}()
	select {
	case err := <-done:
		return err
	case <-parentClosed:
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case err := <-done:
			return err
		case <-time.After(controlTimeout):
			err := cmd.Process.Kill()
			return errors.Join(errors.New("forced termination of owned ferretd"), err, <-done)
		}
	}
}
