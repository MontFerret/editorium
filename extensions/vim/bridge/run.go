package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MontFerret/ferretd/client"
)

type runInput struct {
	Config           settings
	Path             string
	Snapshot         string
	CWD              string
	Workspace        string
	WorkspaceSetting string
	Runtime          string
	WorkingDirectory string
	Bindings         map[string]any
}

type run struct {
	id     int
	path   string
	ctx    context.Context
	cancel context.CancelFunc
}

type terminal struct {
	Outcome             string `json:"outcome"`
	Kind                string `json:"kind"`
	Text                string `json:"text,omitempty"`
	Runtime             string `json:"runtime,omitempty"`
	Provider            string `json:"provider,omitempty"`
	Result              string `json:"result,omitempty"`
	ResultPresent       bool   `json:"result_present"`
	ContentType         string `json:"content_type,omitempty"`
	Truncated           bool   `json:"truncated,omitempty"`
	CleanupFailed       bool   `json:"cleanup_failed,omitempty"`
	CancellationPending bool   `json:"cancellation_pending,omitempty"`
}

func (m *runtime) startRun(r request) {
	var input runInput
	decoder := json.NewDecoder(bytes.NewReader(r.Params))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		m.out.reply(r.ID, nil, fmt.Errorf("invalid Run options: %w", err))
		return
	}
	m.mu.Lock()
	if m.reload {
		m.mu.Unlock()
		m.out.reply(r.ID, nil, errors.New("wait for :FerretReload to finish"))
		return
	}
	if m.active[r.ID] != nil {
		m.mu.Unlock()
		m.out.reply(r.ID, nil, errors.New("duplicate run identity"))
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	op := &run{id: r.ID, ctx: ctx, cancel: cancel}
	m.active[r.ID] = op
	m.mu.Unlock()
	before, done := m.queueDiscovery()
	m.work.Go(func() {
		<-before
		result := m.execute(op, input, done)
		cancel()
		m.mu.Lock()
		delete(m.active, r.ID)
		m.mu.Unlock()
		m.out.send(message{Event: "terminal", Run: r.ID, Result: result})
	})
}

func (m *runtime) execute(op *run, input runInput, done func()) terminal {
	defer done()
	// The reply releases Vim's private snapshot. The daemon always compiles
	// the original workspace file, checked against these command-time bytes.
	saved, err := fingerprint(input.Snapshot)
	m.out.reply(op.id, map[string]int{"run": op.id}, nil)
	if op.ctx.Err() != nil {
		return cancelled("Cancelled before acquiring a daemon session.")
	}
	if err != nil {
		return failure("configuration", fmt.Errorf("read saved source snapshot: %w", err))
	}
	if _, err := normalizeBindings(input.Bindings, "parameters"); err != nil {
		return failure("configuration", err)
	}
	path, err := canonicalFile(input.Path)
	if err != nil || filepath.Ext(input.Path) != ".fql" {
		return failure("configuration", fmt.Errorf("Run requires a readable saved .fql file: %s: %v", input.Path, err))
	}
	m.mu.Lock()
	for _, existing := range m.active {
		if existing != op && samePath(existing.path, path) {
			m.mu.Unlock()
			return failure("configuration", errors.New("this Ferret file already has an active run"))
		}
	}
	op.path = path
	m.mu.Unlock()

	root, rel, err := workspaceSource(path, input)
	if err != nil {
		return failure("configuration", err)
	}
	if err := verifySource(input.Path, saved); err != nil {
		return failure("configuration", err)
	}

	if op.ctx.Err() != nil {
		return cancelled("Cancelled before acquiring a daemon session.")
	}
	d, catalog, err := m.discover(input.Config, false)
	var snapshot configuration
	if m.applied != nil {
		snapshot = *m.applied
	}
	done()
	if op.ctx.Err() != nil {
		return cancelled("Cancelled before acquiring a daemon session.")
	}
	if err != nil {
		return failure("connection", err)
	}
	name := input.Runtime
	if name == "" {
		name = catalog.Default
	}
	for _, runtime := range catalog.Entries {
		if runtime.Name == name {
			return m.invoke(op, input, d, snapshot, runtime, root, rel, saved)
		}
	}
	return failure("configuration", fmt.Errorf("selected runtime %q is unavailable; choose an entry with :FerretRuntimes", name))
}

func samePath(left, right string) bool {
	rel, err := filepath.Rel(left, right)
	return err == nil && rel == "."
}

