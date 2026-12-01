//go:build windows

package conformance

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsCleanupWaitsForDescendant(t *testing.T) {
	for _, exitCode := range []int{0, 7} {
		t.Run(fmt.Sprintf("wrapper-exit-%d", exitCode), func(t *testing.T) {
			f := newWindowsProcessFixture(t, exitCode)
			f.beginCleanup(func() error { return f.child.finish(5*time.Second, nil) })
			// The ready worker remains blocked on its release handshake while
			// cleanup runs. Returning here would be premature, regardless of outcome.
			select {
			case <-f.done:
				t.Fatalf("cleanup returned before descendant release: %v", f.err)
			case <-time.After(150 * time.Millisecond):
			}
			f.assertRunning(t)
			f.release(t)
			err := f.awaitCleanup(t)
			if exitCode == 0 {
				if err != nil {
					t.Fatalf("graceful cleanup failed: %v", err)
				}
			} else {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != exitCode || err.Error() != f.child.err.Error() {
					t.Fatalf("expected only original wrapper failure, got %v", err)
				}
			}
			f.assertExited(t, 0)
		})
	}
}

func TestWindowsCleanupForcesSurvivingDescendant(t *testing.T) {
	f := newWindowsProcessFixture(t, 7)
	other := newWindowsProcessFixture(t, 0)
	started := time.Now()
	f.beginCleanup(func() error { return f.child.finish(150*time.Millisecond, nil) })
	err := f.awaitCleanup(t)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 || !strings.Contains(err.Error(), "forced cleanup of 1 surviving owned processes") {
		t.Fatalf("missing wrapper failure or forced cleanup evidence: %v", err)
	}
	if time.Since(started) < 150*time.Millisecond {
		t.Fatal("descendant was terminated before its grace period expired")
	}
	f.assertExited(t, 1)
	other.assertRunning(t)
	other.release(t)
	other.beginCleanup(func() error { return other.child.finish(5*time.Second, nil) })
	if err := other.awaitCleanup(t); err != nil {
		t.Fatalf("unrelated job cleanup failed: %v", err)
	}
	other.assertExited(t, 0)
}

func TestWindowsCleanupEmptyJob(t *testing.T) {
	for _, remaining := range []time.Duration{time.Hour, -time.Second} {
		t.Run(remaining.String(), func(t *testing.T) {
			f := newWindowsProcessFixture(t, 0)
			f.release(t)
			f.assertExited(t, 0)
			// Exercise close directly: finish also selects on the wrapper's
			// deadline, which may already be expired in this case.
			f.beginCleanup(func() error {
				f.child.in.Close()
				return f.child.tree.close(time.Now().Add(remaining), nil)
			})
			if err := f.awaitCleanup(t); err != nil {
				t.Fatalf("empty job cleanup failed: %v", err)
			}
		})
	}
}

func TestWindowsCleanupReportsQueryFailure(t *testing.T) {
	// An event is a valid owned handle, but is not a job. Querying it must
	// fail, and close must still release the handle on that error path.
	event, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree := processTree{job: event}
	if err := tree.close(time.Now().Add(time.Second), nil); err == nil || !strings.Contains(err.Error(), "query owned processes") {
		t.Fatalf("missing job query error: %v", err)
	}
	if err := windows.SetEvent(event); !errors.Is(err, windows.ERROR_INVALID_HANDLE) {
		windows.CloseHandle(event)
		t.Fatalf("event handle was not closed: %v", err)
	}
}

func TestWindowsCleanupProcess(t *testing.T) {
	switch os.Getenv("EDITORIUM_WINDOWS_CLEANUP_ROLE") {
	case "wrapper":
		code, err := strconv.Atoi(os.Getenv("EDITORIUM_WINDOWS_CLEANUP_EXIT"))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsCleanupProcess$")
		cmd.Env = append(os.Environ(), "EDITORIUM_WINDOWS_CLEANUP_ROLE=worker")
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmd.Process.Release()
		os.Exit(code)
	case "worker":
		conn, err := net.DialTimeout("tcp", os.Getenv("EDITORIUM_WINDOWS_CLEANUP_ADDRESS"), 10*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintln(conn, os.Getpid()); err != nil {
			t.Fatal(err)
		}
		var release [1]byte
		if _, err := io.ReadFull(conn, release[:]); err != nil || release[0] != 1 {
			t.Fatalf("worker release handshake: %v, %v", release, err)
		}
	default:
		t.Skip("subprocess entry point")
	}
}
