package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MontFerret/ferretd/client"
)

func TestProtocol(t *testing.T) {
	input := strings.NewReader("{\"v\":2,\"id\":1,\"method\":\"unknown\"}\n{\"v\":2,\"id\":2,\"method\":\"shutdown\"}\n")
	var stream bytes.Buffer
	if err := serve(t.Context(), input, &stream); err != nil {
		t.Fatal(err)
	}
	decode := json.NewDecoder(&stream)
	for _, want := range []message{{Event: "ready"}, {ID: 1, Error: "unknown Vim bridge method"}, {ID: 2}} {
		var got message
		if err := decode.Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.Version != protocolVersion || got.Event != want.Event || got.ID != want.ID || !strings.Contains(got.Error, want.Error) {
			t.Fatalf("message %+v, expected %+v", got, want)
		}
	}
}

func TestProtocolRejectsMalformedAndOversizedFrames(t *testing.T) {
	for _, input := range []string{"{not json}\n", "{\"v\":1,\"id\":1}\n", strings.Repeat("x", frameLimit+2)} {
		if err := serve(t.Context(), strings.NewReader(input), &bytes.Buffer{}); err == nil {
			t.Fatal("invalid input was accepted")
		}
	}
}

func TestBoundedStructuredOutput(t *testing.T) {
	value := []byte("{\"types\":[null, false, 1234567890123456789, \"42\"]}")
	rendered, truncated := renderValue(value, "application/json")
	if truncated || !json.Valid([]byte(rendered)) || !strings.Contains(rendered, "1234567890123456789") {
		t.Fatalf("structured value changed: %q, truncated=%v", rendered, truncated)
	}
	cancelled := executionResult(client.Execution{State: client.ExecutionStateCancelled})
	if cancelled.Outcome != "cancelled" || cancelled.CancellationPending {
		t.Fatalf("confirmed cancellation: %+v", cancelled)
	}
	_, truncated = renderValue(bytes.Repeat([]byte{'&'}, resultLimit+1), "")
	if !truncated {
		t.Fatal("oversize result was not reported as truncated")
	}
}
