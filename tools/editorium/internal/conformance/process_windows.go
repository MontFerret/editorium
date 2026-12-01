//go:build windows

package conformance

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Starting suspended closes the gap between starting the harness and assigning its descendants to the job.
type processTree struct{ job windows.Handle }

func (t *processTree) start(cmd *exec.Cmd) (err error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			windows.CloseHandle(job)
		}
	}()
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	pid := uint32(cmd.Process.Pid)
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	if err = windows.AssignProcessToJobObject(job, process); err != nil {
		return err
	}
	// The suspended process has just its initial thread. Resume only this PID.
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ThreadEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(thread)
		if _, err = windows.ResumeThread(thread); err != nil {
			return err
		}
		t.job = job
		return nil
	}
	return fmt.Errorf("find initial thread for %d: %w", pid, err)
}
func (t *processTree) kill() error { return windows.TerminateJobObject(t.job, 1) }

func (t *processTree) activeProcesses() (uint32, error) {
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, including the four 100-ns time counters.
	var accounting struct {
		Times                                 [4]int64
		PageFaults, Total, Active, Terminated uint32
	}
	if err := windows.QueryInformationJobObject(t.job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil); err != nil {
		return 0, fmt.Errorf("query owned processes: %w", err)
	}
	return accounting.Active, nil
}

func (t *processTree) close(deadline time.Time, _ func() ([]int, error)) (err error) {
	defer func() { err = errors.Join(err, windows.CloseHandle(t.job)) }()
	var problems error
	var forceDeadline time.Time
	for {
		active, queryErr := t.activeProcesses()
		if queryErr != nil || active == 0 {
			return errors.Join(problems, queryErr)
		}
		now := time.Now()
		if !forceDeadline.IsZero() && !now.Before(forceDeadline) {
			return errors.Join(problems, fmt.Errorf("%d owned processes still present after forced cleanup", active))
		}
		if forceDeadline.IsZero() && !now.Before(deadline) {
			forceDeadline = now.Add(5 * time.Second)
			problems = fmt.Errorf("forced cleanup of %d surviving owned processes", active)
			if killErr := t.kill(); killErr != nil {
				problems = errors.Join(problems, fmt.Errorf("terminate owned processes: %w", killErr))
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
}
