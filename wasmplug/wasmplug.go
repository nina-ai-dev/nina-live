// Package wasmplug runs a plugin's code inside Nina's own process: a WASM module (a Go plugin built with
// GOOS=wasip1 GOARCH=wasm -buildmode=c-shared) on wazero, a pure-Go WebAssembly runtime. No process, port or release
// binary per machine: one module for every architecture, loaded from the plugin's folder, and unloaded (Close) to load
// a new one while Nina runs (the maintainer, 2026-12-05: plugins in her process, reloadable).
//
// The module keeps its own Go runtime (its memory, its goroutines); Nina and the module meet at a few functions:
//
//	the module's exports     nina_alloc(n) ptr          a buffer for Nina to write a request into
//	                         nina_start()               set up: its settings, its routes, its loop
//	                         nina_serve(ptr, n) answer  one HTTP request to its routes (MCP, its card's /ui/*)
//	                         nina_tick()                its goroutines run (a module runs only while called)
//	Nina's imports ("nina")  http(ptr, n) id<<32|len    the module's HTTP (it has no sockets): Nina makes it
//	                         take(id, ptr)              the answer copied into the module's buffer
//
// A request and an answer are JSON (wire). A request to http://nina/… is Nina's own (her panel's handler, in her
// process); any other goes out through Out. Its data folder is mounted at /data. One call at a time: a module is one
// thread, so its requests, ticks and start take turns (mu).
package wasmplug

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// NinaHost is the host name a module uses for Nina's own panel (http://nina/api/do).
const NinaHost = "nina"

// Host is the one execution environment her plugins share (the maintainer, 2026-12-05): one wazero runtime, its
// engine and compile cache, WASI and Nina's functions instantiated once. Each plugin is its own instance in it, with its
// own memory (a Go-built module carries its own Go runtime: two cannot share one).
type Host struct {
	rt      wazero.Runtime
	mu      sync.Mutex
	plugins map[string]*Plugin // instance name → its plugin (Nina's functions find their caller by it)
	seq     int
}

// NewHost makes the shared environment (cache: compiled modules kept across her runs; nil none).
func NewHost(ctx context.Context, cache wazero.CompilationCache) (*Host, error) {
	rc := wazero.NewRuntimeConfig()
	if cache != nil {
		rc = rc.WithCompilationCache(cache)
	}
	h := &Host{rt: wazero.NewRuntimeWithConfig(ctx, rc), plugins: map[string]*Plugin{}}
	wasi_snapshot_preview1.MustInstantiate(ctx, h.rt)
	_, err := h.rt.NewHostModuleBuilder("nina").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, ptr, n uint32) uint64 {
		return h.caller(m).hostHTTP(ctx, m, ptr, n)
	}).Export("http").
		NewFunctionBuilder().WithFunc(func(ctx context.Context, m api.Module, id, ptr uint32) {
		h.caller(m).hostTake(ctx, m, id, ptr)
	}).Export("take").
		Instantiate(ctx)
	if err != nil {
		h.rt.Close(ctx)
		return nil, err
	}
	return h, nil
}

func (h *Host) caller(m api.Module) *Plugin {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.plugins[m.Name()]
}

// Close ends the environment and every plugin in it.
func (h *Host) Close(ctx context.Context) error { return h.rt.Close(ctx) }

// Config is how a module is loaded.
type Config struct {
	Name  string            // the plugin's name (its log lines)
	Data  string            // its data folder, mounted at /data ("" none)
	Env   map[string]string // its environment (NINA_PLUGIN_DATA=/data and NINA_URL=http://nina are set)
	Nina  http.Handler      // her panel, for the module's requests to http://nina
	Out   http.RoundTripper // its other HTTP (nil: http.DefaultTransport)
	Log   io.Writer         // its stdout and stderr
	Tick  time.Duration     // how often its goroutines run (0: a second; <0: never, the caller ticks)
	Cache wazero.CompilationCache
}

// Plugin is a loaded module.
type Plugin struct {
	c       Config
	h       *Host
	own     bool // its host is its own (Load), closed with it
	code    wazero.CompiledModule
	mod     api.Module
	alloc   api.Function
	serve   api.Function
	tick    api.Function
	mu      sync.Mutex
	answers map[uint32][]byte
	next    uint32
	stop    chan struct{}
	done    chan struct{}
}

