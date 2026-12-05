package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/MontFerret/ferretd/client"
)

type settings struct {
	Executable string `json:"executable"`
	Bundled    bool   `json:"bundled"`
	ConfigPath string `json:"config_path"`
	Endpoint   string `json:"endpoint"`
	TokenEnv   string `json:"token_env"`
}

type configuration struct {
	settings
	digest [32]byte
}

type catalog struct {
	Default string                     `json:"default"`
	Entries []client.RuntimeDescriptor `json:"entries"`
}

func (c catalog) selected(name string) (client.RuntimeDescriptor, error) {
	if name == "" {
		name = c.Default
	}
	for _, entry := range c.Entries {
		if entry.Name == name {
			return entry, nil
		}
	}
	return client.RuntimeDescriptor{}, fmt.Errorf("selected runtime %q is unavailable; choose an entry with :FerretRuntimes", name)
}

type processStatus struct {
	Mode   string
	Config string
	PID    int
	Alive  bool
}

type runtime struct {
	out    *output
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	mu           sync.Mutex
	active       map[int]*run
	debug        map[int]*debugSession
	adapters     []processStatus
	debugCleanup error
	reload       bool
	turn         chan struct{}

	applied *configuration
	daemon  *daemon
	catalog catalog
	dead    []processStatus
}

func newRuntime(out *output) *runtime {
	ctx, cancel := context.WithCancel(context.Background())
	turn := make(chan struct{})
	close(turn)
	return &runtime{out: out, ctx: ctx, cancel: cancel, active: make(map[int]*run), turn: turn, debug: make(map[int]*debugSession)}
}

// Only the request reader allocates turns. A run releases its turn after
// capturing its daemon generation, before it starts any potentially long work.
func (m *runtime) queueDiscovery() (<-chan struct{}, func()) {
	before := m.turn
	turn := make(chan struct{})
	m.turn = turn
	return before, sync.OnceFunc(func() { close(turn) })
}

func (m *runtime) dispatch(r request) {
	switch r.Method {
	case "debug.launch":
		m.startDebug(r)
	case "debug.command":
		m.debugCommand(r)
	case "run":
		m.startRun(r)
	case "cancel":
		var p struct{ Run int }
		if err := json.Unmarshal(r.Params, &p); err != nil {
			m.out.reply(r.ID, nil, err)
			return
		}
		m.mu.Lock()
		active := m.active[p.Run]
		m.mu.Unlock()
		if active != nil {
			active.cancel()
		}
		m.out.reply(r.ID, map[string]bool{"requested": active != nil}, nil)
	case "discover", "reload", "processes":
		m.dispatchCatalog(r)
	default:
		m.out.reply(r.ID, nil, fmt.Errorf("unknown Vim bridge method %q", r.Method))
	}
}

func (m *runtime) dispatchCatalog(r request) {
	var config settings
	if r.Method != "processes" {
		if err := json.Unmarshal(r.Params, &config); err != nil {
			m.out.reply(r.ID, nil, err)
			return
		}
	}
	replacing := r.Method == "reload"
	if replacing {
		m.mu.Lock()
		if len(m.active) > 0 || len(m.debug) > 0 || m.reload {
			m.mu.Unlock()
			m.out.reply(r.ID, nil, errors.New("Reload blocked while a Ferret run or reload is active"))
			return
		}
		m.reload = true
		m.mu.Unlock()
	}
	before, done := m.queueDiscovery()
	m.work.Go(func() {
		<-before
		var result any
		var err error
		if r.Method == "processes" {
			processes := append([]processStatus{}, m.dead...)
			if current := m.process(); current.PID != 0 {
				processes = append(processes, current)
			}
			m.mu.Lock()
			processes = append(processes, m.adapters...)
			for _, session := range m.debug {
				if session.process.PID > 0 {
					processes = append(processes, session.process)
				}
			}
			m.mu.Unlock()
			result = processes
		} else {
			_, result, err = m.discover(config, replacing)
		}
		if replacing {
			m.mu.Lock()
			m.reload = false
			m.mu.Unlock()
		}
		m.out.reply(r.ID, result, err)
		done()
	})
}

func (m *runtime) process() processStatus {
	if m.daemon == nil || m.daemon.process == nil {
		return processStatus{}
	}
	p := m.daemon.process
	p.mu.Lock()
	defer p.mu.Unlock()
	observation := processStatus{Mode: "serve", Config: m.applied.ConfigPath, PID: p.pid, Alive: true}
	select {
	case <-p.done:
		observation.Alive = false
	default:
	}
	return observation
}

func (m *runtime) retire(replacing bool) error {
	process := m.process()
	err := m.daemon.close(replacing)
	if current := m.process(); current.Alive {
		return errors.Join(err, errors.New("the owned ferretd is still running"))
	}
	if process.PID != 0 {
		process.Alive = false
		if len(m.dead) == 8 {
			m.dead = m.dead[1:]
		}
		m.dead = append(m.dead, process)
	}
	m.daemon, m.catalog = nil, catalog{}
	return err
}

