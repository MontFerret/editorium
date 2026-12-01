//go:build !windows

package conformance

import (
	"errors"
	"fmt"
	"syscall"
	"time"
)

// A recycled PID can only delay this check and fail the attempt.
func observeLSPExit(pid int) (func(time.Duration) error, error) {
	if pid <= 1 {
		return nil, fmt.Errorf("invalid language server PID %d", pid)
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return nil, fmt.Errorf("observe live server %d: %w", pid, err)
	}
	return func(timeout time.Duration) error {
		deadline := time.Now().Add(timeout)
		for {
			err := syscall.Kill(pid, 0)
			if errors.Is(err, syscall.ESRCH) {
				return nil
			}
			if err != nil {
				return err
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("language server %d survived workspace disposal", pid)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}, nil
}