type wire struct {
	Method string      `json:"method,omitempty"`
	URL    string      `json:"url,omitempty"`
	Status int         `json:"status,omitempty"`
	Header http.Header `json:"header,omitempty"`
	Body   []byte      `json:"body,omitempty"`
	Error  string      `json:"error,omitempty"`
}

// Load compiles and starts a module in an environment of its own (a test, a tool); Nina's plugins share one (Host.Load).
func Load(ctx context.Context, wasm []byte, c Config) (*Plugin, error) {
	h, err := NewHost(ctx, c.Cache)
	if err != nil {
		return nil, err
	}
	p, err := h.Load(ctx, wasm, c)
	if err != nil {
		h.Close(ctx)
		return nil, err
	}
	p.own = true
	return p, nil
}

// Load compiles (or takes from the cache) and starts a module as one more instance in the shared environment.
func (h *Host) Load(ctx context.Context, wasm []byte, c Config) (*Plugin, error) {
	if c.Log == nil {
		c.Log = io.Discard
	}
	if c.Out == nil {
		c.Out = http.DefaultTransport
	}
	p := &Plugin{c: c, h: h, answers: map[uint32][]byte{}}
	var err error
	if p.code, err = h.rt.CompileModule(ctx, wasm); err != nil {
		return nil, fmt.Errorf("%s: %w", c.Name, err)
	}
	h.mu.Lock()
	h.seq++
	inst := fmt.Sprintf("%s#%d", c.Name, h.seq) // unique in the environment: a reload's new instance beside the old
	h.plugins[inst] = p
	h.mu.Unlock()
	fail := func(err error) (*Plugin, error) {
		p.forget(ctx, inst)
		return nil, fmt.Errorf("%s: %w", c.Name, err)
	}
	mc := wazero.NewModuleConfig().WithName(inst).WithStartFunctions("_initialize").
		WithStdout(c.Log).WithStderr(c.Log).WithRandSource(rand.Reader).
		WithSysWalltime().WithSysNanotime().WithSysNanosleep().
		WithEnv("NINA_URL", "http://"+NinaHost)
	if c.Data != "" {
		mc = mc.WithFSConfig(wazero.NewFSConfig().WithDirMount(c.Data, "/data")).WithEnv("NINA_PLUGIN_DATA", "/data")
	}
	for k, v := range c.Env {
		mc = mc.WithEnv(k, v)
	}
	if p.mod, err = h.rt.InstantiateModule(ctx, p.code, mc); err != nil {
		return fail(err)
	}
	p.alloc, p.serve, p.tick = p.mod.ExportedFunction("nina_alloc"), p.mod.ExportedFunction("nina_serve"), p.mod.ExportedFunction("nina_tick")
	start := p.mod.ExportedFunction("nina_start")
	if p.alloc == nil || p.serve == nil || p.tick == nil || start == nil {
		return fail(errors.New("not a Nina plugin module (nina_alloc, nina_start, nina_serve, nina_tick)"))
	}
	p.mu.Lock()
	_, err = start.Call(ctx)
	p.mu.Unlock()
	if err != nil {
		return fail(fmt.Errorf("nina_start: %w", err))
	}
	if c.Tick >= 0 {
		every := c.Tick
		if every == 0 {
			every = time.Second
		}
		p.stop, p.done = make(chan struct{}), make(chan struct{})
		go p.ticks(every)
	}
	// loading leaves its garbage (the module decoded, its code read in: tens of MB) on Go's heap, which gives memory
	// back to the system only slowly: given back now, a plugin costs her what it keeps (2026-12-05: ~200 MB otherwise)
	debug.FreeOSMemory()
	return p, nil
}

// forget takes an instance out of the environment: its memory and its compiled code freed.
func (p *Plugin) forget(ctx context.Context, inst string) {
	if p.mod != nil {
		p.mod.Close(ctx)
	}
	if p.code != nil {
		p.code.Close(ctx)
	}
	p.h.mu.Lock()
	delete(p.h.plugins, inst)
	p.h.mu.Unlock()
}

func (p *Plugin) ticks(every time.Duration) {
	defer close(p.done)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			if err := p.Tick(context.Background()); err != nil {
				fmt.Fprintf(p.c.Log, "%s: tick: %v\n", p.c.Name, err)
				return
			}
		}
	}
}

