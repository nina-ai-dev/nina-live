// Package pluginhost runs one plugin module in a process of its own (s-5a657c06 step 3; IVX-PLT-002 §4: a child of
// the platform's supervisor, started at IVI Core's request). Its bounds hold from its first version: the interpreter
// (nothing compiled), a memory limit, a deadline on every call; a call the module does not answer (a Fault) restarts
// it, the count told in its log and on its view's events.
//
// It makes its own two sockets, with different access (the supervisor sets who may connect to each):
//
//   - MCP: POST /mcp only (Nina's MCP client calls its tools);
//   - UI: /ui/… and its routes, and GET /ui/events (its state as it changes: the module's plugin_event tells, and
//     the host's own plugin_restarted), for the car's view.
//
// The module reaches only the services its own plugin.yaml names (system.services), placed from the image's table; a
// name of another plugin's is not placed, so it cannot open it. A service with an audio part gets the audio facility
// through the car's audio service (ivxaudio), which knows the process by its supervisor.
package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-live/pluginhost/ivxaudio"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// Options of a host.
type Options struct {
	Dir  string // the installed plugin: its plugin.yaml and module
	Data string // its data folder (written by it alone)
	MCP  string // its MCP socket's path
	UI   string // its view's socket's path
	// Services: the image's table, name → where (unix:///run/mpd/socket); the module gets only its own names.
	Services map[string]string
	// Audio: the car's audio service's socket ("" none: the facility refuses); AudioHello only for
	// ivx-audiod-fixture (tests outside a supervisor).
	Audio, AudioHello string
	Pages             uint32        // its memory, 64 KiB pages (0: its manifest's module.limits, else 1024, 64 MiB)
	Deadline          time.Duration // each call's (0: its manifest's, else 5 s)
	Log               io.Writer
	// Backoff before a restart: the n-th waits min(Backoff·2^(n-1), 60 s) (0: 1 s)
	Backoff time.Duration
}

// Manifest is what the host reads of a plugin.yaml.
type Manifest struct {
	Name   string `yaml:"name"`
	Module struct {
		Wasm   string          `yaml:"wasm"`
		Tools  []wasmplug.Tool `yaml:"tools"`
		Routes []string        `yaml:"routes"`
		Limits struct {
			MemoryPages uint32 `yaml:"memory_pages"`
			CallMs      int    `yaml:"call_ms"`
		} `yaml:"limits"` // IVX-HMI §19 module.limits
	} `yaml:"module"`
	System struct {
		Services []struct {
			Name  string         `yaml:"name"`
			Audio map[string]any `yaml:"audio"`
		} `yaml:"services"`
	} `yaml:"system"`
}

// ReadManifest reads dir/plugin.yaml; a module is required.
func ReadManifest(dir string) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return m, err
	}
	if err := yaml.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("plugin.yaml: %w", err)
	}
	if m.Name == "" || m.Module.Wasm == "" || strings.Contains(m.Module.Wasm, "..") || filepath.IsAbs(m.Module.Wasm) {
		return m, errors.New("plugin.yaml: a name and its module (module.wasm, inside the plugin) are needed")
	}
	return m, nil
}

// OwnServices is the part of the image's table that the manifest names; the names it names that the image does not
// place come back too, to be said.
func OwnServices(m Manifest, table map[string]string) (own map[string]string, missing []string) {
	own = map[string]string{}
	for _, s := range m.System.Services {
		if where, ok := table[s.Name]; ok {
			own[s.Name] = where
		} else {
			missing = append(missing, s.Name)
		}
	}
	return own, missing
}

// Host is a running plugin.
type Host struct {
	o    Options
	m    Manifest
	wasm []byte
	own  map[string]string
	au   *ivxaudio.Client

	mu       sync.Mutex
	p        *wasmplug.Plugin
	alive    time.Time
	restarts int
	faulted  chan string // a call faulted: why
	pages    uint32      // the module's memory at its last growth told (module_memory)

	subs map[chan []byte]bool
}