func workspaceSource(path string, input runInput) (root, rel string, err error) {
	source, err := filepath.Abs(input.Path)
	if err != nil {
		return "", "", err
	}
	lexicalRoot := filepath.Dir(source)
	if input.Workspace != "" {
		lexicalRoot, err = filepath.Abs(input.Workspace)
		if err != nil {
			return "", "", fmt.Errorf("invalid workspace %q: %w", input.Workspace, err)
		}
	} else if cwd, err := filepath.Abs(input.CWD); err == nil {
		if _, ok := inside(cwd, source); ok {
			lexicalRoot = cwd
		}
	}
	root, err = canonicalDirectory(lexicalRoot)
	if err != nil {
		return "", "", fmt.Errorf("invalid workspace %q: %w", lexicalRoot, err)
	}
	rel, ok := inside(lexicalRoot, source)
	if !ok && input.Workspace != "" {
		rel, ok = inside(root, source)
	}
	if !ok {
		return "", "", fmt.Errorf("source %q is outside the workspace %q", path, root)
	}
	// ferretd identifies registrations by their absolute lexical root.
	if input.Config.Endpoint != "" {
		// Vim's :p expands Windows 8.3 components. Use that spelling for
		// matching the buffer path, but preserve an explicit registration.
		if filepath.IsAbs(input.WorkspaceSetting) {
			return filepath.Clean(input.WorkspaceSetting), rel, nil
		}
		return lexicalRoot, rel, nil
	}
	return root, rel, nil
}

func runtimeDirectory(root, value, provider string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	if provider == "wire" {
		return value, nil
	}
	if !filepath.IsAbs(value) {
		if filepath.VolumeName(value) != "" || os.IsPathSeparator(value[0]) {
			return "", fmt.Errorf("ambiguous native working directory %q", value)
		}
		value = filepath.Join(root, value)
	}
	path, err := canonicalDirectory(value)
	if err != nil {
		return "", fmt.Errorf("invalid native working directory %q: %w", value, err)
	}
	return path, nil
}

func (m *runtime) invoke(op *run, input runInput, d *daemon, config configuration, descriptor client.RuntimeDescriptor,
	root, rel string, saved [32]byte,
) (result terminal) {
	var cleanups []error
	defer func() {
		result.Runtime, result.Provider = descriptor.Name, descriptor.Provider
		if err := errors.Join(cleanups...); err != nil {
			result.CleanupFailed = true
			result.Text += "\nFerret session cleanup failed: " + boundedText(err.Error(), 2048)
		}
	}()
	directory, err := runtimeDirectory(root, input.WorkingDirectory, descriptor.Provider)
	if err != nil {
		return failure("configuration", err)
	}
	ctx, stop := context.WithTimeout(op.ctx, controlTimeout)
	workspace, err := d.workspace(ctx, root)
	stop()
	if op.ctx.Err() != nil {
		return cancelled("Cancelled before acquiring a daemon session.")
	}
	if err != nil {
		return failure("connection", err)
	}
	if err := verifyConfiguration(config); err != nil {
		return failure("configuration", err)
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := verifySource(path, saved); err != nil {
		return failure("configuration", err)
	}
	m.out.send(message{Event: "admitted", Run: op.id, Result: map[string]string{
		"runtime": descriptor.Name, "provider": descriptor.Provider,
	}})

	service := d.conn.Executions()
	key := acquisitionID()
	ctx, stop = context.WithTimeout(op.ctx, acquireTimeout)
	session, err := service.CreateSession(ctx, client.CreateSessionRequest{
		WorkspaceID: workspace.ID, RelativePath: rel, RuntimeName: descriptor.Name, AcquisitionID: key,
	})
	stop()
	if err != nil {
		var compile *client.CompilationError
		if errors.As(err, &compile) && op.ctx.Err() == nil {
			return terminal{Outcome: "failed", Kind: "compilation", Text: diagnosticText(compile.Error(), compile.Diagnostics)}
		}
		ctx, stop = control()
		fence := service.CancelSessionAcquisition(ctx, workspace.ID, key)
		stop()
		if fence != nil && !errors.Is(fence, client.ErrWorkspaceNotFound) {
			cleanups = append(cleanups, fence)
		}
		if op.ctx.Err() != nil {
			if fence == nil {
				return cancelled("Cancelled and released the daemon session acquisition.")
			}
			return unconfirmed(d, fence)
		}
		if d.process == nil && (errors.Is(err, client.ErrWorkspaceNotFound) || errors.Is(err, client.ErrExecutionSourceClosed)) {
			return failure("connection", fmt.Errorf("workspace %q is no longer registered; ask the external ferretd owner to register it: %w", root, err))
		}
		return daemonFailure(d, err)
	}
	defer func() {
		ctx, stop := control()
		defer stop()
		if err := service.CloseSession(ctx, session.ID); err != nil && !errors.Is(err, client.ErrSessionNotFound) {
			cleanups = append(cleanups, err)
		}
	}()
	if op.ctx.Err() != nil {
		return cancelled("Cancelled before starting the query.")
	}
	if session.Source.WorkspaceID != workspace.ID || session.Source.RelativePath != rel {
		return failure("connection", errors.New("ferretd compiled a different workspace source"))
	}
	if err := verifySource(path, saved); err != nil {
		return failure("configuration", err)
	}

	ctx, stop = control()
	execution, err := service.CreateExecution(ctx, client.CreateExecutionRequest{
		SessionID: session.ID, Parameters: input.Bindings,
		Options: client.ExecutionOptions{OutputContentType: "application/json", WorkingDirectory: directory},
	})
	stop()
	if err != nil {
		return daemonFailure(d, err)
	}
	defer func() {
		ctx, stop := control()
		defer stop()
		if err := service.CloseExecution(ctx, execution.ID); err != nil && !errors.Is(err, client.ErrExecutionNotFound) {
			cleanups = append(cleanups, err)
		}
	}()
	if op.ctx.Err() != nil {
		return watchResult(op, d, execution.ID)
	}

	ctx, stop = control()
	state, err := service.RunExecution(ctx, execution.ID)
	stop()
	if err == nil && state.State.Terminal() {
		return executionResult(state)
	}
	if err != nil && op.ctx.Err() == nil {
		ctx, stop := control()
		state, readErr := service.GetExecution(ctx, execution.ID)
		stop()
		if readErr != nil || state.State == client.ExecutionStateCreated {
			return daemonFailure(d, errors.Join(err, readErr))
		}
		if state.State.Terminal() {
			return executionResult(state)
		}
	}
	return watchResult(op, d, execution.ID)
}

func acquisitionID() string {
	id := randomBytes()[:16]
	id[6] = id[6]&0xf | 0x40
	id[8] = id[8]&0x3f | 0x80
	return hex.EncodeToString(id[:4]) + "-" + hex.EncodeToString(id[4:6]) + "-" +
		hex.EncodeToString(id[6:8]) + "-" + hex.EncodeToString(id[8:10]) + "-" + hex.EncodeToString(id[10:])
}

func verifySource(path string, saved [32]byte) error {
	current, err := fingerprint(path)
	if current != saved || err != nil {
		return errors.Join(errors.New("saved source changed during Run preparation; run it again"), err)
	}
	return nil
}

func control() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), controlTimeout)
}

