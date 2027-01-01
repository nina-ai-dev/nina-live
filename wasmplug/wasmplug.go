// Package wasmplug runs a plugin's code inside Nina's own process: a WASM module (a Go plugin built with
// GOOS=wasip1 GOARCH=wasm -buildmode=c-shared) on wazero, a pure-Go WebAssembly runtime. No process, port or release
// binary per machine: one module for every architecture, loaded from the plugin's folder, and unloaded (Close) to load
// a new one while Nina runs (the maintainer, 2026-12-05: plugins in her process, reloadable).
//
// The contract is ABI.md: the frameworks are Nina's (HTTP with TLS, JSON, MCP, settings, crypto, QR codes) and a
// module carries only what is its own, since a plugin's cost in her process is its code. Nina calls a module's few
// exports (nina_in, nina_start, nina_tick, nina_tool, nina_ui) and it calls her facilities (module "nina"); values
// pass as bytes in its memory, through buffers made once, so a call between them allocates nothing.
//
// One runtime per plugin (a runtime shared by all saved nothing measurable, and each loads and unloads alone). One
// call at a time: a module is one thread, so its ticks, tools and card calls take turns (mu).
package wasmplug

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"

	"github.com/nina-ai-dev/nina-core/taste"
)

// Tool is one of a plugin's MCP tools (plugin.yaml): Nina serves MCP for it and calls nina_tool.
type Tool struct {
	Name        string         `yaml:"name" json:"name"`
	Description string         `yaml:"description" json:"description"`
	Schema      map[string]any `yaml:"input_schema" json:"inputSchema"`
	// Read: it only reads, and is her voice's own read too, with no task (app/pluginreads.go); not served over MCP
	Read bool `yaml:"read" json:"-"`
	// Voice: a deed her voice makes herself, in her turn, its answer awaited there (app/pluginreads.go): judged by her
	// rules as her tasks' calls are (its ontology.yaml's deed), and by her gate as a request; her tasks keep it too
	Voice bool `yaml:"voice" json:"-"`
	// Once: one wish is one call (the user, 2027-01-01: a photo; a search may be made again): a further call for the same
	// wish, her voice's or a task's, is given the first one's answer (nina-core dialoguegate/once.go, tasks.Tool.Once)
	Once bool `yaml:"once" json:"-"`
}

