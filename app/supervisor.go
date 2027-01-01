package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-core/tasks"
	"github.com/nina-ai-dev/nina-live/mcp"
)

// A plugin's lifecycle without restarting her (subject plugin-lifecycle, step 1): each plugin's module under its own
// supervisor, a small state machine:
//
//	starting → ready → (its load fails) → restarting → starting …
//	         ↘ failed (not ready in time; its last error kept)
//	stopping → stopped (disabled, or between the versions of an upgrade)
//
// Every start is a new generation with a new token: what a replaced generation tells is refused (its token is gone).
// The address (NAME.plugin.nina) stays the plugin's for her whole run, so what holds it (her tasks' MCP tools, her
// home, her screen's media, her WhatsApp) reaches the new generation. "ready" is its module loaded (and, with mcp:
// true, its MCP answering initialize). On a later ready her side is set up again where the plugin keeps state of hers
// (her home's wiring, the groups her WhatsApp shows): onReady. (Until 2026-12-09 a plugin could be a process of its
// own, under the same supervisor: processes.go.)
//
// One plugin at a time changes: Restart, Stop, Start, Upgrade (the old version stopped, the new one started; not ready
// in time: the old one again, the upgrade said failed). Status is what her panel shows.

// readyIn is how long a plugin has to become ready.
var readyIn = 60 * time.Second

// restartWait is the first wait before a stopped process is started again (doubling to a minute while it keeps
// stopping early).
var restartWait = 5 * time.Second

// PluginStatus is one plugin as her panel shows it.
type PluginStatus struct {
	Name       string `json:"name"`
	State      string `json:"state"` // starting, ready, restarting, failed, stopping, stopped
	Generation int    `json:"generation"`
	Addr       string `json:"addr"`
	Since      string `json:"since"`
	Error      string `json:"error,omitempty"` // the last one
}

// plugSup supervises one plugin's module.
type plugSup struct {
	pp   atomic.Pointer[procs] // whose (her home's, started before her, moves to her procs: adopt)
	name string
	pl   Plugin
	proc Process
	addr string // hers for her whole run
	data string

	mu       sync.Mutex
	bin      string
	state    string
	since    time.Time
	gen      int
	lastErr  string
	stop     context.CancelFunc // the current generation's
	done     chan struct{}      // closed when the current generation's process has ended
	readyCh  chan bool          // the current generation's readiness (true ready, false not in time or ended)
	wait     time.Duration
	tools    []tasks.Tool // its MCP tools for her tasks (listed at each ready)
	toolsGen int          // the generation they were listed from: only the current one's are offered
	onReady  []func(ctx context.Context)
	disabled bool // stopped on purpose: not started again
}

// P is the procs it belongs to now.
func (s *plugSup) P() *procs { return s.pp.Load() }

func newToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// launch starts one plugin's process under its supervisor and returns its address; its MCP tools are dialled for her
// tasks once it is ready.
func (p *procs) launch(ctx context.Context, pl Plugin, proc Process, bin string) (string, error) {
	addr := pl.Name + moduleHost // a module: reached by its name, in her process
	data := filepath.Join(p.data, pl.Name)
	if err := os.MkdirAll(data, 0o700); err != nil {
		return "", fmt.Errorf("its data folder: %v", err)
	}
	s := &plugSup{name: pl.Name, pl: pl, proc: proc, addr: addr, data: data, bin: bin, wait: restartWait}
	p.mu.Lock()
	if p.running == nil {
		p.running, p.tokens = map[string]string{}, map[string]string{}
	}
	if p.sups == nil {
		p.sups = map[string]*plugSup{}
	}
	if p.root == nil {
		p.root = ctx
	}
	s.pp.Store(p)
	p.sups[pl.Name] = s
	p.running[pl.Name] = addr
	p.mu.Unlock()
	if proc.Channel == "whatsapp" && p.whatsapp != nil {
		w := &remoteWhatsApp{p: p, name: pl.Name}
		s.onReady = append(s.onReady, func(context.Context) { w.again() })
		p.whatsapp(w)
	}
	if onLayer(proc) { // her side of its channel is hers (channels.go)
		p.attachChannel(pl.Name, proc)
	}
	s.begin()
	return addr, nil
}

