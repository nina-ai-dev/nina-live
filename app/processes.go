package app

// A plugin's code: a WASM module in her process (modules.go), the same file on every machine. A plugin whose
// plugin.yaml has
//
//	module:
//	  wasm: nina-google.wasm   # its module: bin/<wasm> in its install (one file for every machine)
//	  mcp: true                # its tools go to her tasks (tools: their names and schemas; each call logged uncovered)
//	  channel: whatsapp        # its channel is on her channel layer (channels.go); a whatsapp one is also her settings'
//	                           # WhatsApp card (remoteWhatsApp: its /whatsapp/…)
//	  home: true               # it is her home: started before her, its map, devices, players, lists and readings
//	                           # through its nina_home_* tools and its tells (remotehome.go)
//	  media: [videos, photos]  # it brings her screen's videos, her albums' picker (procmedia.go)
//	  signin: [google]         # the sign-ins of hers it may get access tokens of (signins.go)
//
// is loaded by her from her plugin store, with its own data folder, at an address of its own (NAME.plugin.nina, no
// port), and loaded again when its load fails. She calls it over HTTP through her transport (its /mcp, its /ui/ for
// its cards); it tells her actions through its tell facility, checked with its generation's token as a post to her
// panel is. No Go code of a plugin is linked into her, so a plugin's licence is its own.
//
// Until 2026-12-09 a plugin could also be a process of its own (process: exec:, a binary per machine started beside
// her, posting to her panel's /api/do with NINA_PLUGIN_TOKEN). Android cannot run a downloaded binary, so every plugin
// became a module (plugin-unification); a process plugin is no longer run (market.ErrProcessPlugin says so).
//
// What it tells her (tell(action, {…}), its token added by her):
//
//	observe         {"key", "line"}            a line into her world
//	screen          {"key", "line"}            a line for her screens only (never her world or her voice)
//	plugin_event    {"kind", "data"}           an event on her screens' stream: as its kind, and as {"ev": "plugin",
//	                                           "plugin", "event": kind, ...data} (her panel streams that kind always)
//	plugin_changed  {}                         its state changed by itself: her settings redrawn
//	plugin_task     {"id", "goal"}             a quiet task of hers: its result is sent to its POST /nina/answer
//	                                           {"id", "text", "error"}
//
// And its cards (its web/ part, on her screens) call it through her panel: plugin_call {"plugin", "path", "body"}, the
// path under its /ui/ only, its body sent as it is; what it answers comes back on her screens' stream (its own
// plugin_event), so a card listens for its plugin's events.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/explain"
	"github.com/nina-ai-dev/nina-core/tasks"
	"github.com/nina-ai-dev/nina-core/taste"
	"github.com/nina-ai-dev/nina-core/world"
	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/market"
	"github.com/nina-ai-dev/nina-live/mcp"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// Process is a plugin's code as its plugin.yaml declares it (module:; a process: only to say it is no longer run).
