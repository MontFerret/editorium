package conformance

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func testBridge(t *testing.T) (*bridge, net.Conn) {
	t.Helper()
	runner, driver := net.Pipe()
	b := newBridge(runner, bufio.NewScanner(runner), io.Discard)
	t.Cleanup(func() { driver.Close(); b.close() })
	return b, driver
}

func TestEarlyEventAndRequestFailure(t *testing.T) {
	b, driver := testBridge(t)
	go func() {
		enc := json.NewEncoder(driver)
		enc.Encode(map[string]any{"event": "stopped", "session": "previous", "data": 99})
		enc.Encode(map[string]any{"event": "stopped", "session": "current", "data": 41})
		var req struct{ ID uint64 }
		json.NewDecoder(driver).Decode(&req)
		enc.Encode(map[string]any{"id": req.ID, "error": "no active frame"})
	}()
	if err := b.call(t.Context(), "locals", nil, nil); err == nil || !strings.Contains(err.Error(), "locals: no active frame") {
		t.Fatal(err)
	}
	var value int
	if err := b.event(t.Context(), 0, "stopped", "current", &value); err != nil || value != 41 {
		t.Fatal(err, value)
	}
}
func TestMissingEventDeadline(t *testing.T) {
	b, _ := testBridge(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := b.event(ctx, 0, "adapterExit", "active", nil); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "adapterExit") {
		t.Fatal(err)
	}
}
func TestDisconnectWakesRequestAndEvent(t *testing.T) {
	b, driver := testBridge(t)
	go func() { var msg message; json.NewDecoder(driver).Decode(&msg); driver.Close() }()
	if err := b.call(t.Context(), "launch", nil, nil); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if err := b.event(t.Context(), 0, "stopped", "x", nil); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}
func TestCaseSelection(t *testing.T) {
	for filter, want := range map[string]bool{"": true, "debugger": true, "debugger.wire": true, CaseID: true, "debug": false, "debugger.": false, "unimplemented": false} {
		if Matches(filter) != want {
			t.Errorf("selector %q: want %t", filter, want)
		}
	}
}

func TestMissingRequiredOperationFailsHandshake(t *testing.T) {
	runner, driver := net.Pipe()
	defer runner.Close()
	defer driver.Close()
	go func() {
		enc := json.NewEncoder(driver)
		enc.Encode(greeting{Token: "fixture", Editor: "test", Version: "1", Protocol: 1})
		var req struct {
			ID     uint64
			Method string
		}
		if json.NewDecoder(driver).Decode(&req) == nil && req.Method == "shutdown" {
			enc.Encode(map[string]any{"id": req.ID, "result": nil})
		}
	}()
	_, _, err := acceptDriver(runner, "fixture", "test", io.Discard, operations)
	if err == nil || !strings.Contains(err.Error(), "required driver operation missing: open") {
		t.Fatal(err)
	}
}

func TestCancelledRequestDisconnectsDriver(t *testing.T) {
	b, driver := testBridge(t)
	ctx, cancel := context.WithCancel(t.Context())
	blocked := make(chan struct{})
	go func() {
		var req message
		json.NewDecoder(driver).Decode(&req)
		cancel()
		var buf [1]byte
		if _, err := driver.Read(buf[:]); errors.Is(err, io.EOF) {
			close(blocked)
		}
	}()
	if err := b.call(ctx, "launch", nil, nil); err == nil {
		t.Fatal("cancelled launch passed")
	}
	select {
	case <-blocked:
	case <-time.After(time.Second):
		t.Fatal("driver did not receive EOF on cancellation")
	}
}