// Tick runs the module's goroutines once (Load's ticker does, unless Config.Tick < 0).
func (p *Plugin) Tick(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return errors.New("closed")
	}
	_, err := p.tick.Call(ctx)
	return err
}

// RoundTrip hands an HTTP request to the module's routes: a Plugin is an http.RoundTripper, so whatever called a
// plugin's process over HTTP (her MCP client, her card's plugin_call) calls the module the same way.
func (p *Plugin) RoundTrip(r *http.Request) (*http.Response, error) {
	q := wire{Method: r.Method, URL: r.URL.RequestURI(), Header: r.Header}
	if r.Body != nil {
		b, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil {
			return nil, err
		}
		q.Body = b
	}
	in, _ := json.Marshal(q)
	ctx := r.Context()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return nil, fmt.Errorf("%s is not loaded", p.c.Name)
	}
	res, err := p.alloc.Call(ctx, uint64(len(in)))
	if err != nil {
		return nil, err
	}
	ptr := uint32(res[0])
	if !p.mod.Memory().Write(ptr, in) {
		return nil, errors.New("its memory: out of range")
	}
	res, err = p.serve.Call(ctx, uint64(ptr), uint64(len(in)))
	if err != nil {
		return nil, err
	}
	out, ok := p.mod.Memory().Read(uint32(res[0]>>32), uint32(res[0]))
	if !ok {
		return nil, errors.New("its answer: out of range")
	}
	var a wire
	if err := json.Unmarshal(out, &a); err != nil {
		return nil, fmt.Errorf("its answer: %w", err)
	}
	if a.Error != "" && a.Status == 0 {
		return nil, errors.New(a.Error)
	}
	return &http.Response{StatusCode: a.Status, Status: fmt.Sprintf("%d %s", a.Status, http.StatusText(a.Status)),
		Header: a.Header, Body: io.NopCloser(bytes.NewReader(a.Body)), ContentLength: int64(len(a.Body)),
		Request: r, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}, nil
}

// hostHTTP: the module's request, made by Nina (her own panel in her process; anything else out), its answer kept
// for take. Called inside a call into the module, so p.mu is held.
func (p *Plugin) hostHTTP(ctx context.Context, m api.Module, ptr, n uint32) uint64 {
	var a wire
	if b, ok := m.Memory().Read(ptr, n); !ok {
		a.Error = "the request: out of range"
	} else if err := json.Unmarshal(b, &a); err != nil {
		a = wire{Error: "the request: " + err.Error()}
	} else {
		a = p.do(ctx, a)
	}
	out, _ := json.Marshal(a)
	p.next++
	p.answers[p.next] = out
	return uint64(p.next)<<32 | uint64(len(out))
}

func (p *Plugin) hostTake(_ context.Context, m api.Module, id, ptr uint32) {
	b := p.answers[id]
	delete(p.answers, id)
	m.Memory().Write(ptr, b)
}

func (p *Plugin) do(ctx context.Context, q wire) wire {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, q.Method, q.URL, bytes.NewReader(q.Body))
	if err != nil {
		return wire{Error: err.Error()}
	}
	r.Header = q.Header
	if r.Header == nil {
		r.Header = http.Header{}
	}
	if strings.EqualFold(r.URL.Hostname(), NinaHost) { // her own panel, in her process
		if p.c.Nina == nil {
			return wire{Error: "no panel for this plugin"}
		}
		w := httptest.NewRecorder()
		p.c.Nina.ServeHTTP(w, r)
		return wire{Status: w.Code, Header: w.Header(), Body: w.Body.Bytes()}
	}
	resp, err := p.c.Out.RoundTrip(r)
	if err != nil {
		return wire{Error: err.Error()}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return wire{Error: err.Error()}
	}
	return wire{Status: resp.StatusCode, Header: resp.Header, Body: b}
}

// Close stops its ticks and takes it out of the environment (its memory, its compiled code unless cached).
func (p *Plugin) Close(ctx context.Context) error {
	if p.stop != nil {
		close(p.stop)
		<-p.done
		p.stop = nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return nil
	}
	p.forget(ctx, p.mod.Name())
	p.mod = nil
	if p.own {
		return p.h.Close(ctx)
	}
	return nil
}

// MemoryBytes is the module's own memory now (its Go heap and runtime live there).
func (p *Plugin) MemoryBytes() uint32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return 0
	}
	return p.mod.Memory().Size()
}
