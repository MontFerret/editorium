package main

import "sync"

type diagnosticTail struct {
	mu   sync.Mutex
	data string
}

func (d *diagnosticTail) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.data += string(p)
	if len(d.data) > 4096 {
		d.data = d.data[len(d.data)-4096:]
	}
	return len(p), nil
}

func (d *diagnosticTail) text() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.data
}
