//go:build !windows

package conformance

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCleanupFindsWorkerAfterWrapperAndGroupLeaderExit(t *testing.T) {
	if dir := os.Getenv("EDITORIUM_GROUP_TEST_DIR"); dir != "" {
		leader := exec.Command("sh", "-c", `sleep 60 & echo "$!" > "$1"`, "sh", filepath.Join(dir, "worker"))
		leader.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := leader.Start(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "group"), []byte(strconv.Itoa(leader.Process.Pid)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := leader.Wait(); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	other := exec.Command("sleep", "60")
	other.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	cmd := exec.Command(os.Args[0], "-test.run=^TestCleanupFindsWorkerAfterWrapperAndGroupLeaderExit$")
	cmd.Env = append(os.Environ(), "EDITORIUM_GROUP_TEST_DIR="+dir)
	p, err := startChild(cmd)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
		if p.err != nil {
			t.Fatal(p.err)
		}
	case <-time.After(10 * time.Second):
		p.tree.kill()
		t.Fatal("wrapper did not exit")
	}
	readID := func(file string) int {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || n <= 1 {
			t.Fatalf("invalid %s %q", file, b)
		}
		return n
	}
	group, worker := readID("group"), readID("worker")
	t.Cleanup(func() { syscall.Kill(-group, syscall.SIGKILL) })
	if actual, err := syscall.Getpgid(worker); err != nil || actual != group || actual == p.tree.group {
		t.Fatalf("worker group %d, expected detached group %d: %v", actual, group, err)
	}
	err = p.finish(100*time.Millisecond, func() ([]int, error) { return []int{group}, nil })
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("forced cleanup of surviving process group %d", group)) {
		t.Fatalf("missing forced cleanup evidence: %v", err)
	}
	if err := syscall.Kill(-group, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("worker group survived: %v", err)
	}
	if err := other.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("unrelated process was terminated: %v", err)
	}
}
