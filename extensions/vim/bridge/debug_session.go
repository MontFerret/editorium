package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

type debugInput struct {
	runInput
	Breakpoints map[string][]int
	StopOnEntry bool
}

type debugOperation struct {
	Session, Generation, Frame, Target, Reference, Start, Count int
	Action, Path, Expression, Filter, View                      string
	Lines                                                       []int
}
type debugCommand struct {
	id int
	debugOperation
}

type debugSession struct {
	manager  *runtime
	id       int
	ctx      context.Context
	cancel   context.CancelFunc
	commands chan debugCommand

	process   processStatus // protected by manager.mu
	transport *debugTransport

	input                           debugInput
	config                          configuration
	saved                           [32]byte
	root, name, provider, directory string

	state                                                string
	generation, frame, thread, sequence, syncPending     int
	configured, initialized, armed, stoppedByUser, ended bool
	controlSeq                                           int

	exitCode   *int
	diagnostic string
	pending    map[int]debugPending
	frames     map[int]bool
	versions   map[string]int
}

type debugPending struct {
	deadline          time.Time
	command           string
	reply             int
	generation, frame int
	operation         debugOperation
	complete          func(json.RawMessage, error) error
}

func (m *runtime) startDebug(r request) {
	var input debugInput
	decoder := json.NewDecoder(bytes.NewReader(r.Params))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		m.out.reply(r.ID, nil, err)
		return
	}
	m.mu.Lock()
	if m.reload || m.debug[r.ID] != nil {
		m.mu.Unlock()
		m.out.reply(r.ID, nil, errors.New("wait for the current reload or launch"))
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	s := &debugSession{manager: m, id: r.ID, ctx: ctx, cancel: cancel, commands: make(chan debugCommand, 64), input: input, state: "starting", pending: make(map[int]debugPending), versions: make(map[string]int)}
	if s.input.Breakpoints == nil {
		s.input.Breakpoints = make(map[string][]int)
	}
	m.debug[r.ID] = s
	m.mu.Unlock()
	before, release := m.queueDiscovery()
	m.work.Go(func() {
		<-before
		var err error
		s.saved, err = fingerprint(input.Snapshot)
		m.out.reply(r.ID, map[string]int{"session": r.ID}, nil)
		if err == nil {
			err = s.ctx.Err()
		}
		if err == nil {
			err = s.prepare()
		}
		release()
		if err == nil {
			err = s.serve()
		}
		s.finish(err)
	})
}

func (s *debugSession) prepare() error {
	in := s.input
	if in.Config.Endpoint != "" {
		return errors.New("Debug cannot attach to an external ferretd serve registration. For managed debugging, explicitly remove daemon_endpoint and apply :FerretReload (ferretd issue 41)")
	}
	if _, err := normalizeBindings(in.Bindings, "parameters"); err != nil {
		return err
	}
	path, err := canonicalFile(in.Path)
	if err != nil {
		return err
	}
	if filepath.Ext(in.Path) != ".fql" {
		return errors.New("Debug requires a saved .fql file")
	}
	root, rel, err := workspaceSource(path, in.runInput)
	if err != nil {
		return err
	}
	s.root = root
	if err := verifySource(filepath.Join(root, rel), s.saved); err != nil {
		return err
	}
	_, catalog, err := s.manager.discover(in.Config, false)
	if err != nil {
		return err
	}
	s.config = *s.manager.applied
	s.name = in.Runtime
	if s.name == "" {
		s.name = catalog.Default
	}
	for _, entry := range catalog.Entries {
		if entry.Name == s.name {
			s.provider = entry.Provider
			break
		}
	}
	if s.provider == "" {
		return fmt.Errorf("selected runtime %q is unavailable; choose an entry with :FerretRuntimes", s.name)
	}
	s.directory, err = runtimeDirectory(root, in.WorkingDirectory, s.provider)
	return err
}

func (m *runtime) debugCommand(r request) {
	var op debugOperation
	if err := json.Unmarshal(r.Params, &op); err != nil {
		m.out.reply(r.ID, nil, err)
		return
	}
	m.mu.Lock()
	session := m.debug[op.Session]
	var outcome error
	switch {
	case session == nil:
		outcome = errors.New("debug session has ended")
	case op.Action == "stop":
		session.cancel()
	default:
		select {
		case session.commands <- debugCommand{r.ID, op}:
			m.mu.Unlock()
			return
		default:
			outcome = errors.New("debugger is busy")
		}
	}
	m.mu.Unlock()
	m.out.reply(r.ID, nil, outcome)
}

func (s *debugSession) publish(event string, data any) {
	s.manager.out.send(message{Event: "debug." + event, Run: s.id, Result: data})
}

func (s *debugSession) change(state string) {
	s.state = state
	s.publish("state", map[string]any{"state": state, "generation": s.generation, "runtime": s.name, "provider": s.provider})
}

func (s *debugSession) issue(command string, args any, p debugPending) (int, error) {
	s.sequence++
	p.command = command
	p.deadline = time.Now().Add(startupTimeout)
	if !s.armed {
		p.deadline = time.Now().Add(acquireTimeout)
	}
	if err := s.transport.send(s.sequence, command, args); err != nil {
		return 0, err
	}
	s.pending[s.sequence] = p
	return s.sequence, nil
}

