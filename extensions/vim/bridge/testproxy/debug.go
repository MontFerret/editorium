package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Interpose only on the bridge's private presentation channel. Hold one genuine
// page after both the pinned adapter and production bridge have completed it.
func holdDebugReply(dir string) error {
	cmd := exec.Command(os.Getenv("EDITORIUM_VIM_BUILT"))
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var ticket atomic.Int64
	var mu sync.Mutex
	var held []byte
	go func() {
		defer input.Close()
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		for scanner.Scan() {
			line := scanner.Bytes()
			var r struct {
				ID     int64
				Method string
				Params struct{ Action string }
			}
			if json.Unmarshal(line, &r) != nil {
				return
			}
			if r.Method == "debug.command" && r.Params.Action == "variables" && os.Remove(filepath.Join(dir, "arm")) == nil {
				ticket.Store(r.ID)
			}
			if r.Method == "processes" && ticket.Load() != 0 {
				mu.Lock()
				if held != nil {
					fmt.Fprintln(os.Stdout, string(held))
					held = nil
					ticket.Store(0)
				}
				mu.Unlock()
			}
			if _, err := fmt.Fprintln(input, string(line)); err != nil {
				return
			}
		}
	}()
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		var p struct{ ID int64 }
		line := scanner.Bytes()
		if err = json.Unmarshal(line, &p); err != nil {
			break
		}
		mu.Lock()
		if p.ID > 0 && p.ID == ticket.Load() {
			held = append([]byte(nil), line...)
			tmp := filepath.Join(dir, "reply.partial")
			err = os.WriteFile(tmp, held, 0600)
			if err == nil {
				err = os.Rename(tmp, filepath.Join(dir, "reply"))
			}
		} else {
			_, err = fmt.Fprintln(os.Stdout, string(line))
		}
		mu.Unlock()
		if err != nil {
			break
		}
	}
	if err != nil {
		_ = cmd.Process.Kill()
	}
	_ = input.Close()
	_, _ = io.Copy(io.Discard, output)
	return errors.Join(err, scanner.Err(), cmd.Wait())
}
