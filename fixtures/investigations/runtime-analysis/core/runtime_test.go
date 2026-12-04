// Standalone investigation. Run with the wire-host fixture's module (see the evidence guide).
package investigation_test

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/MontFerret/api"
	"github.com/MontFerret/api/diagnostics"
	apisource "github.com/MontFerret/api/source"
	"github.com/MontFerret/ferret/v2"
	"github.com/MontFerret/ferret/v2/pkg/compiler"
	"github.com/MontFerret/ferret/v2/pkg/runtime"
	"github.com/MontFerret/ferret/v2/pkg/source"
	"github.com/MontFerret/ferret/v2/pkg/vm"
	"github.com/MontFerret/ferret/v2/uapi"
	"github.com/MontFerret/wire/client"
	"github.com/MontFerret/wire/pkg/failure"
	"github.com/MontFerret/wire/server"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

func closeAfter(t *testing.T, owner io.Closer) {
	t.Helper()
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
}

// Use the production gRPC codecs, handlers, handshake and client over a local pipe.
func overWire(t *testing.T, host api.Runtime) api.Runtime {
	t.Helper()
	srv, err := server.New(host)
	if err != nil {
		t.Fatal(err)
	}
	listener := bufconn.Listen(1 << 20)
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- srv.Serve(ctx, listener) }()
	t.Cleanup(func() {
		cancel()
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := srv.Shutdown(cleanup); err != nil {
			t.Error(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-cleanup.Done():
			t.Error(cleanup.Err())
		}
	})
	transport, err := grpc.NewClient("passthrough:///investigation",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	closeAfter(t, transport)
	budget, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	binding, err := client.From(budget, transport)
	if err != nil {
		t.Fatal(err)
	}
	closeAfter(t, binding)
	return binding
}

func TestRuntimeAnalysis(t *testing.T) {
	_, file, _, _ := goruntime.Caller(0)
	fixture, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../conformance/execution/wire.fql"))
	if err != nil {
		t.Fatal(err)
	}
	app, err := ferret.New(ferret.WithFunctionsRegistrar(func(ns runtime.Namespace) {
		ns.Namespace("DEMO").Function().A1().Add("IDENTITY", func(_ context.Context, value runtime.Value) (runtime.Value, error) {
			return value, nil
		})
	}))
	if err != nil {
		t.Fatal(err)
	}
	closeAfter(t, app)
	base, err := ferret.New()
	if err != nil {
		t.Fatal(err)
	}
	closeAfter(t, base)
	if !app.Functions().A1().Has("DEMO::IDENTITY") || base.Functions().Has("DEMO::IDENTITY") {
		t.Fatal("unexpected DEMO::IDENTITY registration in App or Default")
	}
	parse, err := compiler.New()
	if err != nil {
		t.Fatal(err)
	}
	host := uapi.Wrap(app, "fixture")
	wire := overWire(t, host)
	for _, sample := range []struct {
		name, text, identity, defaultResult, appResult string
		argc                                           int
	}{
		{"standard", "RETURN math::abs(-1)", "math::abs", "1", "1", 1},
		{"registered", strings.TrimSpace(string(fixture)), "demo::identity", "unresolved function", "73", 1},
		{"missing", "RETURN DEMO::MISSING(73)", "demo::missing", "unresolved function", "unresolved function", 1},
		{"wrong-arity", "RETURN DEMO::IDENTITY(73, 74)", "demo::identity", "unresolved function", "invalid number of arguments", 2},
		{"incomplete", "RETURN (", "", "", "", 0},
	} {
		t.Run(sample.name, func(t *testing.T) {
			snap, err := parse.Analyze(source.New("overlay.fql", sample.text))
			if snap == nil {
				t.Fatalf("missing partial analysis: %v", err)
			}
			t.Logf("analysis: diagnostics=%d calls=%d error=%v", len(snap.Diagnostics()), len(snap.Calls()), err)
			calls := snap.Calls()
			incomplete := sample.identity == ""
			if incomplete {
				if err == nil || len(snap.Diagnostics()) != 1 || len(calls) != 0 {
					t.Fatal("expected one recovery diagnostic on partial source")
				}
			} else if err != nil || len(snap.Diagnostics()) != 0 || len(calls) != 1 {
				t.Fatal("expected one host call without source diagnostics")
			}
			for _, call := range calls {
				if call.Identity != sample.identity || call.Kind != compiler.CallKindHost || call.Target != 0 || len(call.ArgumentSpans) != sample.argc {
					t.Fatalf("unexpected call %+v", call)
				}
				t.Logf("call=%s host=%t target=%d argc=%d", call.Identity, call.Kind == compiler.CallKindHost, call.Target, len(call.ArgumentSpans))
			}
			for _, target := range []struct {
				name string
				rt   api.Runtime
				want string
			}{{"default", uapi.Wrap(base, "fixture"), sample.defaultResult}, {"app", host, sample.appResult}, {"app-wire", wire, sample.appResult}} {
				t.Run(target.name, func(t *testing.T) {
					stage, outcome, err := execute(t, target.rt, api.NewSource("overlay.fql", sample.text))
					t.Logf("%s: output=%q err=%v", stage, outcome, err)
					if incomplete {
						var details diagnostics.Diagnostics
						var remote *client.Error
						if errors.As(err, &remote) {
							details = remote.Diagnostics
						} else {
							errors.As(err, &details)
						}
						if stage != "compile" || len(details) != 1 {
							t.Fatalf("missing portable syntax diagnostic: %+v", details)
						}
						d := details[0]
						wantRange := apisource.Range{
							Location: apisource.Location{SourceName: "overlay.fql", Position: apisource.Position{Line: 1, Column: 9}},
							Span:     apisource.Span{Start: 8, End: 8},
						}
						if d.Kind != "SyntaxError" || d.Message != "Unclosed parenthesized expression" || d.Source != api.NewSource("overlay.fql", sample.text) ||
							len(d.Annotations) != 1 || d.Annotations[0].Range != wantRange {
							t.Fatalf("incomplete source diagnostic mismatch: %#v", d)
						}
						t.Logf("diagnostic: kind=%s message=%s range=%+v", d.Kind, d.Message, d.Annotations[0].Range)
						return
					}
					if stage != "collect" {
						t.Fatalf("unexpected failure at %s", stage)
					}
					if target.want == "1" || target.want == "73" {
						if err != nil || outcome != target.want {
							t.Fatalf("want output %q", target.want)
						}
					} else {
						checkTerminalDiagnostic(t, err, target.name == "app-wire", target.want)
					}
				})
			}
		})
	}
}

func checkTerminalDiagnostic(t *testing.T, err error, wire bool, message string) {
	t.Helper()
	var details diagnostics.Diagnostics
	if wire {
		var remote *failure.Failure
		if !errors.As(err, &remote) || remote.Category != failure.CategoryExecution {
			t.Fatalf("expected a Wire execution failure: %v", err)
		}
		details = remote.Diagnostics
	} else if !errors.As(err, &details) {
		t.Fatalf("missing portable terminal diagnostic: %v", err)
	}
	kind := diagnostics.Kind("UnresolvedSymbol")
	if message == "invalid number of arguments" {
		kind = "ArityError"
	}
	if len(details) != 1 || details[0].Kind != kind || details[0].Message != message {
		t.Fatalf("expected %s (%s), got %#v", kind, message, details)
	}
	t.Logf("terminal diagnostic: %s (%s)", kind, message)
}

func execute(t *testing.T, rt api.Runtime, src api.Source) (string, string, error) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	plan, err := rt.Compile(ctx, src)
	if err != nil {
		return "compile", "", err
	}
	closeAfter(t, plan)
	session, err := plan.NewSession(ctx)
	if err != nil {
		return "open", "", err
	}
	closeAfter(t, session)
	output, err := session.Run(ctx)
	if err != nil {
		return "run", "", err
	}
	content, err := output.Collect(ctx)
	if content == nil || err != nil {
		return "collect", "", errors.Join(err, output.Close())
	}
	return "collect", string(content.Data), output.Close()
}

