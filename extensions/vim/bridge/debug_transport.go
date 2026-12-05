package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"

	dap "github.com/google/go-dap"
)

// ferretd adds runtime-selection fields to the standard initialize and launch
// responses. Keep their bodies intact while using the same framing as the adapter.
type dapPacket struct {
	Type       string
	Command    string
	Event      string
	RequestSeq int `json:"request_seq"`
	Success    bool
	Message    string
	Body       json.RawMessage
}

type dapRead struct {
	packet dapPacket
	err    error
}

type debugTransport struct {
	cmd        *exec.Cmd
	input      io.WriteCloser
	incoming   chan dapRead
	writes     chan []byte
	closed     chan struct{}
	release    func()
	diagnostic diagnosticTail
	workers    sync.WaitGroup
}

func openDebugTransport(executable, config string) (*debugTransport, error) {
	args := []string{"dap"}
	if config != "" {
		args = append(args, "--runtime-config", config)
	}
	cmd := exec.Command(executable, args...)
	t := &debugTransport{cmd: cmd, incoming: make(chan dapRead, 16), writes: make(chan []byte, 64), closed: make(chan struct{})}
	cmd.Stderr = &t.diagnostic
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	t.input = input
	t.release, err = startOwned(cmd)
	if err != nil {
		input.Close()
		stdout.Close()
		return nil, err
	}
	t.workers.Go(func() {
		reader := bufio.NewReader(stdout)
		for {
			raw, err := dap.ReadBaseMessage(reader)
			var packet dapPacket
			if err == nil {
				err = json.Unmarshal(raw, &packet)
			}
			select {
			case t.incoming <- dapRead{packet, err}:
			case <-t.closed:
				return
			}
			if err != nil {
				return
			}
		}
	})
	t.workers.Go(func() {
		for {
			select {
			case raw := <-t.writes:
				if err := dap.WriteBaseMessage(t.input, raw); err != nil {
					select {
					case t.incoming <- dapRead{err: err}:
					case <-t.closed:
					}
					return
				}
			case <-t.closed:
				return
			}
		}
	})
	return t, nil
}

func (t *debugTransport) send(seq int, command string, args any) error {
	raw, err := json.Marshal(map[string]any{"type": "request", "seq": seq, "command": command, "arguments": args})
	if err != nil {
		return err
	}
	select {
	case t.writes <- raw:
		return nil
	default:
		return errors.New("debug adapter request queue is full")
	}
}

// Closing stdin is also the orphan-cleanup signal when the bridge disappears.
func (t *debugTransport) close() (int, bool, error) {
	close(t.closed)
	_ = t.input.Close()
	done := make(chan error, 1)
	go func() { t.workers.Wait(); done <- t.cmd.Wait() }()
	defer t.release()
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	select {
	case err := <-done:
		return t.cmd.ProcessState.ExitCode(), false, err
	case <-ctx.Done():
		killErr := t.cmd.Process.Kill()
		err := <-done
		return t.cmd.ProcessState.ExitCode(), true, errors.Join(fmt.Errorf("debug adapter cleanup timed out"), killErr, err)
	}
}