type watchReply struct {
	state client.Execution
	err   error
}

func watchResult(op *run, d *daemon, id client.ExecutionID) terminal {
	service := d.conn.Executions()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	replies := make(chan watchReply, 1)
	go func() {
		state, err := watchTerminal(ctx, service, id)
		replies <- watchReply{state, err}
	}()
	stop := op.ctx.Done()
	var deadline <-chan time.Time
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	var cancelErr error
	for {
		select {
		case <-stop:
			stop = nil
			rpc, done := control()
			state, err := service.CancelExecution(rpc, id)
			done()
			if err == nil && state.State.Terminal() {
				return executionResult(state)
			}
			cancelErr = err
			timer = time.NewTimer(2 * controlTimeout)
			deadline = timer.C
		case reply := <-replies:
			if reply.err == nil {
				return executionResult(reply.state)
			}
			rpc, done := control()
			state, err := service.GetExecution(rpc, id)
			done()
			if err == nil && state.State.Terminal() {
				return executionResult(state)
			}
			if op.ctx.Err() != nil {
				if stop != nil {
					continue
				}
				return unconfirmed(d, errors.Join(reply.err, err, cancelErr))
			}
			return daemonFailure(d, errors.Join(reply.err, err))
		case <-deadline:
			rpc, done := control()
			state, err := service.GetExecution(rpc, id)
			done()
			if err == nil && state.State.Terminal() {
				return executionResult(state)
			}
			return unconfirmed(d, errors.Join(cancelErr, err))
		}
	}
}

func watchTerminal(ctx context.Context, service *client.ExecutionClient, id client.ExecutionID) (client.Execution, error) {
	watcher, err := service.WatchExecution(ctx, id)
	if err != nil {
		return client.Execution{}, err
	}
	for {
		event, err := watcher.Recv()
		if err != nil {
			return client.Execution{}, err
		}
		if event.Execution.State.Terminal() {
			return event.Execution, nil
		}
	}
}
