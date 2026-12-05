package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

func (s *debugSession) launch(body json.RawMessage, err error) error {
	if err != nil {
		return err
	}
	if s.stoppedByUser {
		return nil
	}
	var caps struct{ SupportsFerretRuntimeSelection, SupportsCancelRequest bool }
	if err := json.Unmarshal(body, &caps); err != nil {
		return err
	}
	if !caps.SupportsFerretRuntimeSelection || !caps.SupportsCancelRequest {
		return errors.New("incompatible debugger: install the pinned ferretd with runtime selection and inspection cancellation")
	}
	if err := verifyConfiguration(s.config); err != nil {
		return err
	}
	if err := verifySource(s.program, s.saved); err != nil {
		return err
	}
	args := map[string]any{"program": s.program, "cwd": s.root, "runtimeName": s.name, "parameters": s.input.Bindings, "stopOnEntry": s.input.StopOnEntry}
	if s.directory != "" {
		args["workingDirectory"] = s.directory
	}
	_, err = s.issue("launch", args, debugPending{complete: s.launched})
	return err
}

func (s *debugSession) launched(body json.RawMessage, err error) error {
	if err != nil {
		return err
	}
	var ack struct{ RuntimeName string }
	if err := json.Unmarshal(body, &ack); err != nil {
		return err
	}
	if ack.RuntimeName != s.name {
		return fmt.Errorf("debug adapter acquired %q, expected %q", ack.RuntimeName, s.name)
	}
	s.armed = true
	if !s.stoppedByUser && s.state == "starting" {
		s.change("running")
	}
	return nil
}

func (s *debugSession) synchronize() error {
	if s.initialized || s.stoppedByUser {
		return nil
	}
	s.initialized = true
	if err := verifySource(s.program, s.saved); err != nil {
		return err
	}
	if err := verifyConfiguration(s.config); err != nil {
		return err
	}
	for path, lines := range s.input.Breakpoints {
		if len(lines) != 0 {
			s.initialBreakpoints = append(s.initialBreakpoints, path)
		}
	}
	sort.Strings(s.initialBreakpoints)
	return s.configurationDone()
}

func (s *debugSession) configurationDone() error {
	if s.configured || s.syncPending != 0 || s.stoppedByUser {
		return nil
	}
	// Sequence initial replacements on their acknowledgments. A workspace may
	// have more sources than the bounded transport queue can hold at once.
	for len(s.initialBreakpoints) > 0 {
		path := s.initialBreakpoints[0]
		s.initialBreakpoints = s.initialBreakpoints[1:]
		if s.versions[path] == 0 && len(s.input.Breakpoints[path]) != 0 {
			return s.replace(path, s.input.Breakpoints[path])
		}
	}
	if err := verifySource(s.program, s.saved); err != nil {
		return err
	}
	if err := verifyConfiguration(s.config); err != nil {
		return err
	}
	s.configured = true
	_, err := s.issue("configurationDone", map[string]any{}, debugPending{})
	return err
}

func (s *debugSession) replace(path string, lines []int) error {
	points := make([]map[string]int, len(lines))
	for i, line := range lines {
		points[i] = map[string]int{"line": line}
	}
	s.versions[path]++
	version := s.versions[path]
	s.syncPending++
	// Keep editor bindings keyed by the requested filename. The adapter and
	// breakpoint must agree on the program when Vim uses a workspace alias.
	adapterPath := path
	if samePath(path, s.input.Path) || samePath(path, s.sourcePath) {
		adapterPath = s.program
	} else if resolved, err := physicalPath(path); err == nil && samePath(resolved, s.sourcePath) {
		adapterPath = s.program
	}
	_, err := s.issue("setBreakpoints", map[string]any{"source": map[string]string{"path": adapterPath}, "breakpoints": points}, debugPending{complete: func(raw json.RawMessage, err error) error {
		s.syncPending--
		if err != nil {
			return err
		}
		var response struct{ Breakpoints []json.RawMessage }
		if err := json.Unmarshal(raw, &response); err != nil {
			return err
		}
		if len(response.Breakpoints) != len(lines) {
			return errors.New("adapter returned a different number of breakpoint bindings")
		}
		if version == s.versions[path] {
			s.publish("bindings", map[string]any{"path": path, "requested": lines, "bindings": response.Breakpoints})
		}
		return s.configurationDone()
	}})
	return err
}