// Config is how a module is loaded.
type Config struct {
	Name string // the plugin's name (its log lines)
	Data string // its data folder: its settings are its file "config" there
	// Shown: her screens' folder of plugins' pictures (camera show: NAME.jpg), served at /plugin-shown/ to her
	// household's screens only; "": none shown
	Shown string
	Env   map[string]string // its environment
	Tools []Tool            // its MCP tools
	// Routes: Nina's own calls that reach its nina_ui besides its card's /ui/…: a path ending in "/" is a prefix
	// ("/whatsapp/": a channel's settings), any other is exact ("/nina/answer": her task's answer). Only her calls
	// (pluginHTTP) reach them; a card's plugin_call stays under /ui/ (app/processes.go).
	Routes []string
	Tell   func(action string, arg []byte) error // its posts to her actions (the caller adds who it is)
	Home   func(query string) ([]byte, error)    // its questions about her home (the home facility; nil: none answered)
	// Chat: a channel plugin's messages to her (chat_in: a message's JSON; her answer says what she did). nil: not a
	// channel plugin (its chat_in refused). docs/design/channels.md
	Chat func(msg string) (string, error)
	// Taste: her taste (the taste facility), asked at each call: nil, or a nil answer (her world not open yet), a taste
	// of the plugin's own in memory. Token: an access token of a sign-in she holds, by name (the token facility; nil:
	// none). taste.go, token.go
	Taste func() taste.Client
	Token func(ctx context.Context, name string, renew bool) (string, error)
	// Project: the project a sign-in's calls count on (Google's x-goog-user-project: the person's own, her setup's
	// tasks project), by name; "" none known (the token facility's `NAME project`; nil: none). token.go
	Project func(name string) string
	// Models: a sign-in's models in order, comma-separated (her Gemini: her tasks' model, then their fallbacks); ""
	// none (the token facility's `NAME models`; nil: none). token.go
	Models func(name string) string
	// SignIns: the sign-ins it may ask Token for (plugin.yaml module: signin:); their files in its data folder
	// (NAME-token.json) are refused to its data_get
	SignIns []string
	Now     func() time.Time  // her clock (the clock facility and nina_tick's time; nil: time.Now)
	Out     http.RoundTripper // its HTTP (nil: http.DefaultTransport)
	Log     io.Writer         // its log lines (and stdout, stderr)
	Tick    time.Duration     // how often nina_tick (0: a second; <0: never, the caller ticks)
	Cache   wazero.CompilationCache
	// Services: where each service its plugin.yaml names (system.services) is here, tcp://host:port or
	// unix:///path (her setting on a host, the image's table in the car): a module opens service://NAME (stream.go)
	// and learns no address. A name not here is refused.
	Services map[string]string
	// its sockets' connections (nil: the network's; tests give a pipe) and TLS (nil: the system's roots)
	SockDial func(ctx context.Context, network, addr string) (net.Conn, error)
	SockTLS  *tls.Config
	// Confirm: a server asks the person to confirm one of its calls (mcpclient.go Confirmation; ctx: the call's, with
	// the plugin's tool behind it). Decided at once (her rules: the person's own request, a locked deed): its choice,
	// true, and the call completes or is declined in itself; else Nina asks the person, and their answer goes to
	// Plugin.Answer. nil: none asked (the call fails as needing a confirmation).
	Confirm func(context.Context, Confirmation) (Choice, bool)
	// Bounds, from a plugin host's first version (s-5a657c06 step 3; cmd/nina-plugin-host). Interpret: wazero's
	// interpreter, nothing compiled (no executable memory; Cache unused). MemoryPages: its linear memory's limit in
	// 64 KiB pages (0: wazero's, 4 GiB); a grow past it fails in the module, which then faults. Deadline: each call's
	// (nina_start, Tool, UI, Tick); past it the module is closed and the call fails with a Fault (0: none).
	Interpret   bool
	MemoryPages uint32
	Deadline    time.Duration
	// Audio: the platform's audio service, for a module that plays (audio.go); nil: its audio facility refuses.
	Audio Audio
}

// Fault is a call the module did not answer: it trapped (out of memory, a panic), passed its deadline, or was
// closed. A plugin host restarts it; a Failure is an answer, and is not a Fault.
type Fault struct{ Err error }

func (f *Fault) Error() string { return f.Err.Error() }
func (f *Fault) Unwrap() error { return f.Err }

// bound is a call's context under the Deadline.
func (p *Plugin) bound(ctx context.Context) (context.Context, context.CancelFunc) {
	if p.c.Deadline <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, p.c.Deadline)
}

// fault is a call's error from the runtime, as a Fault; a deadline's in words.
func (p *Plugin) fault(ctx context.Context, err error) error {
	if ctx.Err() == context.DeadlineExceeded {
		return &Fault{fmt.Errorf("its call passed its deadline of %v, and it was closed", p.c.Deadline)}
	}
	return &Fault{err}
}

// Plugin is a loaded module.
type Plugin struct {
	c                         Config
	rt                        wazero.Runtime
	mod                       api.Module
	mem                       api.Memory
	in, start, tick, tool, ui api.Function
	keep                      func()   // its hold of the app (host "keep running"), released at its close
	stack                     []uint64 // the calls' stack, made once
	hc                        *http.Client
	mcpc                      mcpClient   // its calls to other MCP servers (mcpclient.go)
	calling                   []byte      // the tool being called now (Tool), its MCP calls' from
	mcpFile                   sync.Mutex  // its mcp-tools.json (mcpListed)
	w                         wireState   // the messaging layer's: its primitives, held keys, store (wire.go)
	s                         socketState // its sockets, codec, schemas (socket.go)
	a                         asyncState  // its requests under way (async.go)
	t                         tasteState  // its own taste, when Nina gives none (taste.go)
	mu                        sync.Mutex
	stop, done                chan struct{}
}

// failed marks an export's answer as a failure (its reason is the text it points at).
const failed = uint64(1) << 63

