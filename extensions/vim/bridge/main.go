package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const (
	protocolVersion = 2
	frameLimit      = 1 << 20
	controlTimeout  = 5 * time.Second
	startupTimeout  = 15 * time.Second
	acquireTimeout  = 30 * time.Second
	// Reserved supervisor status for a reaped child that exited nonzero.
	reapedChildExit = 3
)

var bundledVersion string

type request struct {
	Version int             `json:"v"`
	ID      int             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type message struct {
	Version int    `json:"v"`
	ID      int    `json:"id,omitempty"`
	Event   string `json:"event,omitempty"`
	Run     int    `json:"run,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   string `json:"error,omitempty"`
}

type output struct {
	mu sync.Mutex
	w  io.Writer
}

func (o *output) send(m message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	m.Version = protocolVersion
	var frame bytes.Buffer
	encode := json.NewEncoder(&frame)
	encode.SetEscapeHTML(false)
	if err := encode.Encode(m); err != nil || frame.Len() > frameLimit {
		m.Error, m.Result = "bridge response exceeds its message limit", nil
		frame.Reset()
		_ = encode.Encode(m)
	}
	_, _ = o.w.Write(frame.Bytes())
}

func (o *output) reply(id int, value any, err error) {
	m := message{ID: id, Result: value}
	if err != nil {
		m.Error = boundedText(err.Error(), 4096)
	}
	o.send(m)
}

func main() {
	var err error
	switch {
	case len(os.Args) == 1:
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = serve(ctx, os.Stdin, os.Stdout)
	case os.Args[1] == "supervise" && len(os.Args) >= 3:
		err = supervise(os.Args[2:])
		if exit, ok := err.(*exec.ExitError); ok && exit.Exited() {
			fmt.Fprintln(os.Stderr, "ferretd:", exit)
			os.Exit(reapedChildExit)
		}
	default:
		err = errors.New("unexpected argument")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Ferret Vim bridge:", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, input io.Reader, writer io.Writer) error {
	out := &output{w: writer}
	manager := newRuntime(out)
	out.send(message{Event: "ready"})
	requests := make(chan request)
	inputError := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)
	go readRequests(input, requests, inputError, done)

	var shutdownID int
loop:
	for {
		select {
		case r, ok := <-requests:
			if !ok {
				break loop
			}
			if r.Method == "shutdown" {
				shutdownID = r.ID
				break loop
			}
			manager.dispatch(r)
		case <-ctx.Done():
			break loop
		}
	}
	err := manager.close()
	if shutdownID > 0 {
		out.reply(shutdownID, map[string]bool{"closed": err == nil}, err)
	}
	select {
	case readErr := <-inputError:
		err = errors.Join(err, readErr)
	default:
	}
	return err
}

func readRequests(input io.Reader, requests chan<- request, result chan<- error, done <-chan struct{}) {
	defer close(requests)
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), frameLimit+1)
	for scanner.Scan() {
		var r request
		if err := json.Unmarshal(scanner.Bytes(), &r); err != nil || r.Version != protocolVersion || r.ID <= 0 {
			result <- errors.New("invalid Vim bridge request or protocol version")
			return
		}
		select {
		case requests <- r:
		case <-done:
			return
		}
	}
	result <- scanner.Err()
}
