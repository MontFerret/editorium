package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFailedAssertionCleansUpAttempt(t *testing.T) {
	if os.Getenv("EDITORIUM_TEST_WRONG_DOCUMENT") == "1" {
		serveWrongDocument(t)
		return
	}
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "fixtures"), os.DirFS("../../../../fixtures")); err != nil {
		t.Fatal(err)
	}
	var environment string
	var peer *exec.Cmd
	target := Target{Root: root, Editor: "peer", Prepare: func(_ context.Context, tmp string) (Host, error) {
		environment = tmp
		peer = exec.Command(os.Args[0], "-test.run=^TestFailedAssertionCleansUpAttempt$")
		peer.Env = append(os.Environ(), "EDITORIUM_TEST_WRONG_DOCUMENT=1")
		// This peer never launches an editor. Use the real fixture as its
		// matching Go build-information input.
		binary := filepath.Join(tmp, "wire-host")
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		return Host{Command: peer, Daemon: binary}, nil
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	evidence, err := Run(ctx, target, Select(CaseID)[0])
	if err == nil || !strings.Contains(err.Error(), "wrong.fql") {
		t.Fatalf("expected the failed open assertion: %v", err)
	}
	var r result
	data, err := os.ReadFile(filepath.Join(evidence, "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if r.Outcome != "failed" || r.FailurePhase != "open" || !strings.Contains(r.Error, "wrong.fql") ||
		r.Cleanup["bridge"] != "closed" || r.Cleanup["temporary environment"] != "closed" || len(r.Cleanup) != 4 {
		t.Fatalf("lost failure or cleanup evidence: %+v", r)
	}
	for resource, status := range r.Cleanup {
		if status != "closed" {
			t.Errorf("%s: %s", resource, status)
		}
	}
	if peer.ProcessState == nil || !peer.ProcessState.Success() {
		t.Fatalf("peer did not receive shutdown and exit cleanly: %v", peer.ProcessState)
	}
	if _, err = os.Stat(environment); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temporary environment survived: %v", err)
	}
	wire, err := os.ReadFile(filepath.Join(evidence, "wire.log"))
	if err != nil || !bytes.Contains(wire, []byte(`"event":"engineClosed"`)) {
		t.Fatalf("fixture did not close its engine: %s (%v)", wire, err)
	}
	var ready wireEvent
	if err := json.NewDecoder(bytes.NewReader(wire)).Decode(&ready); err != nil || ready.Event != "ready" || ready.Endpoint == "" {
		t.Fatalf("missing Wire endpoint: %+v (%v)", ready, err)
	}
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(ready.Endpoint, "tcp://"), time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("Wire fixture is still accepting connections after cleanup")
	}
}

func serveWrongDocument(t *testing.T) {
	conn, err := net.DialTimeout("tcp", os.Getenv("EDITORIUM_BRIDGE"), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	enc, dec := json.NewEncoder(conn), json.NewDecoder(conn)
	if err = enc.Encode(greeting{Token: os.Getenv("EDITORIUM_TOKEN"), Editor: "peer", Protocol: 1, Version: "test", Operations: operations}); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"open", "shutdown"} {
		var request struct {
			ID     uint64
			Method string
		}
		if err = dec.Decode(&request); err != nil || request.Method != method {
			t.Fatalf("expected %s: %+v (%v)", method, request, err)
		}
		if err = enc.Encode(map[string]any{"id": request.ID, "result": map[string]string{"path": "wrong.fql"}}); err != nil {
			t.Fatal(err)
		}
	}
}
