package conformance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// InstalledWireSmoke gives an installed-editor check a real, controlled
// Wire application. Fixture markers synchronize startup rollback and Run cancellation.
func InstalledWireSmoke(ctx context.Context, binary, directory, token string, run func(string, string) error) (err error) {
	log, err := os.Create(filepath.Join(directory, "wire-installed.log"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	f, err := startFixture(binary, directory, log)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.close()) }()
	ready, err := f.wait(ctx, "ready", 0, "")
	if err != nil {
		return err
	}
	marker := filepath.Join(directory, "wire-entered")
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := f.control("arm", "compile"); err != nil {
		return err
	}
	if _, err := f.wait(ctx, "armed", 0, "compile"); err != nil {
		return err
	}
	entered := make(chan error, 1)
	go func() {
		_, err := f.wait(wait, "held", 0, "compile")
		if err == nil {
			err = os.WriteFile(marker+".compile", nil, 0o600)
		}
		if err == nil {
			err = waitInstalledStop(wait, marker+".stop")
		}
		if err == nil {
			err = f.control("release", "compile")
		}
		if err == nil {
			_, err = f.wait(wait, "entered", 0, token)
		}
		if err == nil {
			err = os.WriteFile(marker, nil, 0o600)
		}
		entered <- err
	}()
	runErr := run(ready.Endpoint, marker)
	if runErr != nil {
		cancel()
	}
	if err := errors.Join(runErr, <-entered); err != nil {
		return err
	}
	if _, err := f.wait(ctx, "cancelled", 0, token); err != nil {
		return err
	}
	// All installed sessions have finished before Vim exits. Check every binding,
	// including the one acquired by the rejected program.
	sources := []struct {
		name         string
		startedDebug bool
	}{
		{"startup debug.fql", false},
		{"installed wire.fql", false},
		{"debug smoke.fql", true},
		{"debug-first.fql", true},
		{"debug-second.fql", true},
		{"invalid debug.fql", false},
	}
	bindings := make(map[uint64]string)
	started := make(map[uint64]bool)
	for _, source := range sources {
		event, err := f.events.after(ctx, 0, "compile "+source.name, func(e wireEvent) bool {
			return e.Event == "compile" && filepath.Base(e.Token) == source.name
		})
		if err != nil {
			return err
		}
		if event.ID == 0 || bindings[event.ID] != "" {
			return fmt.Errorf("invalid or reused Wire binding %d for %s", event.ID, source.name)
		}
		bindings[event.ID] = source.name
		started[event.ID] = source.startedDebug
		if source.startedDebug {
			if _, err := f.wait(ctx, "debugStart", event.ID, ""); err != nil {
				return err
			}
		}
		if err := checkRelease(ctx, f, event.ID, 0); err != nil {
			return err
		}
	}
	for _, event := range f.events.snapshot() {
		if event.Event == "debugStart" && !started[event.ID] {
			return fmt.Errorf("unexpected debug start on installed Wire connection %d", event.ID)
		}
		if event.Event == "connected" && bindings[event.ID] == "" {
			return fmt.Errorf("unaccounted installed Wire connection %d", event.ID)
		}
	}
	select {
	case <-f.child.done:
		return fmt.Errorf("installed editor stopped the independent Wire application: %v", f.child.err)
	default:
		return nil
	}
}

// The pinned Wire client settles remote allocations before closing a binding.
// The editor publishes this marker after its bridge accepts Stop. Only then
// let compilation finish, as in the shared Run startup-cancellation contract.
func waitInstalledStop(ctx context.Context, path string) error {
	ticks := time.NewTicker(10 * time.Millisecond)
	defer ticks.Stop()
	for {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks.C:
		}
	}
}
