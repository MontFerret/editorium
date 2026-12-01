package conformance

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

type bridge struct {
	conn     net.Conn
	log      io.Writer
	writes   sync.Mutex
	tracing  sync.Mutex
	next     atomic.Uint64
	received *history[message]
	done     chan struct{}
}

func newBridge(conn net.Conn, reader *bufio.Scanner, log io.Writer) *bridge {
	b := &bridge{conn: conn, log: log, received: newHistory[message](), done: make(chan struct{})}
	go b.read(reader)
	return b
}
func (b *bridge) read(scanner *bufio.Scanner) {
	defer close(b.done)
	for scanner.Scan() {
		var msg message
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			b.received.end(fmt.Errorf("invalid driver JSON: %w", err))
			return
		}
		b.trace("< %s\n", scanner.Bytes())
		if err := b.received.add(msg); err != nil {
			return
		}
	}
	err := scanner.Err()
	if err == nil {
		err = io.EOF
	}
	b.received.end(fmt.Errorf("driver disconnected: %w", err))
}
func (b *bridge) call(ctx context.Context, method string, params any, dest any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// One driver owns one case. Losing an in-flight call cancels the session;
	// EOF sends the native harness through its normal teardown.
	interrupt := context.AfterFunc(ctx, func() { b.conn.Close() })
	defer func() {
		interrupt()
		if ctx.Err() != nil {
			b.conn.Close()
		}
	}()
	id := b.next.Add(1)
	request := map[string]any{"id": id, "method": method, "params": params}
	b.writes.Lock()
	b.trace("> %d %s\n", id, method)
	deadline, _ := ctx.Deadline()
	err := b.conn.SetWriteDeadline(deadline)
	if err == nil {
		err = json.NewEncoder(b.conn).Encode(request)
	}
	b.writes.Unlock()
	if err != nil {
		return fmt.Errorf("send %s: %w", method, errors.Join(err, context.Cause(ctx)))
	}
	msg, err := b.received.wait(ctx, method, func(m message) bool { return m.ID == id })
	if err != nil {
		return err
	}
	if msg.Error != "" {
		return fmt.Errorf("%s: %s", method, msg.Error)
	}
	if dest != nil {
		return json.Unmarshal(msg.Result, dest)
	}
	return nil
}
func (b *bridge) event(ctx context.Context, cursor int, name, session string, dest any) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	msg, err := b.received.after(ctx, cursor, name, func(m message) bool { return m.Event == name && m.Session == session })
	if err != nil {
		return err
	}
	if dest != nil {
		return json.Unmarshal(msg.Data, dest)
	}
	return nil
}
func (b *bridge) trace(format string, args ...any) {
	b.tracing.Lock()
	defer b.tracing.Unlock()
	fmt.Fprintf(b.log, format, args...)
}

func (b *bridge) close() { b.conn.Close(); <-b.done }

func (b *bridge) shutdown() error {
	defer b.close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return b.call(ctx, "shutdown", nil, nil)
}
