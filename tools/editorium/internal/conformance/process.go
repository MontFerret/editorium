package conformance

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

type child struct {
	cmd  *exec.Cmd
	tree processTree
	in   io.WriteCloser
	done chan struct{}
	err  error
}

func startChild(cmd *exec.Cmd) (*child, error) {
	var tree processTree
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := tree.start(cmd); err != nil {
		in.Close()
		return nil, err
	}
	child := &child{cmd: cmd, tree: tree, in: in, done: make(chan struct{})}
	go func() { child.err = cmd.Wait(); close(child.done) }()
	return child, nil
}

func (p *child) finish(timeout time.Duration, detachedGroups func() ([]int, error)) (err error) {
	deadline := time.Now().Add(timeout)
	defer func() { err = errors.Join(err, p.tree.close(deadline, detachedGroups)) }()
	_ = p.in.Close()
	select {
	case <-p.done:
		return p.err
	case <-time.After(time.Until(deadline)):
		err := p.tree.kill()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			err = errors.Join(err, errors.New("child did not exit after forced cleanup"))
		}
		return errors.Join(fmt.Errorf("forced cleanup of %s pid %d", p.cmd.Path, p.cmd.Process.Pid), err)
	}
}
