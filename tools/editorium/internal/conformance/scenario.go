package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func breakpointInspection(ctx context.Context, b *bridge, f *fixture, workspace, config string, phase *string, whileStopped func(binding uint64) error) error {
	source := filepath.Join(workspace, "breakpoint-inspection.fql")
	var opened struct{ Path, Workspace string }
	*phase = "open"
	if err := b.call(ctx, "open", map[string]string{"path": source}, &opened); err != nil {
		return err
	}
	if filepath.Clean(opened.Path) != source || filepath.Clean(opened.Workspace) != workspace {
		return fmt.Errorf("opened %q in %q, want %q in %q", opened.Path, opened.Workspace, source, workspace)
	}
	*phase = "configure"
	if err := b.call(ctx, "configure", map[string]string{"path": config}, nil); err != nil {
		return err
	}
	*phase = "discover"
	var catalog struct {
		Default string
		Entries []entry
	}
	if err := b.call(ctx, "discover", nil, &catalog); err != nil {
		return err
	}
	found := false
	for _, e := range catalog.Entries {
		if e.Name == "App" && e.Provider == "wire" {
			found = true
		}
	}
	if !found || catalog.Default != "local" {
		return fmt.Errorf("unexpected catalog %+v", catalog)
	}
	*phase = "select"
	var selected entry
	if err := b.call(ctx, "select", map[string]string{"name": "App"}, &selected); err != nil {
		return err
	}
	if selected.Name != "App" {
		return fmt.Errorf("selected %q, want App", selected.Name)
	}
	*phase = "breakpoint"
	if err := b.call(ctx, "breakpoint", map[string]any{"line": 1, "column": 0}, nil); err != nil {
		return err
	}
	*phase = "launch"
	beforeLaunch := b.received.cursor()
	var started launch
	if err := b.call(ctx, "launch", nil, &started); err != nil {
		return err
	}
	if started.Session == "" || started.PID <= 0 {
		return fmt.Errorf("missing native launch identity: %+v", started)
	}
	if started.Runtime != "" && started.Runtime != selected.Name {
		return fmt.Errorf("adapter acknowledged %q, selected %q", started.Runtime, selected.Name)
	}
	*phase = "breakpoint stop"
	var paused stop
	if err := b.event(ctx, beforeLaunch, "stopped", started.Session, &paused); err != nil {
		return err
	}
	if !paused.Verified || paused.Reason != "breakpoint" || paused.Frame == "" || paused.Generation < 1 || filepath.Clean(paused.Position.Path) != source || paused.Position.Line == nil || *paused.Position.Line != 1 || (paused.Position.Column != nil && *paused.Position.Column != 0) {
		return fmt.Errorf("unexpected breakpoint stop: %+v at %+v", paused, paused.Position)
	}
	compiled, err := f.wait(ctx, "compile", 0, source)
	if err != nil {
		return err
	}
	if compiled.ID == 0 {
		return fmt.Errorf("compile lacks a connection identity")
	}
	if _, err = f.wait(ctx, "debugSession", compiled.ID, ""); err != nil {
		return err
	}
	if whileStopped != nil {
		if err = whileStopped(compiled.ID); err != nil {
			return err
		}
	}
	*phase = "locals"
	var values []variable
	if err = b.call(ctx, "locals", map[string]any{"session": started.Session, "generation": paused.Generation, "frame": paused.Frame}, &values); err != nil {
		return err
	}
	if err = checkNumber(values, "answer", 41.5); err != nil {
		return err
	}
	*phase = "stop"
	beforeStop := b.received.cursor()
	wireBeforeStop := f.events.cursor()
	if err = b.call(ctx, "stop", map[string]string{"session": started.Session}, nil); err != nil {
		return err
	}
	*phase = "termination"
	if err = b.event(ctx, beforeStop, "terminated", started.Session, nil); err != nil {
		return err
	}
	var exited struct{ PID int }
	if err = b.event(ctx, beforeStop, "adapterExit", started.Session, &exited); err != nil {
		return err
	}
	if exited.PID != started.PID {
		return fmt.Errorf("adapter %d exited, launched %d", exited.PID, started.PID)
	}
	*phase = "release"
	if err = checkRelease(ctx, f, compiled.ID, wireBeforeStop); err != nil {
		return err
	}
	*phase = "survival probe"
	cmd := exec.CommandContext(ctx, f.binary, "-probe", f.endpoint)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("fresh Wire query: %w: %s", err, output)
	}
	var number float64
	if err = json.Unmarshal(output, &number); err != nil || number != 73 {
		return fmt.Errorf("fresh Wire result %q, want numeric 73", output)
	}
	b.trace("Wire survival query returned %s\n", output)
	fresh, err := f.wait(ctx, "run", 0, "survival.fql")
	if err != nil {
		return err
	}
	if fresh.ID == 0 || fresh.ID == compiled.ID {
		return fmt.Errorf("probe reused debug binding %d", fresh.ID)
	}
	if _, err = f.wait(ctx, "connected", fresh.ID, ""); err != nil {
		return err
	}
	if err = checkRelease(ctx, f, fresh.ID, 0); err != nil {
		return err
	}
	return checkRelease(ctx, f, compiled.ID, wireBeforeStop)
}

func checkRelease(ctx context.Context, f *fixture, id uint64, cursor int) error {
	for _, name := range []string{"connectionClosed", "released"} {
		if _, err := f.eventAfter(ctx, cursor, name, id, ""); err != nil {
			return err
		}
		count := 0
		for _, e := range f.events.snapshot() {
			if e.Event == name && e.ID == id {
				count++
			}
		}
		if count != 1 {
			return fmt.Errorf("binding %d: %d %s events", id, count, name)
		}
	}
	return nil
}
func checkNumber(values []variable, name string, want float64) error {
	for _, v := range values {
		if v.Name != name {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(v.Display), 64)
		if err == nil && value == want && (strings.EqualFold(v.Type, "float") || strings.EqualFold(v.Type, "number")) {
			return nil
		}
		return fmt.Errorf("local %s = %q (type %q), want numeric %v", name, v.Display, v.Type, want)
	}
	return fmt.Errorf("local %q absent from %+v", name, values)
}