// Load compiles (or takes from the cache) and starts a module.
func Load(ctx context.Context, wasm []byte, c Config) (*Plugin, error) {
	if c.Log == nil {
		c.Log = io.Discard
	}
	if c.Out == nil {
		c.Out = http.DefaultTransport
	}
	rc := wazero.NewRuntimeConfig()
	if c.Interpret {
		rc = wazero.NewRuntimeConfigInterpreter()
	} else if c.Cache != nil {
		rc = rc.WithCompilationCache(c.Cache)
	}
	if c.MemoryPages > 0 {
		rc = rc.WithMemoryLimitPages(c.MemoryPages)
	}
	if c.Deadline > 0 {
		rc = rc.WithCloseOnContextDone(true)
	}
	p := &Plugin{c: c, rt: wazero.NewRuntimeWithConfig(ctx, rc), stack: make([]uint64, 8),
		hc: &http.Client{Transport: c.Out, Timeout: 30 * time.Second}}
	p.mcpc.onList, p.mcpc.onCheck = p.mcpListed, p.mcpMisfit
	p.mcpc.onConfirm = c.Confirm
	p.mcpc.logf = func(format string, args ...any) { fmt.Fprintf(p.c.Log, format+"\n", args...) } // in the plugin's log
	fail := func(err error) (*Plugin, error) {
		p.closeWire()
		p.rt.Close(ctx)
		return nil, fmt.Errorf("%s: %w", c.Name, err)
	}
	wasi_snapshot_preview1.MustInstantiate(ctx, p.rt)
	if err := p.facilities(ctx); err != nil {
		return fail(err)
	}
	mc := wazero.NewModuleConfig().WithName(c.Name).WithStartFunctions("_initialize").
		WithStdout(c.Log).WithStderr(c.Log).WithRandSource(rand.Reader).
		WithSysWalltime().WithSysNanotime().WithSysNanosleep()
	for k, v := range c.Env {
		mc = mc.WithEnv(k, v)
	}
	var err error
	if p.mod, err = p.rt.InstantiateWithConfig(ctx, wasm, mc); err != nil {
		return fail(err)
	}
	p.mem = p.mod.Memory()
	ex := p.mod.ExportedFunction
	p.in, p.start, p.tick, p.tool, p.ui = ex("nina_in"), ex("nina_start"), ex("nina_tick"), ex("nina_tool"), ex("nina_ui")
	p.s.recv, p.s.dial, p.s.tls = ex("nina_recv"), c.SockDial, c.SockTLS // nina_recv: optional (its sockets' events)
	if p.in == nil || p.start == nil || p.tick == nil || p.tool == nil || p.ui == nil || p.mem == nil {
		return fail(errors.New("not a Nina plugin module (nina_in, nina_start, nina_tick, nina_tool, nina_ui: wasmplug/ABI.md)"))
	}
	p.mu.Lock()
	sctx, cancel := p.bound(ctx)
	_, err = p.answer(sctx, p.start)
	cancel()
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
	// loading leaves its garbage (a first compile's ~170 MB) on Go's heap, given back to the system only slowly: given
	// back now, a plugin costs her what it keeps
	debug.FreeOSMemory()
	return p, nil
}

// Failure is a module's own refusal (its reason).
type Failure struct{ Reason string }

func (f *Failure) Error() string { return f.Reason }

// answer calls an export whose answer is ptr<<32 | n (failed set: n bytes of its reason): its bytes, a view of the
// module's memory valid until the next call (no copy). Its parameters are p.stack's first values.
func (p *Plugin) answer(ctx context.Context, f api.Function) ([]byte, error) {
	if err := f.CallWithStack(ctx, p.stack); err != nil {
		return nil, p.fault(ctx, err)
	}
	r := p.stack[0]
	b, ok := p.mem.Read(uint32(r>>32)&0x7fffffff, uint32(r))
	if !ok {
		return nil, errors.New("its answer is outside its memory")
	}
	if r&failed != 0 {
		return nil, &Failure{string(b)}
	}
	return b, nil
}