// sup is a plugin's supervisor (nil: none).
func (p *procs) sup(name string) *plugSup {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sups[name]
}

// setToken makes token the plugin's only one (its earlier generation's refused from now on); "" none.
func (p *procs) setToken(name, token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tokens == nil {
		p.tokens = map[string]string{}
	}
	for t, n := range p.tokens {
		if n == name {
			delete(p.tokens, t)
		}
	}
	if token != "" {
		p.tokens[token] = name
	}
}

func (s *plugSup) set(state, err string) {
	s.mu.Lock()
	s.state, s.since = state, time.Now()
	if err != "" {
		s.lastErr = err
	}
	s.mu.Unlock()
	if s.P().changed != nil {
		s.P().changed()
	}
	if h := s.P().health; h != nil { // its module's state in her world (docs/design/plugin-health.md)
		if m := moduleOf[state]; m != "" {
			ref := ""
			if m == "failed" {
				ref = err
			}
			h(s.name, "module", m, ref)
		}
	}
}

// moduleOf: a supervisor's state as the world's module (running, starting, failed, stopped).
var moduleOf = map[string]string{"starting": "starting", "restarting": "starting", "ready": "running",
	"failed": "failed", "stopping": "stopped", "stopped": "stopped"}

// begin starts a new generation: a new token, the process, its readiness watched.
func (s *plugSup) begin() {
	ctx, cancel := context.WithCancel(s.P().root)
	token := newToken()
	s.mu.Lock()
	s.gen++
	gen, bin, cfg := s.gen, s.bin, mustJSON(s.pl.Config)
	s.stop, s.done, s.readyCh, s.disabled = cancel, make(chan struct{}), make(chan bool, 1), false
	done, ready := s.done, s.readyCh
	s.mu.Unlock()
	s.P().setToken(s.name, token)
	s.set("starting", "")
	env := append(os.Environ(), "NINA_PLUGIN_NAME="+s.name, "NINA_PLUGIN_LISTEN="+s.addr, "NINA_PLUGIN_DATA="+s.data,
		"NINA_URL="+s.P().panel, "NINA_PLUGIN_CONFIG="+string(cfg), "NINA_PLUGIN_TOKEN="+token)
	exited := make(chan struct{})
	go s.runModule(ctx, gen, bin, env, done, exited)
	go s.watch(ctx, gen, exited, ready)
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// again: a new generation after the wait (5 s, doubling to a minute while it keeps stopping within a minute).
func (s *plugSup) again(ctx context.Context, gen int, t0 time.Time) {
	s.mu.Lock()
	if time.Since(t0) > time.Minute {
		s.wait = restartWait
	}
	wait := s.wait
	s.wait = min(2*s.wait, time.Minute)
	s.mu.Unlock()
	s.P().logf("plugin %s: stopped (%s): again in %v", s.name, s.status().Error, wait)
	select {
	case <-ctx.Done():
		return
	case <-time.After(wait):
	}
	s.mu.Lock()
	current := s.gen == gen && !s.disabled
	s.mu.Unlock()
	if current {
		s.begin()
	}
}

// watch waits for the generation's readiness: then its setup again (onReady) and, the first time, its tools.
func (s *plugSup) watch(ctx context.Context, gen int, exited chan struct{}, ready chan bool) {
	ok := s.awaitReady(ctx, exited)
	s.mu.Lock()
	current := s.gen == gen
	s.mu.Unlock()
	if !current || ctx.Err() != nil {
		ready <- false
		return
	}
	if !ok {
		select {
		case <-exited: // run says why and starts it again
		default:
			s.set("failed", fmt.Sprintf("not ready in %v", readyIn))
		}
		ready <- false
		return
	}
	s.set("ready", "")
	s.P().logf("plugin %s: ready (generation %d)", s.name, gen)
	s.mu.Lock()
	hooks := append([]func(context.Context){}, s.onReady...)
	s.mu.Unlock()
	for _, h := range hooks {
		h(ctx)
	}
	if r := s.P().ready; r != nil {
		go r(s.name)
	}
	if s.proc.MCP {
		go s.listTools(ctx, gen) // its tools as this generation has them (a new version may bring others)
	}
	ready <- true
}

// awaitReady: its MCP server answers initialize (without MCP: its address takes a connection) within readyIn.
func (s *plugSup) awaitReady(ctx context.Context, exited chan struct{}) bool {
	deadline := time.Now().Add(readyIn)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false
		case <-exited:
			return false
		default:
		}
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		var err error
		if s.proc.MCP {
			_, err = mcp.Dial(cctx, mcp.Server{Name: s.name, URL: "http://" + s.addr + "/mcp", Bare: true})
		} else if !modules.has(s.addr) {
			err = fmt.Errorf("not loaded yet")
		}
		cancel()
		if err == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-exited:
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return false
}

