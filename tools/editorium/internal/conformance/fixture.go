package conformance

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type fixture struct {
	child    *child
	events   *history[wireEvent]
	drained  chan struct{}
	stream   *io.PipeWriter
	endpoint string
	binary   string
	lost     bool
}

func startFixture(binary, root string, log *os.File) (*fixture, error) {
	cmd := exec.Command(binary, "-control", "-root", root)
	cmd.Dir = root
	return startFixtureCommand(cmd, log)
}

func startFixtureCommand(cmd *exec.Cmd, log *os.File) (*fixture, error) {
	pipe, writer := io.Pipe()
	cmd.Stdout = io.MultiWriter(log, writer)
	cmd.Stderr = log
	f := &fixture{events: newHistory[wireEvent](), drained: make(chan struct{}), stream: writer, binary: cmd.Path}
	go func() {
		defer close(f.drained)
		defer pipe.Close()
		scanner := bufio.NewScanner(pipe)
		for scanner.Scan() {
			var e wireEvent
			if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
				f.events.end(err)
				return
			}
			if err := f.events.add(e); err != nil {
				return
			}
		}
		err := scanner.Err()
		if err == nil {
			err = io.EOF
		}
		f.events.end(err)
	}()
	p, err := startChild(cmd)
	if err != nil {
		writer.Close()
		<-f.drained
		return nil, err
	}
	f.child = p
	go func() { <-p.done; writer.Close() }()
	return f, nil
}
func (f *fixture) wait(ctx context.Context, name string, id uint64, token string) (wireEvent, error) {
	return f.eventAfter(ctx, 0, name, id, token)
}

func (f *fixture) eventAfter(ctx context.Context, cursor int, name string, id uint64, token string) (wireEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return f.events.after(ctx, cursor, name, func(e wireEvent) bool {
		if e.Event != name || id != 0 && id != e.ID {
			return false
		}
		if token == "" {
			return true
		}
		if name == "compile" {
			return sameWireSource(token, e.Token)
		}
		return filepath.Clean(token) == filepath.Clean(e.Token)
	})
}
func (f *fixture) close() error {
	if f.lost {
		return f.child.tree.close(time.Now().Add(8*time.Second), nil)
	}
	err := f.child.finish(8*time.Second, nil)
	// Release the reader even when the OS could not reap the fixture in time.
	f.stream.Close()
	<-f.drained
	if err != nil {
		return err
	}
	count := 0
	for _, e := range f.events.snapshot() {
		if e.Event == "engineClosed" {
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("expected one fixture engine shutdown, got %d", count)
	}
	return nil
}

func (f *fixture) lose(ctx context.Context) error {
	select {
	case <-f.child.done:
		return fmt.Errorf("Wire application exited before simulated loss: %v", f.child.err)
	default:
	}
	if err := f.child.cmd.Process.Kill(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-f.drained:
		f.lost = true
		if f.child.err == nil {
			return fmt.Errorf("abrupt Wire application loss exited successfully")
		}
		return nil
	}
}

func (f *fixture) control(action, name string) error {
	if err := json.NewEncoder(f.child.in).Encode(map[string]string{"action": action, "name": name}); err != nil {
		return fmt.Errorf("Wire fixture %s %q: %w", action, name, err)
	}
	return nil
}
