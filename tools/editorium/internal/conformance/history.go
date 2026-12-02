package conformance

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// history keeps early observations available to a waiter that starts after the action.
type history[T any] struct {
	mu      sync.Mutex
	items   []T
	changed chan struct{}
	err     error
}

func newHistory[T any]() *history[T] { return &history[T]{changed: make(chan struct{})} }

func (h *history[T]) add(item T) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return h.err
	}
	if len(h.items) == 512 {
		h.err = errors.New("observation history overflow")
	} else {
		h.items = append(h.items, item)
	}
	close(h.changed)
	h.changed = make(chan struct{})
	return h.err
}
func (h *history[T]) end(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err == nil {
		h.err = err
		close(h.changed)
	}
}
func (h *history[T]) snapshot() []T {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]T(nil), h.items...)
}

func (h *history[T]) terminalError() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.err
}
func (h *history[T]) cursor() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.items)
}

func (h *history[T]) wait(ctx context.Context, description string, match func(T) bool) (T, error) {
	return h.after(ctx, 0, description, match)
}

func (h *history[T]) after(ctx context.Context, cursor int, description string, match func(T) bool) (T, error) {
	var zero T
	for {
		h.mu.Lock()
		for _, item := range h.items[cursor:] {
			if match(item) {
				h.mu.Unlock()
				return item, nil
			}
		}
		ch, err := h.changed, h.err
		h.mu.Unlock()
		if err != nil {
			return zero, fmt.Errorf("waiting for %s: %w", description, err)
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return zero, fmt.Errorf("waiting for %s: %w", description, context.Cause(ctx))
		}
	}
}
