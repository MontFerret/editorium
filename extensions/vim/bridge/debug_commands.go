package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

func (s *debugSession) expireRequests(now time.Time) error {
	for seq, p := range s.pending {
		if p.deadline.After(now) {
			continue
		}
		failure := fmt.Errorf("debug adapter timed out waiting for %s", p.command)
		if p.generation == 0 || p.reply == 0 {
			return failure
		}
		delete(s.pending, seq)
		s.manager.out.reply(p.reply, nil, failure)
		if p.command == "variables" {
			if _, err := s.issue("cancel", map[string]int{"requestId": seq}, debugPending{}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *debugSession) cancelReads(view string, ticket int) error {
	for seq, p := range s.pending {
		if p.generation == 0 || view != "" && p.operation.View != view || ticket != 0 && p.reply != ticket {
			continue
		}
		if p.command == "variables" {
			if _, err := s.issue("cancel", map[string]int{"requestId": seq}, debugPending{}); err != nil {
				return err
			}
		}
		delete(s.pending, seq)
		if p.reply != 0 {
			s.manager.out.reply(p.reply, nil, errors.New("inspection expired"))
		}
	}
	return nil
}

func (s *debugSession) invalidate() error {
	s.frame = 0
	s.frames = nil
	return s.cancelReads("", 0)
}

func (s *debugSession) command(c debugCommand) error {
	if s.stoppedByUser {
		return errors.New("debug session is terminating")
	}
	switch c.Action {
	case "breakpoints":
		if c.Path == "" {
			return errors.New("missing breakpoint source")
		}
		s.input.Breakpoints[c.Path] = c.Lines
		if s.initialized {
			if err := s.replace(c.Path, c.Lines); err != nil {
				return err
			}
		}
	case "cancelView", "cancelRead":
		if c.View == "" {
			return errors.New("missing inspection view")
		}
		if c.Action == "cancelRead" && c.Target <= 0 {
			return errors.New("missing inspection request")
		}
		if err := s.cancelReads(c.View, c.Target); err != nil {
			return err
		}
	case "continue", "next", "stepIn", "stepOut", "pause":
		required := "suspended"
		if c.Action == "pause" {
			required = "running"
		}
		if s.state != required || required == "suspended" && s.frame == 0 || s.controlSeq != 0 || c.Generation != s.generation {
			return fmt.Errorf("%s unavailable while debugger is %s or processing a control", c.Action, s.state)
		}
		if required == "suspended" {
			if err := s.cancelReads("", 0); err != nil {
				return err
			}
		}
		seq := s.sequence + 1
		s.controlSeq = seq
		thread := s.thread
		if thread == 0 {
			thread = 1
		}
		_, err := s.issue(c.Action, map[string]int{"threadId": thread}, debugPending{reply: c.id, complete: func(_ json.RawMessage, failure error) error {
			if s.controlSeq != seq {
				return nil
			}
			if failure != nil {
				s.controlSeq = 0
				return nil
			}
			if c.Action != "pause" {
				s.controlSeq = 0
				if err := s.invalidate(); err != nil {
					return err
				}
				s.change("running")
			}
			return nil
		}})
		if err != nil {
			s.controlSeq = 0
		}
		return err
	default:
		if s.state != "suspended" || s.controlSeq != 0 || c.Generation != s.generation || c.Frame != s.frame || s.frame == 0 {
			return errors.New("inspection expired: select a current suspended frame")
		}
		return s.inspect(c)
	}
	s.manager.out.reply(c.id, nil, nil)
	return nil
}

func (s *debugSession) inspect(c debugCommand) error {
	p := debugPending{reply: c.id, generation: s.generation, frame: s.frame, operation: c.debugOperation}
	var args any
	command := c.Action
	switch c.Action {
	case "selectFrame":
		if !s.frames[c.Target] {
			return errors.New("frame is unavailable at this suspension")
		}
		if err := s.cancelReads("", 0); err != nil {
			return err
		}
		s.frame = c.Target
		s.manager.out.reply(c.id, map[string]int{"frame": s.frame}, nil)
		return nil
	case "stackTrace":
		if c.Start < 0 {
			return errors.New("invalid frame offset")
		}
		args = map[string]int{"threadId": s.thread, "startFrame": c.Start, "levels": 100}
		p.complete = func(raw json.RawMessage, err error) error {
			if err != nil {
				return nil
			}
			_, err = s.rememberFrames(raw)
			return err
		}
	case "scopes":
		args = map[string]int{"frameId": s.frame}
	case "evaluate", "watch":
		context := "repl"
		if command == "watch" {
			context = "watch"
		}
		command = "evaluate"
		args = map[string]any{"expression": c.Expression, "context": context, "frameId": s.frame}
	case "variables":
		if c.Reference <= 0 || c.Start < 0 || c.Count <= 0 || c.Count > 100 || c.Filter != "named" && c.Filter != "indexed" && c.Filter != "" {
			return errors.New("invalid debugger page request")
		}
		page := map[string]any{"variablesReference": c.Reference, "start": c.Start, "count": c.Count}
		if c.Filter != "" {
			page["filter"] = c.Filter
		}
		args = page
	default:
		return fmt.Errorf("unsupported debugger command %q", command)
	}
	_, err := s.issue(command, args, p)
	return err
}