func (s *debugSession) serve() error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if err := verifyConfiguration(s.config); err != nil {
		return err
	}
	transport, err := openDebugTransport(s.config.Executable, s.config.ConfigPath)
	if err != nil {
		return err
	}
	s.transport = transport
	s.manager.mu.Lock()
	s.process = processStatus{Mode: "dap", Config: s.config.ConfigPath, PID: transport.cmd.Process.Pid, Alive: true}
	s.manager.mu.Unlock()
	s.publish("adapter", s.process)
	_, err = s.issue("initialize", map[string]any{"adapterID": "ferretd", "pathFormat": "path", "linesStartAt1": true, "columnsStartAt1": true, "supportsVariableType": true, "supportsVariablePaging": true}, debugPending{complete: s.launch})
	if err != nil {
		return err
	}
	timer := time.NewTimer(acquireTimeout)
	defer timer.Stop()
	var deadline <-chan time.Time = timer.C
	shutdown := s.ctx.Done()
	requestTimer := time.NewTimer(time.Hour)
	defer requestTimer.Stop()
	for {
		var responseDeadline <-chan time.Time
		var earliest time.Time
		for _, p := range s.pending {
			if earliest.IsZero() || p.deadline.Before(earliest) {
				earliest = p.deadline
			}
		}
		if !earliest.IsZero() {
			requestTimer.Reset(time.Until(earliest))
			responseDeadline = requestTimer.C
		}
		select {
		case <-responseDeadline:
			if err := s.expireRequests(time.Now()); err != nil {
				return err
			}
		case <-deadline:
			return errors.New("debug adapter timed out during " + s.state)
		case <-shutdown:
			shutdown = nil
			s.stoppedByUser = true
			s.change("terminating")
			if err := s.invalidate(); err != nil {
				return err
			}
			_, err = s.issue("terminate", map[string]any{}, debugPending{})
			if err != nil {
				return err
			}
			timer.Reset(controlTimeout)
			deadline = timer.C
		case cmd := <-s.commands:
			if err := s.command(cmd); err != nil {
				s.manager.out.reply(cmd.id, nil, err)
			}
		case read := <-transport.incoming:
			if read.err != nil {
				return fmt.Errorf("debug adapter disconnected: %w", read.err)
			}
			if err := s.receive(read.packet); err != nil {
				return errors.Join(err, verifyConfiguration(s.config))
			}
			if s.ended {
				return nil
			}
			if s.armed && shutdown != nil {
				timer.Stop()
				deadline = nil
			}
		}
	}
}

func (s *debugSession) finish(err error) {
	s.cancel()
	var pid, code int
	var forced bool
	var reap error
	if s.transport != nil {
		pid = s.transport.cmd.Process.Pid
		code, forced, reap = s.transport.close()
		err = errors.Join(err, reap)
		if err != nil && s.diagnostic == "" {
			s.diagnostic = boundedText(s.transport.diagnostic.text(), 2048)
		}
	}
	m := s.manager
	m.mu.Lock()
	if pid != 0 {
		s.process.Alive = false
		m.adapters = append(m.adapters, s.process)
		if len(m.adapters) > 16 {
			m.adapters = m.adapters[1:]
		}
	}
	// A reaped adapter can exit nonzero after reporting that its Wire host
	// disappeared. Preserve both exit codes in that failed session's receipt.
	cleanupFailed := reap != nil && (forced || !s.ended || s.exitCode == nil || *s.exitCode == 0 || code != *s.exitCode)
	if cleanupFailed {
		m.debugCleanup = errors.Join(m.debugCleanup, reap)
	}
	delete(m.debug, s.id)

	m.mu.Unlock()
	for _, p := range s.pending {
		if p.reply != 0 {
			m.out.reply(p.reply, nil, errors.New("debug session ended"))
		}
	}
	for len(s.commands) > 0 {
		c := <-s.commands
		m.out.reply(c.id, nil, errors.New("debug session ended"))
	}
	state := "completed"
	if errors.Is(err, context.Canceled) && pid == 0 {
		s.stoppedByUser = true
		err = nil
	}
	if s.stoppedByUser && (s.exitCode == nil || *s.exitCode != 0) {
		state = "cancelled"
	}
	if err != nil || !s.stoppedByUser && s.exitCode == nil || s.exitCode != nil && *s.exitCode != 0 && !(s.stoppedByUser && *s.exitCode == 130) {
		state = "failed"
	}
	failure := ""
	if err != nil {
		failure = boundedText(err.Error(), 4096)
		s.diagnostic = boundedText(failure+" "+s.diagnostic, 4096)
	}
	s.publish("terminal", map[string]any{"state": state, "stopRequested": s.stoppedByUser, "shutdownRequested": s.stoppedByUser && s.ended, "transportFailure": failure, "diagnostic": s.diagnostic, "exitCode": s.exitCode, "pid": pid, "code": code, "forced": forced, "cleanupFailed": cleanupFailed})
}
