package conformance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// WireCancellationSmoke gives an installed-editor check a real, controlled
// Wire application. The marker is published only after its query entered.
func WireCancellationSmoke(ctx context.Context, binary, directory, token string, run func(string, string) error) (err error) {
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
	compiled, err := f.wait(ctx, "compile", 0, "")
	if err != nil || compiled.ID == 0 {
		return errors.Join(errors.New("installed Wire run has no compiled binding"), err)
	}
	if err := checkRelease(ctx, f, compiled.ID, 0); err != nil {
		return err
	}
	select {
	case <-f.child.done:
		return fmt.Errorf("installed editor stopped the independent Wire application: %v", f.child.err)
	default:
		return nil
	}
}