// New reads the plugin and makes its host; nothing runs before Run.
func New(o Options) (*Host, error) {
	if o.Backoff <= 0 {
		o.Backoff = time.Second
	}
	if o.Log == nil {
		o.Log = os.Stderr
	}
	m, err := ReadManifest(o.Dir)
	if err != nil {
		return nil, err
	}
	if o.Pages == 0 { // its manifest's bounds (module.limits), else the host's
		o.Pages = m.Module.Limits.MemoryPages
	}
	if o.Pages == 0 {
		o.Pages = 1024
	}
	if o.Deadline <= 0 {
		o.Deadline = time.Duration(m.Module.Limits.CallMs) * time.Millisecond
	}
	if o.Deadline <= 0 {
		o.Deadline = 5 * time.Second
	}
	wasm, err := os.ReadFile(filepath.Join(o.Dir, m.Module.Wasm))
	if err != nil {
		return nil, err
	}
	h := &Host{o: o, m: m, wasm: wasm, faulted: make(chan string, 1), subs: map[chan []byte]bool{}}
	var missing []string
	h.own, missing = OwnServices(m, o.Services)
	for _, n := range missing {
		h.logf("its service %s is not placed here: it will be refused", n)
	}
	for _, s := range m.System.Services {
		if s.Audio != nil && o.Audio != "" && h.au == nil {
			h.au = ivxaudio.New(ivxaudio.Options{Socket: o.Audio, Stream: s.Name, Hello: o.AudioHello,
				Event: h.audioEvent, Alive: h.lastAnswer, Log: h.logf})
		}
	}
	return h, nil
}

func (h *Host) logf(format string, args ...any) {
	fmt.Fprintf(h.o.Log, "nina-plugin-host %s: "+format+"\n", append([]any{h.m.Name}, args...)...)
}

func (h *Host) lastAnswer() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.alive
}

// load starts the module once.
func (h *Host) load(ctx context.Context) error {
	c := wasmplug.Config{Name: h.m.Name, Data: h.o.Data, Tools: h.m.Module.Tools, Routes: h.m.Module.Routes,
		Services: h.own, Log: h.o.Log, Tick: -1, Interpret: true, MemoryPages: h.o.Pages, Deadline: h.o.Deadline,
		Tell: h.tell}
	if h.au != nil {
		c.Audio = h.au
	}
	p, err := wasmplug.Load(ctx, h.wasm, c)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.p, h.alive = p, time.Now()
	h.mu.Unlock()
	return nil
}

// tell: the module's posts; plugin_event is its view's.
func (h *Host) tell(action string, arg []byte) error {
	if action == "plugin_event" {
		h.publish(arg)
	}
	return nil
}

func (h *Host) publish(ev []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- append([]byte(nil), ev...):
		default: // a view that does not read misses an event; it reads /ui/state when it comes back
		}
	}
}

// call runs f on the module now; a Fault restarts it (Run's loop) and is the call's error.
func (h *Host) call(f func(p *wasmplug.Plugin) error) error {
	h.mu.Lock()
	p := h.p
	h.mu.Unlock()
	if p == nil {
		return errors.New("its module is restarting")
	}
	err := f(p)
	var ft *wasmplug.Fault
	if errors.As(err, &ft) {
		select {
		case h.faulted <- ft.Error():
		default:
		}
		return err
	}
	n := p.Pages()
	h.mu.Lock()
	h.alive = time.Now()
	grew := n > h.pages
	if grew {
		h.pages = n
	}
	h.mu.Unlock()
	if grew { // what the module needs, against its limit: told at each growth, never at each call
		h.logf("module_memory pages=%d of %d", n, h.o.Pages)
	}
	return err
}

func (h *Host) audioEvent(ev []byte) {
	h.call(func(p *wasmplug.Plugin) error { return p.AudioEvent(context.Background(), ev) })
}

