package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDebugControlAndInspectionOrdering(t *testing.T) {
	var log bytes.Buffer
	s := &debugSession{
		manager: newRuntime(&output{w: &log}), id: 1, thread: 1,
		state: "suspended", generation: 1, frame: 5, frames: map[int]bool{5: true},
		pending: make(map[int]debugPending), transport: &debugTransport{writes: make(chan []byte, 16)},
	}
	defer s.manager.cancel()
	cmd := debugCommand{id: 10, debugOperation: debugOperation{Action: "variables", Frame: 5, Generation: 1, View: "variables", Reference: 6, Count: 100}}
	if err := s.command(cmd); err != nil {
		t.Fatal(err)
	}
	readSeq := s.sequence
	step := debugCommand{id: 11, debugOperation: debugOperation{Action: "next", Generation: 1}}
	if err := s.command(step); err != nil {
		t.Fatal(err)
	}
	stepSeq := s.sequence
	if err := s.command(step); err == nil {
		t.Fatal("overlapping step admitted")
	}
	if _, ok := s.pending[readSeq]; ok || !strings.Contains(log.String(), "inspection expired") {
		t.Fatal("old inspection was not retired")
	}
	stopped := dapPacket{Type: "event", Event: "stopped", Body: json.RawMessage(`{"threadId":1,"reason":"step"}`)}
	if err := s.receive(stopped); err != nil {
		t.Fatal(err)
	}
	if err := s.receive(stopped); err != nil {
		t.Fatal(err)
	}
	if s.generation != 2 {
		t.Fatalf("duplicate stop advanced to generation %d", s.generation)
	}
	for _, packet := range []dapPacket{
		{Type: "response", RequestSeq: stepSeq, Command: "next", Success: true},
		{Type: "response", RequestSeq: readSeq, Command: "variables", Success: true, Body: json.RawMessage(`{"variables":["obsolete"]}`)},
		{Type: "event", Event: "continued"},
	} {
		if err := s.receive(packet); err != nil {
			t.Fatal(err)
		}
	}
	if s.state != "suspended" || strings.Contains(log.String(), "obsolete") {
		t.Fatalf("late completion changed inspection: %s", log.String())
	}
}

func TestDebugPageDeadlineCancelsOnlyExpiredRead(t *testing.T) {
	var log bytes.Buffer
	s := &debugSession{manager: newRuntime(&output{w: &log}), sequence: 2, transport: &debugTransport{writes: make(chan []byte, 2)}, pending: map[int]debugPending{
		1: {command: "variables", reply: 8, generation: 1, deadline: time.Unix(10, 0)},
		2: {command: "evaluate", reply: 9, generation: 1, deadline: time.Unix(20, 0)},
	}}
	defer s.manager.cancel()
	if err := s.expireRequests(time.Unix(15, 0)); err != nil {
		t.Fatal(err)
	}
	var cancel struct {
		Command   string
		Arguments struct{ RequestID int }
	}
	if err := json.Unmarshal(<-s.transport.writes, &cancel); err != nil {
		t.Fatal(err)
	}
	if cancel.Command != "cancel" || cancel.Arguments.RequestID != 1 || s.pending[2].reply != 9 || !strings.Contains(log.String(), "timed out waiting for variables") {
		t.Fatalf("incorrect timeout: %+v, %s", cancel, log.String())
	}
}
