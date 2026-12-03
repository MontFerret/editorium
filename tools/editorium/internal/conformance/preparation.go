package conformance

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// PrepareCommand waits for a build and reaps the same process tree as a case.
func PrepareCommand(ctx context.Context, cmd *exec.Cmd, groups func() ([]int, error)) error {
	process, err := startChild(cmd)
	if err != nil {
		return err
	}
	_ = process.in.Close()
	select {
	case <-process.done:
		return process.finish(25*time.Second, groups)
	case <-ctx.Done():
		return errors.Join(ctx.Err(), process.finish(5*time.Second, groups))
	}
}