// Run serves its two sockets and ticks its module every second until ctx ends; a Fault restarts the module after
// its backoff. Its sockets are removed when it ends.
func (h *Host) Run(ctx context.Context) error {
	if err := h.load(ctx); err != nil {
		return fmt.Errorf("its module: %w", err)
	}
	mcpL, err := listen(h.o.MCP)
	if err != nil {
		return err
	}
	defer os.Remove(h.o.MCP)
	uiL, err := listen(h.o.UI)
	if err != nil {
		mcpL.Close()
		return err
	}
	defer os.Remove(h.o.UI)
	mcpS := &http.Server{Handler: http.HandlerFunc(h.serveMCP)}
	uiS := &http.Server{Handler: http.HandlerFunc(h.serveUI)}
	go mcpS.Serve(mcpL)
	go uiS.Serve(uiL)
	defer func() {
		mcpS.Close()
		uiS.Close()
		if h.au != nil {
			h.au.Close()
		}
		h.mu.Lock()
		p := h.p
		h.p = nil
		h.mu.Unlock()
		if p != nil {
			p.Close(context.Background())
		}
	}()
	h.logf("serving (MCP %s, UI %s)", h.o.MCP, h.o.UI)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			h.call(func(p *wasmplug.Plugin) error { return p.Tick(ctx) })
		case why := <-h.faulted:
			if err := h.restart(ctx, why); err != nil {
				return err
			}
		}
	}
}

// restart: the module closed and loaded again, the count told; its audio given back first (it was not playing).
func (h *Host) restart(ctx context.Context, why string) error {
	h.mu.Lock()
	p := h.p
	h.p = nil
	h.restarts++
	n := h.restarts
	h.mu.Unlock()
	if p != nil {
		p.Close(context.Background())
	}
	if h.au != nil {
		h.au.Do(ctx, "release", "")
	}
	wait := min(h.o.Backoff<<min(n-1, 6), time.Minute)
	h.logf("its module did not answer (%s): restart %d in %v", why, n, wait)
	h.publish([]byte(fmt.Sprintf(`{"kind":"plugin_restarted","data":{"count":%d,"why":%q}}`, n, why)))
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(wait):
	}
	if err := h.load(ctx); err != nil {
		return fmt.Errorf("its module did not start again (restart %d): %w", n, err)
	}
	return nil
}

func listen(path string) (net.Listener, error) {
	if path == "" {
		return nil, errors.New("a socket's path is needed")
	}
	os.Remove(path) // one left by a host that ended without removing it
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil { // who may connect is the supervisor's group
		l.Close()
		return nil, err
	}
	return l, nil
}

// serveMCP: POST /mcp, nothing else.
func (h *Host) serveMCP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" {
		http.Error(w, "this socket answers POST /mcp only", http.StatusNotFound)
		return
	}
	h.forward(w, r)
}

// serveUI: its view's routes and its events; never /mcp.
func (h *Host) serveUI(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/ui/events" && r.Method == http.MethodGet:
		h.events(w, r)
	case r.URL.Path == "/mcp":
		http.Error(w, "this socket is its view's: /ui/… only", http.StatusNotFound)
	default:
		h.forward(w, r)
	}
}

func (h *Host) forward(w http.ResponseWriter, r *http.Request) {
	var resp *http.Response
	err := h.call(func(p *wasmplug.Plugin) error {
		var err error
		resp, err = p.RoundTrip(r)
		return err
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// events: server-sent events, one per change, until the view goes.
func (h *Host) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming here", http.StatusInternalServerError)
		return
	}
	ch := make(chan []byte, 16)
	h.mu.Lock()
	h.subs[ch] = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.subs, ch); h.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", ev)
			fl.Flush()
		}
	}
}

// Restarts is how many times its module was restarted.
func (h *Host) Restarts() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.restarts
}