type Process struct {
	Exec string `yaml:"exec"` // a process plugin's binary: no longer run (2026-12-09)
	// Wasm: its code as a WASM module in her process (plugin.yaml module: {wasm: x.wasm}, the file at its bin/):
	// modules.go
	Wasm string `yaml:"wasm"`
	// dir: where its plugin is installed (pluginProcess's root): its ontology.yaml, for a voice deed's tie
	dir string
	// Tools: a module's MCP tools (name, description, input_schema): Nina serves MCP for it (wasmplug/ABI.md)
	Tools   []wasmplug.Tool `yaml:"tools"`
	MCP     bool            `yaml:"mcp"`
	Channel string          `yaml:"channel"`
	// ChannelTitle: its channel's name as she says it ("WhatsApp"; none: the channel's, capitalised): channels.go
	ChannelTitle string `yaml:"channel_title"`
	Home         bool   `yaml:"home"`
	// Readings: a home provider of readings only (her machine's temperature): no map and no devices of its own, so it is
	// never the home's first provider while one with a map is listed (remotehome.go)
	Readings bool `yaml:"readings"`
	// Package: its own rules, brought certified and run beside hers (packages.go): package: {name, dir, image}
	Package *PackageDecl `yaml:"package"`
	// Media: what of her screens it brings ("videos": her screen tool's YouTube; "photos": her albums' picker):
	// procmedia.go
	Media []string `yaml:"media"`
	// Overlap: its new version may run beside the old one during an upgrade (a new address, swapped on ready). Not
	// built yet: every upgrade stops the old version first (supervisor.go), the safe way for a plugin holding something
	// exclusive (WhatsApp's linked session, her home's posts). Declared now so a plugin can say it.
	Overlap bool `yaml:"overlap"`
	// SignIn: the sign-ins Nina holds that a module may get access tokens of (its token facility: signins.go), e.g.
	// [google]; their files in its data folder are not its to read
	SignIn []string `yaml:"signin"`
	// Provides: what of her skills it provides (plugin.yaml's top-level provides:, skills.go)
	Provides Provides `yaml:"-"`
	// Attention: how much each of its kinds of thing deserves to be before a person, by how it was drawn
	// (plugin.yaml's top-level attention: {"timer rang": 0.95}): its weight for w_attend (core/attention.go), under
	// the person's preferences
	Attention map[string]float64 `yaml:"-"`
}