// One native plan can execute with different effective registrations.
func TestNativeSessionRegistration(t *testing.T) {
	eng, err := ferret.New()
	if err != nil {
		t.Fatal(err)
	}
	closeAfter(t, eng)
	plan, err := eng.Compile(t.Context(), source.New("session.fql", "RETURN PROBE_ONLY()"))
	if err != nil {
		t.Fatal(err)
	}
	closeAfter(t, plan)
	for _, value := range []runtime.Int{31, 47} {
		override := vm.WithFunctionsRegistrar(func(defs runtime.FunctionDefs) {
			defs.A0().Add("PROBE_ONLY", func(context.Context) (runtime.Value, error) { return value, nil })
		})
		session, err := plan.NewSession(t.Context(), ferret.WithEnvironmentOptions(override))
		if err != nil {
			t.Fatal(err)
		}
		closeAfter(t, session)
		out, err := session.Run(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		closeAfter(t, out)
		content, err := out.Collect(t.Context())
		if err != nil || content == nil || string(content.Data) != value.String() {
			t.Fatalf("session result %+v: %v", content, err)
		}
		t.Logf("PROBE_ONLY() = %s; engine registry contains symbol = %t", content.Data, eng.Functions().Has("PROBE_ONLY"))
	}
	if eng.Functions().Has("PROBE_ONLY") {
		t.Fatal("session registration reached engine registry")
	}
	stage, _, err := execute(t, uapi.Wrap(eng, "fixture"), api.NewSource("session.fql", "RETURN PROBE_ONLY()"))
	if stage != "collect" || err == nil || !strings.Contains(err.Error(), "unresolved function") {
		t.Fatalf("plain UAPI session: %s: %v", stage, err)
	}
}
