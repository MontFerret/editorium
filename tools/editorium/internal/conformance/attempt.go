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
	Root, Editor, DaemonVersion, Revision                                                   string
	ResultDirectory, RunID, WorkerID, EditorProfile, Protocol, DaemonArtifact, DaemonDigest string
	Profile                                                                                 Profile
	WireBinary                                                                              string
	Prepare                                                                                 func(context.Context, string) (Host, error)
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
	SchemaVersion                                                                     int
	RunID, WorkerID, AttemptID, EditorProfile, Protocol, DaemonArtifact, DaemonDigest string
	Profile                                                                           Profile
	EvidenceFiles                                                                     []string
	InitializationMS, ExecutionMS, CleanupMS                                          int64
	Case, Editor, EditorVersion, DaemonVersion, Revision, Platform                    string
	Outcome, FailurePhase, Error, Evidence                                            string
	Contracts                                                                         []string
	Cleanup                                                                           map[string]string
	ElapsedMS                                                                         int64
	Executions                                                                        []*executionEvidence `json:",omitempty"`
	Runtime                                                                           *runtimeEvidence     `json:",omitempty"`
	Debugger                                                                          *debugEvidence       `json:",omitempty"`
}

func Run(ctx context.Context, target Target, scenario Case) (evidence string, err error) {
	base := target.ResultDirectory
	if base == "" {
		base = filepath.Join(target.Root, ".dist", "conformance")
	}
	if err = os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	evidence, err = os.MkdirTemp(base, target.Editor+"-")
	if err != nil {
		return "", err
	}
	r := result{Case: scenario.ID, Editor: target.Editor, DaemonVersion: target.DaemonVersion, Revision: target.Revision, Platform: runtime.GOOS + "/" + runtime.GOARCH, Evidence: evidence}
	r.Contracts = scenario.contracts
	r.SchemaVersion, r.AttemptID = SchemaVersion, filepath.Base(evidence)
	r.RunID, r.WorkerID, r.Profile, r.EditorProfile = target.RunID, target.WorkerID, target.Profile, target.EditorProfile
	r.Protocol, r.DaemonArtifact, r.DaemonDigest = target.Protocol, target.DaemonArtifact, target.DaemonDigest
	r.Evidence = r.AttemptID
	r.Cleanup = make(map[string]string)
	cleanupFailed := false
	cleanup := func(resource string, problem error) {
		if problem == nil {
			r.Cleanup[resource] = "closed"
			return
		}
		cleanupFailed = true
		r.Cleanup[resource] = problem.Error()
		err = errors.Join(err, fmt.Errorf("%s cleanup: %w", resource, problem))
	}
	phase := "prepare"
	start := time.Now()
	var executionStart, cleanupStart time.Time
	defer func() {
		r.ElapsedMS = time.Since(start).Milliseconds()
		r.InitializationMS = r.ElapsedMS
		if !executionStart.IsZero() {
			r.InitializationMS = executionStart.Sub(start).Milliseconds()
			r.ExecutionMS = cleanupStart.Sub(executionStart).Milliseconds()
			r.CleanupMS = time.Since(cleanupStart).Milliseconds()
		}
		r.Outcome = string(Passed)
		if err != nil {
			outcome := Failed
			switch {
			case cleanupFailed:
				outcome = Failed
				phase = "cleanup"
			case errors.Is(err, errMissingDriverOperation):
				outcome = NotImplemented
			case errors.Is(ctx.Err(), context.Canceled):
				outcome = NotExecuted
			case executionStart.IsZero():
				outcome = Blocked
			}
			r.Outcome = string(outcome)
			r.FailurePhase = phase
			r.Error = err.Error()
		}
		data, enc := json.MarshalIndent(r, "", "  ")
		if enc != nil {
			err = errors.Join(err, enc)
			return
		}
		err = errors.Join(err, writeResult(filepath.Join(evidence, "result.json"), data))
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
		r.EvidenceFiles = append(r.EvidenceFiles, name+".log")
	}
	var host *fixture
	var config, app string
	binary := target.WireBinary
	if scenario.NeedsWire() && binary == "" {
		binary, e = BuildWireFixture(ctx, target.Root, tmp, daemon)
		if e != nil {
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
	bridgeContext, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		select {
		case <-editor.done:
			cancel(fmt.Errorf("editor exited: %v", editor.err))
		case <-bridgeContext.Done():
		}
	}()
	stopAccept := context.AfterFunc(bridgeContext, func() { listen.Close() })
	defer stopAccept()
	listen.SetDeadline(time.Now().Add(3 * time.Minute))
	conn, e := listen.Accept()
	if e != nil {
		return evidence, errors.Join(e, context.Cause(bridgeContext))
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
			cleanup("runtime ownership", collectRuntimeCleanup(b.received.snapshot(), r.Executions, r.Runtime.LostRun))
		}
		if language.waitForExit != nil {
			cleanup("workspace language server", language.waitForExit(18*time.Second))
		}
	}()
	executionStart = time.Now()
	defer func() { cleanupStart = time.Now() }()
	switch {
	case scenario.debugger != nil:
		s := debugSession{ctx: bridgeContext, bridge: b, workspace: workspace, phase: &phase, fixtures: debugFixtures, evidence: r.Debugger}
		err = scenario.debugger(&s)
		if err != nil && debugFixtures != nil {
			err = errors.Join(err, debugFixtures.releaseBarriers())
		}
	case scenario.runtime != nil:
		s := runtimeSession{
			executionSession: executionSession{ctx: bridgeContext, bridge: b, workspace: workspace, phase: &phase},
			fixtures:         runtimeFixtures,
			runtime:          r.Runtime,
		}
		if err = scenario.runtime(&s); err != nil {
			err = errors.Join(err, runtimeFixtures.releaseBarriers())
		}
		r.Executions = s.evidence
	case scenario.execution != nil:
		s := executionSession{ctx: bridgeContext, bridge: b, host: host, workspace: workspace, application: app, config: config, phase: &phase}
		if err = scenario.execution(&s); err != nil && host != nil {
			// Assertions have stopped. Allow bounded editor-owned cleanup of a held request.
			b.trace("Wire cleanup: release all barriers\n")
			err = errors.Join(err, host.control("releaseAll", ""))
		}
		r.Executions = s.evidence
	case scenario.language != nil:
		language = languageSession{ctx: bridgeContext, bridge: b, editor: target.Editor, workspace: workspace, fixtureRoot: fixtureRoot, phase: &phase}
		err = scenario.language(&language)
	default:
		err = breakpointInspection(bridgeContext, b, host, workspace, config, &phase, nil)
	}
	if err == nil {
		phase = "cleanup"
	}
	return evidence, err
}

func writeResult(path string, data []byte) error {
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