func (m *runtime) discover(config settings, replace bool) (*daemon, catalog, error) {
	ctx, cancel := context.WithTimeout(m.ctx, startupTimeout)
	defer cancel()
	snapshot, err := readConfiguration(config)
	if !replace && m.applied != nil && (err != nil || snapshot != *m.applied) {
		return nil, catalog{}, errors.Join(errors.New("runtime configuration changed; reload runtimes with :FerretReload"), err)
	}
	if replace {
		cleanup := m.retire(true)
		if m.daemon == nil {
			m.applied = nil
		}
		if cleanup != nil {
			return nil, catalog{}, fmt.Errorf("close previous ferretd before reload: %w", cleanup)
		}
	}
	if err != nil {
		return nil, catalog{}, err
	}
	if m.applied == nil {
		m.applied = &snapshot
	}
	if m.daemon != nil && m.daemon.process != nil && !m.process().Alive {
		if err := m.retire(false); err != nil {
			fmt.Fprintln(os.Stderr, "previous ferretd:", err)
		}
	}
	if m.daemon != nil && m.daemon.process == nil {
		probe, stop := context.WithTimeout(ctx, controlTimeout)
		info, err := m.daemon.conn.Info(probe)
		stop()
		if err != nil {
			return nil, catalog{}, fmt.Errorf("connect to external ferretd: %w", err)
		}
		if info.InstanceID != m.daemon.info.InstanceID {
			_ = m.retire(false)
		}
	}
	if m.daemon == nil {
		m.daemon, err = startDaemon(ctx, snapshot.settings)
		if err != nil {
			return nil, catalog{}, err
		}
	}
	m.catalog = catalog{}
	rpc, stop := context.WithTimeout(ctx, controlTimeout)
	defer stop()
	list, err := m.daemon.conn.ListRuntimes(rpc)
	if err != nil {
		return nil, catalog{}, fmt.Errorf("discover ferretd runtimes: %w", err)
	}
	if list.DefaultRuntime == "" || len(list.Runtimes) == 0 {
		return nil, catalog{}, errors.New("ferretd returned an empty runtime catalog")
	}
	if err := verifyConfiguration(snapshot); err != nil {
		return nil, catalog{}, err
	}
	m.catalog = catalog{Default: list.DefaultRuntime, Entries: list.Runtimes}
	return m.daemon, m.catalog, nil
}

func readConfiguration(config settings) (configuration, error) {
	input := configuration{settings: config}
	if config.Endpoint != "" {
		if config.Executable != "" || config.ConfigPath != "" {
			return input, errors.New("daemon_endpoint cannot be combined with daemon_path or runtime_config; configure runtimes on the external daemon")
		}
		if strings.TrimSpace(config.TokenEnv) != config.TokenEnv || strings.ContainsAny(config.TokenEnv, "=\x00") {
			return input, errors.New("daemon_token_env must be an environment variable name")
		}
		return input, nil
	}
	if config.TokenEnv != "" {
		return input, errors.New("daemon_token_env requires daemon_endpoint")
	}
	if config.Executable != "" {
		path, err := canonicalFile(config.Executable)
		if err != nil {
			return input, fmt.Errorf("ferretd executable %q: %w", config.Executable, err)
		}
		input.Executable = path
	}
	if config.ConfigPath == "" {
		return input, nil
	}
	path, err := canonicalFile(config.ConfigPath)
	if err != nil {
		return input, fmt.Errorf("runtime configuration %q: %w", config.ConfigPath, err)
	}
	input.ConfigPath = path
	input.digest, err = fingerprint(path)
	return input, err
}

func verifyConfiguration(snapshot configuration) error {
	actual, err := readConfiguration(snapshot.settings)
	if err != nil || actual != snapshot {
		return errors.Join(errors.New("runtime configuration changed; reload runtimes with :FerretReload"), err)
	}
	return nil
}

func (m *runtime) close() error {
	m.cancel()
	m.mu.Lock()
	for _, r := range m.active {
		r.cancel()
	}
	m.mu.Unlock()
	m.work.Wait()
	return errors.Join(m.retire(false), m.debugCleanup)
}

func fingerprint(path string) ([32]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return [32]byte{}, err
	}
	return [32]byte(hash.Sum(nil)), nil
}

func canonicalFile(path string) (string, error) {
	value, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(value)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("expected a regular file")
	}
	return filepath.Abs(value)
}

func canonicalDirectory(path string) (string, error) {
	value, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(value)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("expected a directory")
	}
	return filepath.Abs(value)
}

func inside(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	return filepath.ToSlash(rel), err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (d *daemon) workspace(ctx context.Context, root string) (client.Workspace, error) {
	if d.process == nil {
		workspaces, err := d.conn.Workspaces().List(ctx)
		if err != nil {
			return client.Workspace{}, err
		}
		for _, workspace := range workspaces {
			if relative, err := filepath.Rel(workspace.Root, root); err == nil && relative == "." {
				return workspace, nil
			}
		}
		return client.Workspace{}, fmt.Errorf("workspace %q is not registered; ask the external ferretd owner to register it", root)
	}
	d.workspaces.Lock()
	defer d.workspaces.Unlock()
	if workspace, ok := d.registered[root]; ok {
		return workspace, nil
	}
	workspace, err := d.conn.Workspaces().Open(ctx, root)
	if err == nil {
		d.registered[root] = workspace
	}
	return workspace, err
}