func (s *debugSession) receive(packet dapPacket) error {
	switch packet.Type {
	case "response":
		p, ok := s.pending[packet.RequestSeq]
		if !ok {
			return nil
		}
		delete(s.pending, packet.RequestSeq)
		if packet.Command != p.command {
			return fmt.Errorf("mismatched debug response for request %d", packet.RequestSeq)
		}
		var failure error
		if !packet.Success {
			failure = fmt.Errorf("%s: %s", packet.Command, packet.Message)
		}
		if p.generation != 0 && (s.state != "suspended" || p.generation != s.generation || p.frame != 0 && p.frame != s.frame) {
			if p.reply != 0 {
				s.manager.out.reply(p.reply, nil, errors.New("inspection expired"))
			}
			return nil
		}
		if p.reply != 0 {
			s.manager.out.reply(p.reply, packet.Body, failure)
		}
		if s.stoppedByUser && packet.Command != "terminate" && packet.Command != "disconnect" {
			if packet.Command == "launch" && failure != nil {
				s.diagnostic = boundedText(failure.Error(), 4096)
			}
			return nil
		}
		if p.complete != nil {
			return p.complete(packet.Body, failure)
		}
		if p.reply != 0 {
			return nil
		}
		return failure
	case "event":
		switch packet.Event {
		case "initialized":
			return s.synchronize()
		case "output":
			var out struct{ Category, Output string }
			if err := json.Unmarshal(packet.Body, &out); err != nil {
				return err
			}
			if out.Category == "stderr" {
				s.diagnostic = boundedText(s.diagnostic+out.Output, 4096)
			}
			s.publish("output", map[string]string{"category": out.Category, "text": boundedText(out.Output, 256<<10)})
		case "stopped":
			return s.stopped(packet.Body)
		case "continued":
			if s.state == "suspended" && s.controlSeq != 0 {
				if err := s.invalidate(); err != nil {
					return err
				}
				s.change("running")
			}
		case "exited":
			var event struct{ ExitCode *int }
			if err := json.Unmarshal(packet.Body, &event); err != nil {
				return err
			}
			s.exitCode = event.ExitCode
		case "terminated":
			s.ended = !s.disconnecting
		}
	}
	return nil
}

func (s *debugSession) stopped(body json.RawMessage) error {
	if s.stoppedByUser {
		return nil
	}
	var event struct {
		ThreadID         int
		Reason           string
		HitBreakpointIDs []int
	}
	if err := json.Unmarshal(body, &event); err != nil {
		return err
	}
	if event.ThreadID <= 0 {
		return errors.New("debugger stopped without a thread")
	}
	if s.state == "suspended" && s.controlSeq == 0 {
		return nil
	}
	if err := s.invalidate(); err != nil {
		return err
	}
	s.controlSeq = 0
	s.generation++
	s.thread = event.ThreadID
	s.change("suspended")
	_, err := s.issue("stackTrace", map[string]int{"threadId": s.thread, "startFrame": 0, "levels": 100}, debugPending{generation: s.generation, complete: func(raw json.RawMessage, err error) error {
		if err != nil {
			return err
		}
		frames, err := s.rememberFrames(raw)
		if err != nil {
			return err
		}
		if len(frames) == 0 {
			return errors.New("debugger returned no frame at a stop")
		}
		s.frame = frames[0].ID
		s.publish("stopped", map[string]any{"generation": s.generation, "frame": s.frame, "reason": event.Reason, "hit": event.HitBreakpointIDs, "stack": raw})
		return nil
	}})
	return err
}

type frameIdentity struct{ ID int }

func (s *debugSession) rememberFrames(raw json.RawMessage) ([]frameIdentity, error) {
	var stack struct{ StackFrames []frameIdentity }
	if err := json.Unmarshal(raw, &stack); err != nil {
		return nil, err
	}
	if s.frames == nil {
		s.frames = make(map[int]bool)
	}
	for _, f := range stack.StackFrames {
		s.frames[f.ID] = true
	}
	return stack.StackFrames, nil
}