// pluginProcess reads a plugin's process: and finds its binary for this machine; ok false when it declares none.
func pluginProcess(root string) (Process, string, bool, error) {
	var m struct {
		Process   *Process           `yaml:"process"`
		Module    *Process           `yaml:"module"`
		Provides  Provides           `yaml:"provides"`
		Attention map[string]float64 `yaml:"attention"`
	}
	if err := market.Manifest(root, &m); err != nil {
		return Process{}, "", false, err
	}
	if m.Module != nil && m.Module.Wasm != "" { // a module in her process
		p := *m.Module
		p.Exec, p.Provides, p.Attention, p.dir = "", m.Provides, m.Attention, root
		p.Provides.Media = providesMedia(p)
		if strings.ContainsAny(p.Wasm, `/\`) || !strings.HasSuffix(p.Wasm, ".wasm") {
			return p, "", true, fmt.Errorf("module wasm %q: a file name in its bin/, ending .wasm", p.Wasm)
		}
		f := filepath.Join(root, "bin", p.Wasm)
		if st, err := os.Stat(f); err != nil || !st.Mode().IsRegular() {
			return p, "", true, fmt.Errorf("no %s in its bin/ (its release's module)", p.Wasm)
		}
		return p, f, true, nil
	}
	if m.Process == nil || m.Process.Exec == "" {
		return Process{}, "", false, nil
	}
	p := *m.Process // a plugin process: no longer run (plugin-unification, 2026-12-09): said, its module version to install
	p.Provides, p.Attention = m.Provides, m.Attention
	return p, "", true, market.ErrProcessPlugin
}

// panelURL is her panel's address for a plugin on this machine (the web plugin's addr, on loopback).
func panelURL(addr string) string {
	if addr == "" {
		addr = ":8770"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "8770"
	}
	return "http://127.0.0.1:" + port
}

// procs runs the plugins' processes.
type procs struct {
	calMu    sync.Mutex // her Calendar panel's calendar names, by provider (panels.go calendarName)
	calNames map[string]string
	clock    *simClock // a harness's simulated clock (simclock.go); nil: the machine's, as every deployed start
	logf     func(string, ...any)
	panel    string                      // her panel (NINA_URL)
	data     string                      // where their data folders are (plugins-data)
	tool     func(tasks.Tool) tasks.Tool // a plugin's tool as her tasks call it (her log's uncovered call); nil: as it is
	judge    Judge                       // her rules asked about a tool's deed (adapter.go); nil: not asked
	hold     Hold                        // a deed her rules doubt, asked on her card (core.HoldDoubted); nil: in words
	// agendaChanged: her calendars and lists read again, every card showing them following (Backends.AgendaChanged);
	// told by touched, after any call into the plugin that keeps her agenda. nil: none
	agendaChanged func()
	// confirm: a call a provider asks the person to confirm, to her registry (core.HoldForConfirmation; confirm.go).
	// nil: nothing held goes.
	// surprises: her workspace, for her Surprises page (panels.go surprisesAction); nil: none
	surprises func() *explain.Workspace
	confirm   func(core.Held) string
	// which: a tool's several for the person to choose among, a card on her screens and the voice's question
	// (core.OfferWhich; core/which.go); nil: the several are said in words
	which func(core.Which) bool
	// it: what a task's "it" is, what a touch put before them (core.ItFor; gesture.go fillIt); nil: never filled
	it func(deed string) (core.Entry, string)
	// confirmFrom: a message's words to her open questions (core.ConfirmFrom), where they came from
	confirmFrom func(via, words string) bool
	cards       *cardsHooks                                         // her open cards, for a direct chat's answer (chatchoose.go); nil: none
	here        atomic.Pointer[func() (string, []string, []string)] // who is here, for her chats (setHere)
	turnOf      func(task string) (chat.Turn, bool)                 // the turn of a known person's direct message behind a task (pluginHooks.turnOf)
	ready       func(plugin string)                                 // each generation of a plugin ready (her start, turned on, started again); nil: nobody
	// observe: a line into her world (the core's Observe)
	observe func(key, line string)
	// screen: the same line onto her screens' view (toScreens; nil: none yet, the lines kept for it in shown)
	screen func(key, line string)
	shown  map[string]string
	// her side of the plugins' calls (the app's plugin hooks): a quiet task, an event on her screens, her settings redrawn
	task     func(ctx context.Context, goal string) (string, error)
	event    func(kind string, data map[string]any)
	changed  func()
	whatsapp func(w *remoteWhatsApp) // a channel: whatsapp plugin, once it answers
	strain   func(err error)         // a channel's answer failed (her models busy…): her strain
	// health: a plugin's state into her world (core.PluginHealth): its module, from its supervisor; its link, from
	// its own self-check (plugin_health). nil: not told (her home's plugin before she runs)
	health   func(plugin, variable, value, ref string)
	chatPath string // her channels' store ("": chat.db beside plugins-data)

	mu      sync.Mutex
	running map[string]string // name → its address
	tokens  map[string]string // token → its plugin's name
	home    *remoteHome       // her home's process (remotehome.go), started before her
	homes   []*remoteHome     // the further providers of her home (homes.go)
	world   *world.World      // her world, for the plugins' questions about her home (askHome); nil before it opens
	taste   *taste.World      // her taste, for a module's taste facility (its world filled in once her world opens)
	sups    map[string]*plugSup
	root    context.Context // the processes' (her run's)
	// her channel layer (channels.go): its hub, opened at the first channel plugin, and each plugin's channel
	chat     *chat.Hub
	channels map[string]string
}

// errNotYet: a plugin's call to her before she runs (her home's plugin is started before her): it may tell again.
var errNotYet = errors.New("she is not taking it yet (she is starting): tell again")

// who is the plugin a token is of ("" none).
// setHere: who is here, for her chats (chat.Hooks.Here), once her personas run.
func (p *procs) setHere(f func() (string, []string, []string)) { p.here.Store(&f) }

// hereNow: who is here (chat.Hooks.Here): "" and none before her personas run.
func (p *procs) hereNow() (string, []string, []string) {
	if f := p.here.Load(); f != nil {
		return (*f)()
	}
	return "", nil, nil
}

// turnOfTask: the turn of a known person's direct message behind the task a call belongs to (false: none, or no task).
func (p *procs) turnOfTask(ctx context.Context) (chat.Turn, bool) {
	if p.turnOf == nil {
		return chat.Turn{}, false
	}
	return p.turnOf(tasks.TaskOf(ctx))
}

func (p *procs) who(token string) string {
	if p == nil || token == "" {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tokens[token]
}

// homeWired: the plugin named is one of her home's providers as she started (its first, or one joined to it): its
// readings and devices are hers. A nil procs: no home.
func (p *procs) homeWired(name string) bool {
	if p == nil {
		return false
	}
	for _, h := range append([]*remoteHome{p.home}, p.homes...) {
		if h != nil && h.name == name {
			return true
		}
	}
	return false
}

// Action is a plugin process's call to her (her panel's actions; false: not one of these). Its token says which.
func (p *procs) Action(action, arg string) (bool, error) {
	if action == "plugin_call" {
		return true, p.call(arg)
	}
	if action == "sim_clock" { // the invented desk's: her clock at its world's (refused but in a harness's start)
		return true, p.clock.act(arg)
	}
	if ok, err := p.chatAction(action, arg); ok { // her channels (channels.go): chat_in, chat_state, chat_set
		return true, err
	}
	if ok, err := p.contactsAction(action, arg); ok { // her People card (contacts.go): contacts_find, contacts_read
		return true, err
	}
	if ok, err := p.surprisesAction(action, arg); ok { // her Surprises page (panels.go): surprises_read, surprises_seen
		return true, err
	}
	if ok, err := p.calendarAction(action, arg); ok { // her own Calendar panel (panels.go): calendar_read
		return ok, err
	}
	if ok, err := p.tasksAction(action, arg); ok { // her Tasks panel (panels.go): tasks_read, task_add, task_done
		return true, err
	}
	if strings.HasPrefix(action, "home_") && p.home != nil { // her home's providers: their readings, lines, presence
		var a struct {
			Token string `json:"token"`
		}
		json.Unmarshal([]byte(arg), &a)
		who := p.who(a.Token)
		for _, h := range append([]*remoteHome{p.home}, p.homes...) {
			if who != "" && who == h.name {
				return true, h.post(action, []byte(arg))
			}
		}
		return true, fmt.Errorf("%s: not her home's process (its token)", action)
	}
	switch action {
	case "observe", "screen", "plugin_event", "plugin_changed", "plugin_task", "plugin_health":
	default:
		return false, nil
	}
	var a struct {
		Token string         `json:"token"`
		Key   string         `json:"key"`
		Line  string         `json:"line"`
		Kind  string         `json:"kind"`
		Data  map[string]any `json:"data"`
		ID    string         `json:"id"`
		Goal  string         `json:"goal"`
		// plugin_health: its own self-check (docs/design/plugin-health.md): link well | unset | unsigned |
		// unreachable | refused, why (what failed, in the person's words), fix (what they can do)
		Link string `json:"link"`
		Why  string `json:"why"`
		Fix  string `json:"fix"`
	}
	if err := json.Unmarshal([]byte(arg), &a); err != nil {
		return true, fmt.Errorf("%s: JSON (%v)", action, err)
	}
	name := p.who(a.Token)
	if name == "" {
		return true, fmt.Errorf("%s: not a plugin of hers (its token)", action)
	}
	switch action {
	case "observe":
		if strings.TrimSpace(a.Key) == "" {
			return true, fmt.Errorf("observe: a key")
		}
		if p.observe == nil { // her home's plugin, started before her (remotehome.go), tells before she runs: said so,
			// not a nil call (pero, 2026-12-10: tuya's first tick panicked in her process, its readings lost)
			return true, errNotYet
		}
		key, line := "plugin:"+strings.TrimSpace(a.Key), strings.TrimSpace(a.Line)
		p.observe(key, line)
		p.onScreens(key, line)
	case "screen": // a line for her screens only, never her world or her voice: what is not to be said (an address in a
		// calendar's embed: docs/design/google-panels.md)
		if strings.TrimSpace(a.Key) == "" {
			return true, fmt.Errorf("screen: a key")
		}
		p.onScreens("plugin:"+strings.TrimSpace(a.Key), strings.TrimSpace(a.Line))
	case "plugin_event":
		if a.Kind == "" {
			return true, fmt.Errorf("plugin_event: a kind")
		}
		if p.event != nil {
			p.event(a.Kind, a.Data) // its own kind: what her panel already draws (the WhatsApp card's wa_status, wa_message)
			// and as a plugin event, which her panel always streams (its list of kinds is fsttm-live's): a plugin's card
			// listens for {"ev": "plugin", "plugin": its name, "event": its kind, ...its data}
			w := map[string]any{}
			for k, v := range a.Data {
				w[k] = v
			}
			w["plugin"], w["event"] = name, a.Kind
			p.event("plugin", w)
		}
		// a channel's own state (whatsapp_state: linked, connected, logged out): her settings redrawn, which carry the
		// channel's state as they read it (the maintainer's Pixel, 2026-12-09: her settings said connected false, read
		// 3 s before the plugin connected and never again, while the plugin stayed connected)
		p.mu.Lock()
		ch := p.channels[name]
		p.mu.Unlock()
		if ch != "" && a.Kind == ch+"_state" && p.changed != nil {
			// after this call, never in it: her settings ask the channel its state (remoteWhatsApp's /whatsapp/info),
			// and a module answers one call at a time; the event is its call (the maintainer's Pixel, 2026-12-09:
			// redrawn in the call, the WhatsApp module waited on itself at its first state, and never connected)
			go p.changed()
		}
	case "plugin_changed":
		if p.changed != nil {
			p.changed()
		}
	case "plugin_health":
		switch a.Link {
		case "well", "unset", "unsigned", "unreachable", "refused":
		default:
			return true, fmt.Errorf("plugin_health: link %q: well, unset, unsigned, unreachable or refused", a.Link)
		}
		if p.health == nil {
			return true, errNotYet
		}
		ref := strings.TrimSpace(a.Why)
		if f := strings.TrimSpace(a.Fix); f != "" && a.Link != "well" {
			ref = strings.TrimSuffix(firstOf(ref, "it says so"), ".") + "; " + f
		}
		p.health(name, "link", a.Link, ref)
	case "plugin_task":
		if a.ID == "" || strings.TrimSpace(a.Goal) == "" {
			return true, fmt.Errorf("plugin_task: an id and a goal")
		}
		go p.answer(name, a.ID, a.Goal)
	}
	return true, nil
}

// call is a plugin card's call to its plugin (plugin_call): its path under /ui/, its body as it is.
func (p *procs) call(arg string) error {
	var a struct {
		Plugin string          `json:"plugin"`
		Path   string          `json:"path"`
		Body   json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal([]byte(arg), &a); err != nil {
		return fmt.Errorf("plugin_call: JSON {plugin, path, body} (%v)", err)
	}
	clean := "/" + strings.TrimLeft(a.Path, "/")
	if !strings.HasPrefix(clean, "/ui/") || strings.Contains(clean, "..") || strings.ContainsAny(clean, "?#") {
		return fmt.Errorf("plugin_call: %q is not under a plugin's /ui/", a.Path)
	}
	body := a.Body
	if len(body) == 0 {
		body = json.RawMessage("{}")
	}
	return p.post(a.Plugin, clean, body, nil)
}

// answer runs a plugin's goal as her quiet task and posts the result to the plugin (five minutes at most).
func (p *procs) answer(name, id, goal string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	text, err := "", fmt.Errorf("no task runner (her config's tasks:)")
	if p.task != nil {
		text, err = p.task(ctx, goal)
	}
	out := map[string]string{"id": id, "text": text}
	if err != nil {
		out["error"] = err.Error()
	}
	if err := p.post(name, "/nina/answer", out, nil); err != nil {
		p.logf("plugin %s: its answer %s: %v", name, id, err)
	}
}

// post sends JSON to a running plugin (and reads its JSON answer into out, when out is not nil).
func (p *procs) post(name, path string, in, out any) error {
	p.mu.Lock()
	addr := p.running[name]
	p.mu.Unlock()
	if addr == "" {
		return fmt.Errorf("plugin %s is not running", name)
	}
	b, _ := json.Marshal(in)
	resp, err := pluginHTTP.Post("http://"+addr+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s: %s %s", path, resp.Status, strings.TrimSpace(string(msg)))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

var pluginHTTP = &http.Client{Timeout: 30 * time.Second}

// start starts every listed plugin that declares a process, each under its own supervisor, until ctx ends.
func (p *procs) start(ctx context.Context, listed []Plugin) {
	for _, pl := range listed {
		if pl.Path == "" {
			continue
		}
		proc, bin, ok, err := pluginProcess(expand(pl.Path))
		if !ok {
			continue
		}
		if err != nil {
			p.logf("plugin %s: %v (not started)", pl.Name, err)
			continue
		}
		p.mu.Lock()
		_, up := p.running[pl.Name] // started before her (her home: remotehome.go)
		p.mu.Unlock()
		if up {
			if sp := p.sup(pl.Name); sp != nil && proc.MCP {
				sp.mu.Lock()
				gen := sp.gen
				sp.mu.Unlock()
				go sp.listTools(ctx, gen)
			}
			continue
		}
		if _, err := p.launch(ctx, pl, proc, bin); err != nil {
			p.logf("plugin %s: %v (not started)", pl.Name, err)
		}
	}
}

// addr is a running plugin's address ("" none).
func (p *procs) addr(name string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running[name]
}

// adopt takes the processes another procs started (her home's, before her) as this one's.
func (p *procs) adopt(o *procs) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running == nil {
		p.running, p.tokens = map[string]string{}, map[string]string{}
	}
	for k, v := range o.running {
		p.running[k] = v
	}
	for k, v := range o.tokens {
		p.tokens[k] = v
	}
	if o.home != nil {
		p.home, p.homes = o.home, o.homes
	}
	if p.sups == nil {
		p.sups = map[string]*plugSup{}
	}
	if p.root == nil {
		p.root = o.root
	}
	if p.taste == nil {
		p.taste = o.taste
	}
	for k, s := range o.sups { // their supervisors hers now: their tokens and changes in her procs
		p.sups[k] = s
		s.pp.Store(p)
		// its first ready was before her: nobody heard it (procs.ready was the early procs', nil). Hers now.
		s.mu.Lock()
		isReady := s.state == "ready"
		state, lastErr := s.state, s.lastErr
		s.mu.Unlock()
		if isReady && p.ready != nil {
			go p.ready(k)
		}
		if m := moduleOf[state]; m != "" && p.health != nil { // its module's state, said before her: hers now
			ref := ""
			if m == "failed" {
				ref = lastErr
			}
			go p.health(k, "module", m, ref)
		}
	}
}

// dial gives her tasks the plugin's tools once its MCP server answers (tried for two minutes).
func (p *procs) dial(ctx context.Context, name, url string) []tasks.Tool {
	s := mcp.Server{Name: name, URL: url, Bare: true}
	var err error
	for i := 0; i < 60 && ctx.Err() == nil; i++ {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		var c *mcp.Client
		c, err = mcp.Dial(cctx, s)
		if err == nil {
			ts, terr := c.Tools(cctx)
			cancel()
			if terr == nil {
				var out []tasks.Tool
				for _, t := range ts {
					if strings.HasPrefix(t.Name, ownToolPrefix) { // hers (nina_home_*, nina_plugin_test): not her tasks'
						continue
					}
					out = append(out, t)
				}
				return out
			}
			err = terr
		} else {
			cancel()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
	p.logf("plugin %s: its MCP server did not answer (%v): no tools", name, err)
	return nil
}

// lineLog writes a process's output to her log, line by line, with its name.
type lineLog struct {
	prefix string
	logf   func(string, ...any)
	mu     sync.Mutex
	buf    []byte
}

func (l *lineLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, b...)
	for {
		i := strings.IndexByte(string(l.buf), '\n')
		if i < 0 {
			break
		}
		l.logf("%s%s", l.prefix, l.buf[:i])
		l.buf = l.buf[i+1:]
	}
	if len(l.buf) > 4096 {
		l.logf("%s%s", l.prefix, l.buf)
		l.buf = nil
	}
	return len(b), nil
}

// remoteWhatsApp is a channel: whatsapp plugin's WhatsApp as her settings see it (core.WhatsAppShows): each call to
// the plugin's /whatsapp/... (its state, linking, its groups).
type remoteWhatsApp struct {
	p    *procs
	name string
	mu   sync.Mutex
	show []string // what she asked shown
	sent bool     // and the plugin has it (sent again at its next answer: it starts after her settings are read)
}

func (w *remoteWhatsApp) SetShow(names []string) {
	w.mu.Lock()
	w.show, w.sent = names, false
	w.mu.Unlock()
	w.resend()
}

// again: its process started anew (a new generation): the groups she shows given again.
func (w *remoteWhatsApp) again() {
	w.mu.Lock()
	w.sent = false
	w.mu.Unlock()
	w.resend()
}

// resend gives the plugin the groups she shows, if it has not got them yet.
func (w *remoteWhatsApp) resend() {
	w.mu.Lock()
	names, sent := w.show, w.sent
	w.mu.Unlock()
	if sent || names == nil {
		return
	}
	if err := w.p.post(w.name, "/whatsapp/show", map[string]any{"show": names}, nil); err == nil {
		w.mu.Lock()
		w.sent = true
		w.mu.Unlock()
	}
}

func (w *remoteWhatsApp) Shown() []string {
	var out struct {
		Show []string `json:"show"`
	}
	if err := w.p.post(w.name, "/whatsapp/shown", map[string]any{}, &out); err != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.show
	}
	return out.Show
}

func (w *remoteWhatsApp) Info() map[string]any {
	out := map[string]any{}
	if err := w.p.post(w.name, "/whatsapp/info", map[string]any{}, &out); err != nil {
		return map[string]any{"linked": false, "error": err.Error()}
	}
	w.resend()
	return out
}

func (w *remoteWhatsApp) StartLink(ctx context.Context) error {
	return w.p.post(w.name, "/whatsapp/link", map[string]any{}, nil)
}

func (w *remoteWhatsApp) Unlink(ctx context.Context) error {
	return w.p.post(w.name, "/whatsapp/unlink", map[string]any{}, nil)
}

func (w *remoteWhatsApp) RefreshGroups(ctx context.Context) {
	if err := w.p.post(w.name, "/whatsapp/refresh", map[string]any{}, nil); err != nil {
		w.p.logf("plugin %s: its groups: %v", w.name, err)
	}
}

// toScreens: her plugins' lines go onto her screens' view too, the ones told before it first (Pascal, 2026-12-13: the
// Agenda card was always empty: her calendar's line, "plugin:google_calendar", reached her voice and never her screens,
// whose view had only the house's lines).
func (p *procs) toScreens(set func(key, line string)) {
	p.mu.Lock()
	p.screen = set
	kept := p.shown
	p.mu.Unlock()
	for k, l := range kept {
		set(k, l)
	}
}

// onScreens: a plugin's line to her screens' view, or kept for it.
func (p *procs) onScreens(key, line string) {
	p.mu.Lock()
	set := p.screen
	if set == nil {
		if p.shown == nil {
			p.shown = map[string]string{}
		}
		p.shown[key] = line
	}
	p.mu.Unlock()
	if set != nil {
		set(key, line)
	}
}

// AttendWeights: the attention weights of her running plugins (plugin.yaml's attention), for w_attend. Two plugins
// weighing one kind: the higher stands.
func (p *procs) AttendWeights() map[string]float64 {
	out := map[string]float64{}
	if p == nil {
		return out
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.sups {
		for k, w := range s.proc.Attention {
			if f := strings.Fields(k); len(f) == 2 && w >= 0 && w <= 1 && w > out[f[0]+" "+f[1]] {
				out[f[0]+" "+f[1]] = w
			}
		}
	}
	return out
}