// end stops the current generation and waits for its process to end.
func (s *plugSup) end() {
	s.mu.Lock()
	stop, done := s.stop, s.done
	s.disabled = true
	s.mu.Unlock()
	if stop == nil {
		return
	}
	s.set("stopping", "")
	stop()
	<-done
	s.P().setToken(s.name, "")
	s.set("stopped", "")
	s.P().logf("plugin %s: stopped (asked)", s.name)
}

// startReady starts a new generation and waits for it: an error when it is not ready in time.
func (s *plugSup) startReady() error {
	s.mu.Lock()
	s.wait = restartWait
	s.mu.Unlock()
	s.begin()
	s.mu.Lock()
	ready := s.readyCh
	s.mu.Unlock()
	if !<-ready {
		st := s.status()
		return fmt.Errorf("plugin %s: not ready (%s)", s.name, firstOf(st.Error, st.State))
	}
	return nil
}

func (s *plugSup) status() PluginStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return PluginStatus{Name: s.name, State: s.state, Generation: s.gen, Addr: s.addr,
		Since: s.since.Format(time.RFC3339), Error: s.lastErr}
}

// listTools lists a generation's MCP tools for her tasks: each call checked to reach that generation (a call to a
// process replaced since, stopped or restarting, is refused, never sent to whatever answers at its address).
func (s *plugSup) listTools(ctx context.Context, gen int) {
	p := s.P()
	ts := p.dial(ctx, s.name, "http://"+s.addr+"/mcp")
	out := make([]tasks.Tool, 0, len(ts))
	once := onceOf(expand(s.pl.Path))
	for _, t := range ts {
		t.Once = once[t.Name]
		call := t.Call
		t.Call = func(ctx context.Context, args map[string]any) (string, string) {
			s.mu.Lock()
			now, state := s.gen, s.state
			s.mu.Unlock()
			if now != gen || state != "ready" {
				return "error", fmt.Sprintf("plugin %s changed since this task began (generation %d, now %d, %s): not called", s.name, gen, now, state)
			}
			st, text := call(ctx, args)
			if !(metishome.Outcome{Status: st}).Failed() {
				p.touched(ctx, s.name) // her agenda's plugin: every card showing it follows
			}
			return st, text
		}
		if p.tool != nil {
			t = p.tool(t)
		}
		out = append(out, t)
	}
	out = tied(s.name, expand(s.pl.Path), out, p.judge, p.it, p.confirm, p.logf, p.hold) // by its ontology.yaml: the unnamed hidden, deeds judged
	out = withPersonAsks(s.name, expand(s.pl.Path), out, p.confirm, p.which)             // its own check's ask: held for the person's yes; its several: which one (askperson.go)
	s.mu.Lock()
	current := s.gen == gen
	if current {
		s.tools, s.toolsGen = out, gen
	}
	s.mu.Unlock()
	if current && ctx.Err() == nil {
		p.logf("plugin %s: %d tools for her tasks (generation %d)", s.name, len(out), gen)
	}
}

// Tools are her plugins' tools for a task starting now: those of the plugins ready now, by plugin name.
func (p *procs) Tools() []tasks.Tool {
	return p.toolsFor(func(string) bool { return true })
}

