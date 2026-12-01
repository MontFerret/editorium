package conformance

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

func observeLSPExit(pid int) (func(time.Duration) error, error) {
	if pid <= 1 {
		return nil, fmt.Errorf("invalid language server PID %d", pid)
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return nil, err
	}
	return func(timeout time.Duration) error {
		defer windows.CloseHandle(h)
		status, err := windows.WaitForSingleObject(h, uint32(timeout.Milliseconds()))
		if err != nil {
			return err
		}
		if status != windows.WAIT_OBJECT_0 {
			return fmt.Errorf("language server %d survived workspace disposal (wait %d)", pid, status)
		}
		return nil
	}, nil
}
