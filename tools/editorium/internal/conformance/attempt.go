package conformance

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

type Target struct {
	Root, Editor, DaemonVersion, Revision string
	Prepare                               func(context.Context, string) (Host, error)
}

type Host struct {
	Command      *exec.Cmd
	Daemon       string
	LogDirectory string // integration-owned path or glob inside this attempt
	// Unix process groups created by this harness after startup, including
	// groups whose original leader has already exited.
	DetachedGroups func() ([]int, error)
}

type result struct {
	Case, Editor, EditorVersion, DaemonVersion, Revision, Platform string
	Outcome, FailurePhase, Error, Evidence                         string
	Contracts                                                      []string
	Cleanup                                                        map[string]string
	ElapsedMS                                                      int64
	Executions                                                     []*executionEvidence `json:",omitempty"`
	Runtime                                                        *runtimeEvidence     `json:",omitempty"`
	Debugger                                                       *debugEvidence       `json:",omitempty"`
}

func Run(ctx context.Context, target Target, scenario Case) (evidence string, err error) {
	base := filepath.Join(target.Root, ".dist", "conformance")
	if err = os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	evidence, err = os.MkdirTemp(base, target.Editor+"-")
	if err != nil {
		return "", err
	}
	r := result{Case: scenario.ID, Editor: target.Editor, DaemonVersion: target.DaemonVersion, Revision: target.Revision, Platform: runtime.GOOS + "/" + runtime.GOARCH, Evidence: evidence}
	r.Contracts = scenario.contracts
	r.Cleanup = make(map[string]string)
	cleanup := func(resource string, problem error) {
		if problem == nil {
			r.Cleanup[resource] = "closed"
			return
		}
		r.Cleanup[resource] = problem.Error()
		err = errors.Join(err, fmt.Errorf("%s cleanup: %w", resource, problem))
	}
	phase := "prepare"
	start := time.Now()
	defer func() {
		r.ElapsedMS = time.Since(start).Milliseconds()
		r.Outcome = "passed"
		if err != nil {
			r.Outcome = "failed"
			r.FailurePhase = phase
			r.Error = err.Error()
		}
		data, enc := json.MarshalIndent(r, "", "  ")
		err = errors.Join(err, enc, os.WriteFile(filepath.Join(evidence, "result.json"), data, 0600))
	}()
	// Darwin's per-user temporary path can leave too little room for Electron's Unix socket.
	parent := os.TempDir()
	if runtime.GOOS == "darwin" {
		parent = "/tmp"
	}
	tmp, e := os.MkdirTemp(parent, "editorium-conformance-")
	if e != nil {
		return evidence, e
	}
	defer func(path string) { cleanup("temporary environment", os.RemoveAll(path)) }(tmp)
	tmp, e = filepath.EvalSymlinks(tmp)
	if e != nil {
		return evidence, e
	}
	workspace := filepath.Join(tmp, "workspace")
	if e = os.Mkdir(workspace, 0700); e != nil {
		return evidence, e
	}
	fixtureRoot := filepath.Join(target.Root, "fixtures", "conformance")
	for _, file := range scenario.files {
		data, err := os.ReadFile(filepath.Join(fixtureRoot, file))
		if err != nil {
			return evidence, err
		}
		dest := filepath.Join(workspace, file)
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return evidence, err
		}
		if err = os.WriteFile(dest, data, 0600); err != nil {
			return evidence, err
		}
	}
	native, e := target.Prepare(ctx, tmp)
	if e != nil {
		return evidence, e
	}
	cmd, daemon := native.Command, native.Daemon
	logs := make([]*os.File, 0, 3)
	defer func() {
		for _, f := range logs {
			err = errors.Join(err, f.Close())
		}
	}()
	names := []string{"editor", "bridge"}
	if scenario.wire && scenario.debugger == nil {
		names = append(names, "wire")
	}
	for _, name := range names {
		f, e := os.Create(filepath.Join(evidence, name+".log"))
		if e != nil {
			return evidence, e
		}
		logs = append(logs, f)
	}
	var host *fixture
	var config, app string
	var binary string
	if scenario.wire || scenario.runtime != nil {
		fixtureName := "wire-host"
		if runtime.GOOS == "windows" {
			fixtureName += ".exe"
		}
		binary = filepath.Join(tmp, fixtureName)
		hostBuild := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", binary, ".")
		hostBuild.Dir = filepath.Join(target.Root, "fixtures", "wire-host")
		hostBuild.Env = append(os.Environ(), "GOWORK=off")
		if out, e := hostBuild.CombinedOutput(); e != nil {
			return evidence, fmt.Errorf("build Wire fixture: %w: %s", e, out)
		}
		if e = verifyModules(daemon, binary); e != nil {
			return evidence, e
		}
	}
	if scenario.wire && scenario.debugger == nil {
		app = filepath.Join(tmp, "application")
		if e = os.Mkdir(app, 0700); e != nil {
			return evidence, e
		}
		phase = "wire startup"
		host, e = startFixture(binary, app, logs[2])
		if e != nil {
			return evidence, e
		}
		defer func() { cleanup(fmt.Sprintf("Wire host %d", host.child.cmd.Process.Pid), host.close()) }()
		ready, e := host.wait(ctx, "ready", 0, "")
		if e != nil {
			return evidence, e
		}
		host.endpoint = ready.Endpoint
		config = filepath.Join(workspace, "runtimes.json")
		data, e := json.Marshal(map[string]any{"defaultRuntime": "local", "runtimes": []any{map[string]any{"name": "App", "provider": "wire", "endpoint": host.endpoint, "insecure": true}}})
		if e != nil {
			return evidence, e
		}
		if e = os.WriteFile(config, data, 0600); e != nil {
			return evidence, e
		}
	}
	var runtimeFixtures *runtimeEnvironment
	if scenario.runtime != nil {
		r.Runtime = &runtimeEvidence{}
		runtimeFixtures = &runtimeEnvironment{tmp: tmp, evidenceDir: evidence, binary: binary, evidence: r.Runtime}
		defer runtimeFixtures.close(cleanup)
	}
	var debugFixtures *runtimeEnvironment
	if scenario.debugger != nil {
		r.Debugger = &debugEvidence{}
		if scenario.wire {
			debugFixtures = &runtimeEnvironment{tmp: tmp, evidenceDir: evidence, binary: binary, evidence: &r.Debugger.Fixtures}
			defer func() {
				debugFixtures.close(cleanup)
				if final := r.Debugger.ReleasedReads; final != nil {
					app := debugFixtures.apps[0]
					if !checkDebugReadHistory(app.evidence.Events, r.Debugger.Sessions[0].WireBinding, r.Debugger.Reads, *final) {
						err = errors.Join(err, fmt.Errorf("provider reads outside requested pages on %s: phases %+v, final %d", app.evidence.Name, r.Debugger.Reads, *final))
					}
				}
			}()
		}
	}
	phase = "driver readiness"
	listen, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		return evidence, e
	}
	defer listen.Close()
	token := make([]byte, 32)
	if _, e = rand.Read(token); e != nil {
		return evidence, e
	}
	secret := hex.EncodeToString(token)
	cmd.Env = append(cmd.Environ(), "EDITORIUM_CASE="+scenario.ID, "EDITORIUM_BRIDGE="+listen.Addr().String(), "EDITORIUM_TOKEN="+secret, "EDITORIUM_WORKSPACE="+workspace, "EDITORIUM_EVIDENCE="+evidence, "FERRETD_TEST_PATH="+daemon)
	cmd.Stdout = logs[0]
	cmd.Stderr = logs[0]
	editor, e := startChild(cmd)
	if e != nil {
		return evidence, e
	}
	defer func() {
		cleanup(fmt.Sprintf("editor harness %d", editor.cmd.Process.Pid), editor.finish(25*time.Second, native.DetachedGroups))
		logs, copyErr := filepath.Glob(native.LogDirectory)
		for _, dir := range logs {
			copyErr = errors.Join(copyErr, os.CopyFS(filepath.Join(evidence, "native-logs"), os.DirFS(dir)))
		}
		err = errors.Join(err, copyErr)
	}()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		select {
		case <-editor.done:
			cancel(fmt.Errorf("editor exited: %v", editor.err))
		case <-ctx.Done():
		}
	}()
	stopAccept := context.AfterFunc(ctx, func() { listen.Close() })
	defer stopAccept()
	listen.SetDeadline(time.Now().Add(3 * time.Minute))
	conn, e := listen.Accept()
	if e != nil {
		return evidence, errors.Join(e, context.Cause(ctx))
	}
	defer conn.Close()
	b, version, e := acceptDriver(conn, secret, target.Editor, logs[1], scenario.operations)
	r.EditorVersion = version
	if e != nil {
		return evidence, e
	}
	var language languageSession
	defer func() {
		cleanup("bridge", b.shutdown())
		if r.Runtime != nil {
			err = errors.Join(err, collectRuntimeCleanup(b.received.snapshot(), r.Executions, r.Runtime.LostRun))
		}
		if language.waitForExit != nil {
			cleanup("workspace language server", language.waitForExit(18*time.Second))
		}
	}()
	switch {
	case scenario.debugger != nil:
		s := debugSession{ctx: ctx, bridge: b, workspace: workspace, phase: &phase, fixtures: debugFixtures, evidence: r.Debugger}
		err = scenario.debugger(&s)
		if err != nil && debugFixtures != nil {
			err = errors.Join(err, debugFixtures.releaseBarriers())
		}
	case scenario.runtime != nil:
		s := runtimeSession{
			executionSession: executionSession{ctx: ctx, bridge: b, workspace: workspace, phase: &phase},
			fixtures:         runtimeFixtures,
			runtime:          r.Runtime,
		}
		if err = scenario.runtime(&s); err != nil {
			err = errors.Join(err, runtimeFixtures.releaseBarriers())
		}
		r.Executions = s.evidence
	case scenario.execution != nil:
		s := executionSession{ctx: ctx, bridge: b, host: host, workspace: workspace, application: app, config: config, phase: &phase}
		if err = scenario.execution(&s); err != nil && host != nil {
			// Assertions have stopped. Allow bounded editor-owned cleanup of a held request.
			b.trace("Wire cleanup: release all barriers\n")
			err = errors.Join(err, host.control("releaseAll", ""))
		}
		r.Executions = s.evidence
	case scenario.language != nil:
		language = languageSession{ctx: ctx, bridge: b, workspace: workspace, fixtureRoot: fixtureRoot, phase: &phase}
		err = scenario.language(&language)
	default:
		err = breakpointInspection(ctx, b, host, workspace, config, &phase, nil)
	}
	if err == nil {
		phase = "cleanup"
	}
	return evidence, err
}
