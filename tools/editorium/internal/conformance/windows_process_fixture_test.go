//go:build windows

package conformance

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The wrapper exits without waiting for its worker. The worker stays alive
// until the test releases it over the connection, or the job terminates it.
type windowsProcessFixture struct {
	child  *child
	peer   net.Conn
	worker windows.Handle
	done   chan struct{}
	err    error
}

func newWindowsProcessFixture(t *testing.T, exitCode int) *windowsProcessFixture {
	t.Helper()
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := listener.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsCleanupProcess$")
	cmd.Env = append(os.Environ(),
		"EDITORIUM_WINDOWS_CLEANUP_ROLE=wrapper",
		"EDITORIUM_WINDOWS_CLEANUP_ADDRESS="+listener.Addr().String(),
		"EDITORIUM_WINDOWS_CLEANUP_EXIT="+strconv.Itoa(exitCode))
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	p, err := startChild(cmd)
	if err != nil {
		t.Fatal(err)
	}
	f := &windowsProcessFixture{child: p}
	t.Cleanup(func() { f.cleanup(t) })
	f.peer, err = listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.peer.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var pid uint32
	if _, err := fmt.Fscanln(f.peer, &pid); err != nil {
		t.Fatal(err)
	}
	f.worker, err = windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		t.Fatal("wrapper did not exit")
	}
	f.assertRunning(t)
	return f
}

func (f *windowsProcessFixture) beginCleanup(cleanup func() error) {
	f.done = make(chan struct{})
	go func() {
		f.err = cleanup()
		close(f.done)
	}()
}

func (f *windowsProcessFixture) awaitCleanup(t *testing.T) error {
	t.Helper()
	select {
	case <-f.done:
		return f.err
	case <-time.After(15 * time.Second):
		t.Fatal("cleanup did not finish within its bounded deadline")
		return nil
	}
}

func (f *windowsProcessFixture) release(t *testing.T) {
	t.Helper()
	if _, err := f.peer.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
}

func (f *windowsProcessFixture) assertRunning(t *testing.T) {
	t.Helper()
	status, err := windows.WaitForSingleObject(f.worker, 0)
	if err != nil || status != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("worker is not running: status %d, error %v", status, err)
	}
}

func (f *windowsProcessFixture) assertExited(t *testing.T, want uint32) {
	t.Helper()
	status, err := windows.WaitForSingleObject(f.worker, 5000)
	if err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("worker did not exit: status %d, error %v", status, err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(f.worker, &code); err != nil || code != want {
		t.Fatalf("worker exit code %d, want %d: %v", code, want, err)
	}
}

func (f *windowsProcessFixture) cleanup(t *testing.T) {
	t.Helper()
	if f.worker != 0 {
		defer windows.CloseHandle(f.worker)
	}
	if f.peer != nil {
		f.peer.Close()
	}
	if f.done == nil {
		f.beginCleanup(func() error { return f.child.finish(0, nil) })
	}
	f.awaitCleanup(t)
}
