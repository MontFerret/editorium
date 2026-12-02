package conformance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
)

type runtimeApplication struct {
	*fixture
	log      *os.File
	evidence *runtimeApplicationEvidence
	bindings []runtimeBinding
}

type runtimeEnvironment struct {
	tmp, evidenceDir, binary string
	evidence                 *runtimeEvidence
	apps                     []*runtimeApplication
	offline                  net.Listener
	offlineDone              chan struct{}
}

func (e *runtimeEnvironment) start(ctx context.Context, name string) (*runtimeApplication, error) {
	root := filepath.Join(e.tmp, "application-"+name)
	if err := os.Mkdir(root, 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(root, "marker.txt"), []byte(name), 0600); err != nil {
		return nil, err
	}
	log, err := os.Create(filepath.Join(e.evidenceDir, "wire-"+name+".log"))
	if err != nil {
		return nil, err
	}
	f, err := startFixture(e.binary, root, log)
	if err != nil {
		return nil, errors.Join(err, log.Close())
	}
	record := &runtimeApplicationEvidence{Name: name, PID: f.child.cmd.Process.Pid}
	app := &runtimeApplication{fixture: f, log: log, evidence: record}
	e.apps = append(e.apps, app)
	e.evidence.Applications = append(e.evidence.Applications, record)
	ready, err := f.wait(ctx, "ready", 0, "")
	f.endpoint = ready.Endpoint
	record.Endpoint = ready.Endpoint
	return app, err
}

func (e *runtimeEnvironment) unreachable() (string, error) {
	listen, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	e.offline = listen
	e.offlineDone = make(chan struct{})
	go func() {
		defer close(e.offlineDone)
		for {
			c, err := listen.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return "tcp://" + listen.Addr().String(), nil
}

func (e *runtimeEnvironment) releaseBarriers() error {
	var failures error
	for _, a := range e.apps {
		if !a.lost {
			failures = errors.Join(failures, a.control("releaseAll", ""))
		}
	}
	return failures
}

func (e *runtimeEnvironment) close(record func(string, error)) {
	for _, a := range e.apps {
		var err error
		select {
		case <-a.child.done:
			if !a.lost {
				err = fmt.Errorf("application exited before fixture teardown: %v", a.child.err)
			}
		default:
		}
		err = errors.Join(err, a.close(), a.log.Close())
		a.evidence.Lost = a.lost
		a.evidence.Events = a.events.snapshot()
		if streamErr := a.events.terminalError(); streamErr != io.EOF {
			err = errors.Join(err, fmt.Errorf("incomplete Wire event history (stream ended with %v)", streamErr))
		}
		err = errors.Join(err, checkApplicationHistory(a.evidence.Name, a.evidence.Events, a.bindings))
		record(fmt.Sprintf("Wire application %s (%d)", a.evidence.Name, a.evidence.PID), err)
	}
	if e.offline != nil {
		err := e.offline.Close()
		<-e.offlineDone
		record("unavailable runtime endpoint", err)
	}
}