func (p *procs) toolsFor(allowed func(string) bool) []tasks.Tool {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	sups := make([]*plugSup, 0, len(p.sups))
	for _, s := range p.sups {
		if allowed(s.name) {
			sups = append(sups, s)
		}
	}
	p.mu.Unlock()
	sort.Slice(sups, func(i, j int) bool { return sups[i].name < sups[j].name })
	var out []tasks.Tool
	for _, s := range sups {
		s.mu.Lock()
		if s.state == "ready" && s.toolsGen == s.gen {
			out = append(out, s.tools...)
		}
		s.mu.Unlock()
	}
	return out
}

var errNoPlugin = errors.New("no such plugin running")

// RestartPlugin restarts one plugin's process (her and the others go on); an error when it is not ready again in time.
func (p *procs) RestartPlugin(name string) error {
	s := p.sup(name)
	if s == nil {
		return fmt.Errorf("%s: %w", name, errNoPlugin)
	}
	s.end()
	return s.startReady()
}

// StopPlugin stops one plugin's process (disabled until StartPlugin).
func (p *procs) StopPlugin(name string) error {
	s := p.sup(name)
	if s == nil {
		return fmt.Errorf("%s: %w", name, errNoPlugin)
	}
	s.end()
	return nil
}

// StartPlugin starts a stopped plugin's process again.
func (p *procs) StartPlugin(name string) error {
	s := p.sup(name)
	if s == nil {
		return fmt.Errorf("%s: %w", name, errNoPlugin)
	}
	if st := s.status().State; st != "stopped" {
		return fmt.Errorf("plugin %s is %s", name, st)
	}
	return s.startReady()
}

// UpgradePlugin changes a plugin's version: its process stopped, swap puts the new version's files in place, its
// module (the one plugin.yaml names at path, the new version's: "" the same) started; not ready in time: back puts the
// old version's files back and the old one runs again, and the upgrade is an error. The new version keeps the address and her side of it.
func (p *procs) UpgradePlugin(name, path string, swap, back func() error) error {
	s := p.sup(name)
	if s == nil {
		return fmt.Errorf("%s: %w", name, errNoPlugin)
	}
	s.mu.Lock()
	oldBin, oldPath, oldProc := s.bin, s.pl.Path, s.proc
	s.mu.Unlock()
	s.end()
	if err := swap(); err != nil {
		if e := s.startReady(); e != nil {
			return fmt.Errorf("plugin %s: its new version not put in place (%v), and the old one not ready again: %v", name, err, e)
		}
		return fmt.Errorf("plugin %s: its new version not put in place: %v (the old one runs)", name, err)
	}
	if path == "" {
		path = oldPath
	}
	// the new version's manifest as a whole: its tools (Nina serves its MCP from them), sign-ins and channel, not only
	// its file (Pascal, 2026-12-11: google-services 0.12.0 ran with 0.11.0's tools, its new deed missing until a restart)
	proc, bin, ok, err := pluginProcess(expand(path))
	if err == nil && ok {
		s.mu.Lock()
		s.bin, s.pl.Path, s.proc = bin, path, proc
		s.mu.Unlock()
		if err = s.startReady(); err == nil {
			return nil
		}
		s.end()
	} else if err == nil {
		err = errors.New("its new version declares no module")
	}
	why := err
	if err := back(); err != nil {
		return fmt.Errorf("plugin %s: the upgrade failed (%v) and its old version's files did not come back: %v", name, why, err)
	}
	s.mu.Lock()
	s.bin, s.pl.Path, s.proc = oldBin, oldPath, oldProc
	s.mu.Unlock()
	if err := s.startReady(); err != nil {
		return fmt.Errorf("plugin %s: the upgrade failed (%v), rolled back, and the old version is not ready: %v", name, why, err)
	}
	s.mu.Lock()
	s.lastErr = "upgrade rolled back: " + why.Error()
	s.mu.Unlock()
	return fmt.Errorf("plugin %s: the upgrade failed (%v): rolled back, the old version runs", name, why)
}

// Status is every plugin process as her panel shows it, by name.
func (p *procs) Status() []PluginStatus {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	sups := make([]*plugSup, 0, len(p.sups))
	for _, s := range p.sups {
		sups = append(sups, s)
	}
	p.mu.Unlock()
	out := make([]PluginStatus, 0, len(sups))
	for _, s := range sups {
		out = append(out, s.status())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
