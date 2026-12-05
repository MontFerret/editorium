package conformance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// InstalledWireSmoke gives an installed-editor check a real, controlled
// Wire application. The marker is published only after its query entered.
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
	entered := make(chan error, 1)
	go func() {
		_, err := f.wait(wait, "entered", 0, token)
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
	expected := map[string]bool{"installed wire.fql": false, "debug smoke.fql": true,
		"debug-first.fql": true, "debug-second.fql": true, "invalid debug.fql": false}
	bindings := make(map[uint64]bool)
	for _, event := range f.events.snapshot() {
		if event.Event != "compile" {
			continue
		}
		source := filepath.Base(event.Token)
		debug, ok := expected[source]
		if !ok || event.ID == 0 || bindings[event.ID] {
			return fmt.Errorf("unexpected installed Wire compile %q on binding %d", source, event.ID)
		}
		delete(expected, source)
		bindings[event.ID] = true
		if debug {
			if _, err := f.wait(ctx, "debugStart", event.ID, ""); err != nil {
				return err
			}
		}
		if err := checkRelease(ctx, f, event.ID, 0); err != nil {
			return err
		}
	}
	if len(expected) != 0 {
		return fmt.Errorf("missing installed Wire compiles: %v", expected)
	}
	for _, event := range f.events.snapshot() {
		if event.Event == "connected" && !bindings[event.ID] {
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