// put writes a request into the module's in-buffer (nina_in).
func (p *Plugin) put(ctx context.Context, parts ...[]byte) error {
	n := 0
	for _, b := range parts {
		n += len(b)
	}
	p.stack[0] = uint64(n)
	if err := p.in.CallWithStack(ctx, p.stack); err != nil {
		return p.fault(ctx, err)
	}
	at := uint32(p.stack[0])
	if at == 0 {
		return fmt.Errorf("its in-buffer is smaller than %d bytes", n)
	}
	for _, b := range parts {
		if !p.mem.Write(at, b) {
			return errors.New("its in-buffer is outside its memory")
		}
		at += uint32(len(b))
	}
	return nil
}

var (
	space, newline = []byte(" "), []byte("\n")
	errClosed      = errors.New("the plugin is not loaded")
)

// Tool calls one of its tools: its result text (a view of its memory, valid until the next call; no allocation).
func (p *Plugin) Tool(ctx context.Context, name, args []byte) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return nil, errClosed
	}
	ctx, cancel := p.bound(ctx)
	defer cancel()
	if err := p.put(ctx, name, args); err != nil {
		return nil, err
	}
	p.stack[0], p.stack[1] = uint64(len(name)), uint64(len(args))
	p.calling = name // for a confirmation its MCP calls raise (no allocation: a view while it runs, under p.mu)
	b, err := p.answer(ctx, p.tool)
	p.calling = nil
	return b, err
}

// UI is its card's call (/ui/…): its status and body (a view of its memory, valid until the next call; no
// allocation).
func (p *Plugin) UI(ctx context.Context, method, path, body []byte) (int, []byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return 0, nil, errClosed
	}
	ctx, cancel := p.bound(ctx)
	defer cancel()
	if err := p.put(ctx, method, space, path, newline, body); err != nil {
		return 0, nil, err
	}
	p.stack[0] = uint64(len(method) + len(path) + 2 + len(body))
	b, err := p.answer(ctx, p.ui)
	if err != nil {
		return 0, nil, err
	}
	status, i := 0, 0
	for ; i < len(b) && b[i] >= '0' && b[i] <= '9'; i++ {
		status = status*10 + int(b[i]-'0')
	}
	if i == 0 || i == len(b) || b[i] != '\n' {
		return 0, nil, errNotUI
	}
	return status, b[i+1:], nil
}

var errNotUI = errors.New("its card's answer is not STATUS\\n then the body")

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
				fmt.Fprintf(p.c.Log, "its tick: %v (it ticks no more)\n", err)
				return
			}
		}
	}
}

// Tick calls nina_tick with the time now (Load's ticker does, unless Config.Tick < 0).
// Pages: the module's linear memory now, in 64 KiB pages (it only grows: its high-water mark), for a host to measure
// and report what a module needs against its manifest's module.limits.memory_pages.
func (p *Plugin) Pages() uint32 {
	if p.mem == nil {
		return 0
	}
	return p.mem.Size() / 65536
}

func (p *Plugin) Tick(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return errClosed
	}
	now := time.Now()
	if p.c.Now != nil { // her clock, as its clock facility has it
		now = p.c.Now()
	}
	p.stack[0] = uint64(now.UnixMilli())
	ctx, cancel := p.bound(ctx)
	defer cancel()
	if err := p.tick.CallWithStack(ctx, p.stack); err != nil {
		return p.fault(ctx, err)
	}
	return nil
}

// Close stops its ticks and frees the module (its memory, its compiled code unless cached).
func (p *Plugin) Close(ctx context.Context) error {
	defer func() {
		p.stayOff()
		p.mu.Lock()
		if p.keep != nil {
			p.keep()
			p.keep = nil
		}
		p.mu.Unlock()
	}()
	if p.stop != nil {
		close(p.stop)
		<-p.done
		p.stop = nil
	}
	p.mu.Lock()
	if p.mod == nil {
		p.mu.Unlock()
		return nil
	}
	p.mod = nil
	socks := p.closeSockets()
	p.closeAsync()
	p.closeWire()
	err := p.rt.Close(ctx)
	p.mu.Unlock()
	for _, s := range socks { // their goroutines, once its lock is let go (an event may be waiting for it)
		s.Wait()
	}
	p.a.wg.Wait()
	return err
}
