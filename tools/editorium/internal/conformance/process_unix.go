//go:build !windows

package conformance

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

type processTree struct{ group int }

func (t *processTree) start(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	t.group = cmd.Process.Pid
	return nil
}
func (t *processTree) kill() error {
	err := syscall.Kill(-t.group, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

// Check the wrapper group first. Once it is gone, every Gradle process that
// could have detached from it has already published its private registry entry.
func (t *processTree) liveGroups(detachedGroups func() ([]int, error)) ([]int, error) {
	var live []int
	var problems error
	probe := func(group int) {
		if group <= 1 || group == syscall.Getpgrp() {
			problems = errors.Join(problems, fmt.Errorf("invalid owned process group %d", group))
			return
		}
		err := syscall.Kill(-group, 0)
		switch {
		case err == nil, errors.Is(err, syscall.EPERM):
			live = append(live, group)
		case !errors.Is(err, syscall.ESRCH):
			problems = errors.Join(problems, err)
		}
	}
	probe(t.group)
	if detachedGroups != nil {
		groups, err := detachedGroups()
		problems = errors.Join(problems, err)
		for _, group := range groups {
			probe(group)
		}
	}
	return live, problems
}

func (t *processTree) close(deadline time.Time, detachedGroups func() ([]int, error)) error {
	var problems error
	forced := make(map[int]bool)
	var forceDeadline time.Time
	for {
		live, err := t.liveGroups(detachedGroups)
		if len(live) == 0 {
			return errors.Join(problems, err)
		}
		now := time.Now()
		if !forceDeadline.IsZero() && !now.Before(forceDeadline) {
			return errors.Join(problems, err, fmt.Errorf("process groups %v still present after forced cleanup", live))
		}
		if !now.Before(deadline) {
			if forceDeadline.IsZero() {
				forceDeadline = now.Add(5 * time.Second)
			}
			for _, group := range live {
				if forced[group] {
					continue
				}
				forced[group] = true
				problems = errors.Join(problems, fmt.Errorf("forced cleanup of surviving process group %d", group))
				if err := syscall.Kill(-group, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
					problems = errors.Join(problems, err)
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
}
