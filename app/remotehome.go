package app

// Her home through a plugin (the user, 2026-12-04: "Home Assistant, its plugin and Nina are three separate parts of
// software; only the integration brings them together"). A plugin whose plugin.yaml declares
//
//	module:
//	  wasm: nina-ha.wasm
//	  mcp: true
//	  home: true
//
// is started before her (her home's map comes first), and everything her home was in her own code (plugin.Home's
// discovery and HomeWiring) crosses the plugin's boundary: she calls its MCP tools named nina_home_… (never shown to
// her tasks: its other tools are theirs), and it posts to her panel what happens at home. Nothing here knows which
// home it is: Home Assistant is the plugin's.
//
// Her calls (MCP tools/call; each answers one JSON text):
//
//	nina_home_discover {prev, overrides}            → {map, report, summary, notes}   the home's map (JSON strings;
//	                                                   overrides: home.overrides as JSON, discover.go)
//	nina_home_wire     {map, map_path}              → what it brings: {has, device, music, agenda, handles, reader,
//	                                                   hosts: [{package, outcomes, mood_kind}], publish, presence,
//	                                                   albums, watch, observed}
//	nina_home_do       {kind, role, op, value}      → {ok}             a rule's command to a device
//	nina_home_music    {op: play|stop|volume, url, volume}
//	nina_home_agenda   {op: create_event|add_item|remove_item|items, id, summary, start, end, note, due, item} → {items}
//	nina_home_read     {op: named|items|events|forecast, id, status, window_s, n, kind}
//	                                                → {lists, calendars, weathers} | {items} | {text}
//	nina_home_host     {package, op: tick|event|name|her_mood|set_moods, counts, name, args, payload, handle, mood, tags}
//	                                                → {lines, mood_now} | {name, ok}
//	nina_home_publish  {state, attrs}
//	nina_home_albums   {}                           → {albums}
//
// Its posts (her panel's POST /api/do, arg JSON with its token, as every plugin process's):
//
//	home_event    {event}       a reading into her world (a semantic-world home event) → its out
//	home_line     {key, text}   a line of the home's for her context and her screens
//	home_observed {lines}       the home's lines for her silent context, all of them, when they change
//	home_presence {presence}    someone in front of the screen (core.Presence)

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-core/agenda"
	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-live/mcp"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

const homeToolPrefix = "nina_home_"

// ownToolPrefix: a plugin process's tools for Nina herself (her home's, her Settings' Test), never her tasks'.
const ownToolPrefix = "nina_"

// homeCaps is what the home's process says it brings (nina_home_wire).
type homeCaps struct {
	Has      []string          `json:"has"`
	Device   bool              `json:"device"`
	Music    bool              `json:"music"`
	Agenda   bool              `json:"agenda"`
	Handles  map[string]string `json:"handles"`
	Reader   bool              `json:"reader"`
	Hosts    []homeHostCaps    `json:"hosts"`
	Publish  bool              `json:"publish"`
	Presence bool              `json:"presence"`
	Albums   bool              `json:"albums"`
	Watch    bool              `json:"watch"`
	Observed bool              `json:"observed"`
	// MusicPause: its music tool pauses, resumes and reads its player (ops pause, resume, state): her hush pauses
	// her radio there instead of stopping it. Hush: its other players are hushed too (nina_home_hush).
	MusicPause bool `json:"music_pause"`
	Hush       bool `json:"hush"`
}

type homeHostCaps struct {
	Package  string   `json:"package"`
	Outcomes []string `json:"outcomes"`
	MoodKind string   `json:"mood_kind"`
}

// remoteHome is one home process: its MCP session, and where its posts go.
type remoteHome struct {
	name, url string
	key       string // its listing as a discovery depends on it (homelast.go)

	mu       sync.Mutex
	c        *mcp.Client
	apply    func(semhome.Event) (semhome.Out, error)
	line     func(key, text string)
	presence func(core.Presence)
	observed []string
	mapPath  string                         // the map it was wired with (its process started anew: wired again)
	moods    map[string]map[string][]string // a host's mood tags as she set them (package → tags): given again

	// more: the further providers of her home (homes.go), their devices joined to this one's map; first: for one of
	// them, the first (its posts go where the first's do)
	more  []*remoteHome
	first *remoteHome

	// found: its devices at its last discovery (foundOK: it was reached), and its home as the semantic world takes it
	// when it tells that itself (HOME-MODEL.md step 6), for a subject package (subject.go)
	found      []homeDevice
	foundKinds []foundKind // its devices by their labels, as its discovery gave them (declareFound)
	foundHome  json.RawMessage
	foundOK    bool
	justFound  bool // found behind her start, not yet told her world (homelast.go)
	// rediscover: a provider asks her to discover its home again (home_rediscover: Home Assistant back after a loss),
	// or its process started anew; the first's, shared by the others (subject.go)
	rediscover chan string
	// clock: her clock, a harness's simulated one (simclock.go) or nil (the machine's): her world's settles and the
	// readings a module posts without a time are stamped by it, so her world and what she sets on her clock (a timer's
	// deadline) read one time (R1, 2026-12-18: under DESK=fake a timer set on the world's day never rang)
	clock *simClock
}

// rewire: its process started anew (a new generation, plugin-lifecycle): the map and the hosts' moods it had from her
// given again. Nothing before her first wiring (wireUp does that).
func (h *remoteHome) rewire(ctx context.Context) {
	h.mu.Lock()
	path := h.mapPath
	moods := map[string]map[string][]string{}
	for k, v := range h.moods {
		moods[k] = v
	}
	h.mu.Unlock()
	if path == "" {
		return
	}
	m, err := os.ReadFile(path)
	if err == nil {
		err = h.call(ctx, homeToolPrefix+"wire", map[string]any{"map": string(m), "map_path": path}, nil)
	}
	if err != nil {
		stdlog.Printf("home: %s wired again: %v", h.name, err)
		return
	}
	for pkg, tags := range moods {
		h.call(ctx, homeToolPrefix+"host", map[string]any{"package": pkg, "op": "set_moods", "tags": tags}, nil)
	}
	stdlog.Printf("home: %s wired again (its process started anew)", h.name)
	h.asked(h.name) // its home as it finds it now (subject.go)
}

// toolSaid: a tool's own answer that it did not do it (MCP isError): its provider was asked, and answered. Any other
// error of a call is one it could not be asked (not running, the session lost twice, a timeout).
type toolSaid struct{ text string }

func (e *toolSaid) Error() string { return e.text }

// call: one of its nina_home_ tools, its JSON answer into out (nil: none wanted). A session lost (the process started
// again) is opened again once.
func (h *remoteHome) call(ctx context.Context, tool string, args map[string]any, out any) error {
	for try := 0; ; try++ {
		h.mu.Lock()
		c := h.c
		h.mu.Unlock()
		var err error
		if c == nil {
			if c, err = mcp.Dial(ctx, mcp.Server{Name: h.name, URL: h.url, Bare: true}); err == nil {
				h.mu.Lock()
				h.c = c
				h.mu.Unlock()
			}
		}
		var text string
		var isErr bool
		if err == nil {
			text, isErr, err = c.Call(ctx, tool, args)
			if err == nil && isErr {
				return &toolSaid{fmt.Sprintf("%s %s: %s", h.name, tool, text)}
			}
		}
		if err != nil {
			h.mu.Lock()
			h.c = nil
			h.mu.Unlock()
			if try == 0 && ctx.Err() == nil {
				continue
			}
			return fmt.Errorf("%s %s: %w", h.name, tool, err)
		}
		if s, ok := out.(*string); ok { // an answer in words (a skill's provider formats it: skills.go)
			*s = text
			return nil
		}
		if out == nil || text == "" {
			return nil
		}
		if err := json.Unmarshal([]byte(text), out); err != nil {
			return fmt.Errorf("%s %s: its answer: %v", h.name, tool, err)
		}
		return nil
	}
}

// homeTries: how many times a home just started is dialled, a second apart (a test's fewer).
var homeTries = 60

// ready: its MCP server answers (it was just started: tried for a minute). Her start stopped meanwhile (a signal: the
// service restarted): said as a stop, ctx's error wrapped (Stopped), not as a home that did not answer.
func (h *remoteHome) ready(ctx context.Context) error {
	var err error
	for i := 0; i < homeTries && ctx.Err() == nil; i++ {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var c *mcp.Client
		c, err = mcp.Dial(cctx, mcp.Server{Name: h.name, URL: h.url, Bare: true})
		cancel()
		if err == nil {
			h.mu.Lock()
			h.c = c
			h.mu.Unlock()
			return nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	if ctx.Err() != nil {
		return fmt.Errorf("%s: her start stopped before its MCP server answered: %w", h.name, ctx.Err())
	}
	return fmt.Errorf("%s: its MCP server did not answer: %v", h.name, err)
}

// Stopped: err is her start's or her run's own stop (ctx done: a signal, the service stopped or restarted), not a
// failure: said as a stop, and her process exits 0.
func Stopped(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err())
}

func callCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}

// startRemoteHome: every listed plugin that is a home (a process or a module), started (supervised) before her: the
// first's map discovered with the others' devices joined (homes.go), and its parts wired. ok false: none listed.
func startRemoteHome(ctx context.Context, c Config, listed []Plugin) (*procs, registry.HomeWiring, bool, error) {
	off := disabledAtStart(c) // turned off by the person: not started, like any plugin (livereg.go)
	var p *procs
	var first *remoteHome
	// a provider of readings only comes after those with a map, whatever the order they are listed in: the first
	// provider owns the home's map
	readings := func(pl Plugin) bool {
		proc, _, ok, _ := pluginProcess(expand(pl.Path))
		return pl.Path != "" && ok && proc.Readings
	}
	ordered := make([]Plugin, 0, len(listed))
	for _, pl := range listed {
		if !readings(pl) {
			ordered = append(ordered, pl)
		}
	}
	for _, pl := range listed {
		if readings(pl) {
			ordered = append(ordered, pl)
		}
	}
	for _, pl := range ordered {
		if pl.Path == "" {
			continue
		}
		if off[pl.Name] {
			if proc, _, ok, _ := pluginProcess(expand(pl.Path)); ok && proc.Home {
				stdlog.Printf("home: %s is off (her Settings): no home until it is on", pl.Name)
			}
			continue
		}
		proc, bin, ok, err := pluginProcess(expand(pl.Path))
		if !ok || !proc.Home {
			continue
		}
		if err != nil {
			if first == nil {
				return nil, registry.HomeWiring{}, true, fmt.Errorf("plugin %s: %v", pl.Name, err)
			}
			stdlog.Printf("home: plugin %s: %v", pl.Name, err)
			continue
		}
		if p == nil {
			p = &procs{logf: stdlog.Printf, panel: panelURL(webAddr(c)), data: filepath.Join(filepath.Dir(expand(c.Log)), "plugins-data"), clock: clockOf(c)}
		}
		addr, err := p.launch(ctx, pl, proc, bin)
		if err != nil {
			if first == nil {
				return nil, registry.HomeWiring{}, true, fmt.Errorf("plugin %s: %v", pl.Name, err)
			}
			stdlog.Printf("home: plugin %s: %v", pl.Name, err)
			continue
		}
		h := &remoteHome{name: pl.Name, url: "http://" + addr + "/mcp", key: providerKey(pl), clock: p.clock}
		if first != nil { // a further provider: its devices join the first's map
			h.first = first
			first.more = append(first.more, h)
			p.homes = append(p.homes, h)
			continue
		}
		first, p.home = h, h
		if s := p.sup(pl.Name); s != nil {
			s.mu.Lock()
			s.onReady = append(s.onReady, h.rewire)
			s.mu.Unlock()
		}
	}
	if first == nil {
		return nil, registry.HomeWiring{}, false, nil
	}
	hw, err := first.wireUp(ctx, c)
	return p, hw, true, err
}

// wireUp: its map discovered (HomeMap: kept as the last discovery's when it fails), then its parts.
func (h *remoteHome) wireUp(ctx context.Context, c Config) (registry.HomeWiring, error) {
	var hw registry.HomeWiring
	if err := h.ready(ctx); err != nil {
		return hw, err
	}
	fetch := func(ctx context.Context, prev, ov []byte) (*registry.Discovery, error) {
		var d struct {
			Map     json.RawMessage `json:"map"`
			Devices []homeDevice    `json:"devices"`
			Home    json.RawMessage `json:"home"`
			Report  json.RawMessage `json:"report"`
			Summary string          `json:"summary"`
			Notes   []string        `json:"notes"`
			Kinds   []foundKind     `json:"kinds"`
		}
		if err := h.call(ctx, homeToolPrefix+"discover", map[string]any{"prev": string(prev), "overrides": string(ov)}, &d); err != nil {
			return nil, err
		}
		h.setFound(d.Devices, d.Home, d.Kinds)
		if len(d.Map) == 0 || string(d.Map) == "null" {
			if d.Devices == nil {
				return nil, fmt.Errorf("%s discovers no home", h.name)
			}
			var notes []string
			d.Map, notes = devicesOnlyMap(prev, h.name, d.Devices, catalogUnnamed(c))
			d.Notes = append(d.Notes, notes...)
			// its own devices name it as their source; the rest of the map is not its
		}
		if len(h.more) > 0 {
			merged, notes, err := withProviders(ctx, d.Map, prev, ov, h.more)
			if err != nil {
				return nil, err
			}
			d.Map, d.Notes = merged, append(d.Notes, notes...)
		}
		return &registry.Discovery{Map: d.Map, Report: d.Report, Summary: d.Summary, Notes: d.Notes}, nil
	}
	var path, key string
	var last bool
	if c.Home.Discover { // her home as it was last found, when it was found with these settings (homelast.go)
		path, key = mapTarget(c), h.homeKey(c)
		if err := os.Rename(nextMap(path), path); err == nil {
			stdlog.Printf("home: the map found while she last ran is hers now (%s)", path)
		}
		last = h.lastHome(c, path, key)
	}
	if last {
		os.Setenv("METIS_HOME_MAP", path)
		stdlog.Printf("home: as last found (%s); discovered again once she runs", path)
	} else {
		var err error
		if path, err = HomeMap(ctx, c, fetch); err != nil {
			return hw, err
		}
		if c.Home.Discover {
			h.keepHome(path, key)
		}
	}
	m, err := os.ReadFile(path)
	if err != nil {
		return hw, err
	}
	var caps homeCaps
	if err := h.call(ctx, homeToolPrefix+"wire", map[string]any{"map": string(m), "map_path": path}, &caps); err != nil {
		return hw, err
	}
	h.wire(caps, &hw)
	if last {
		h.behind(&hw, func(ctx context.Context) error {
			if err := discoverInto(ctx, c, path, nextMap(path), fetch); err != nil {
				return err
			}
			h.keepHome(path, key)
			return nil
		})
	}
	if o := owners(m); len(h.more) > 0 || len(o) > 0 { // her rules' commands, each to its device's provider with its
		// entity: the first's own devices too, when they carry its source (a devices-only provider first: the user,
		// 2026-12-06, the Prana plugin first with Home Assistant's off, its units' commands came with no prefix)
		r := homeRouter{first: hw.Device, by: map[string]*remoteHome{h.name: h}, owner: o}
		for _, o := range h.more {
			r.by[o.name] = o
		}
		hw.Device = r
	}
	by := map[string]*remoteHome{h.name: h} // a subject package's orders, each to its device's provider (subject.go)
	for _, o := range h.more {
		by[o.name] = o
	}
	hw.Carrier = providerCarrier{by}
	hw.Discovered = providersDiscovered(append([]*remoteHome{h}, h.more...))
	hw.Rediscover = h.rediscoveries()
	h.mu.Lock()
	h.mapPath = path
	h.mu.Unlock()
	stdlog.Printf("home: %s, its own process (%s)", h.name, path)
	return hw, nil
}

// wire: her parts over what it brings.
func (h *remoteHome) wire(caps homeCaps, hw *registry.HomeWiring) {
	hw.Has = caps.Has
	if caps.Device {
		hw.Device = remoteDevice{h}
	}
	if caps.Music {
		hw.Music = remoteMusic{h}
		if caps.MusicPause {
			hw.Music = remotePausingMusic{remoteMusic{h}}
		}
	}
	if caps.Hush {
		hw.Hush = append(hw.Hush, remoteHush{h})
	}
	if caps.Agenda {
		hw.Agenda, hw.AgendaHandles = remoteAgenda{h}, caps.Handles
	}
	if caps.Reader {
		hw.Reader = &remoteReader{h: h}
	}
	for _, hc := range caps.Hosts {
		var host metishome.Host = &remoteHost{h: h, pkg: hc.Package}
		if hc.MoodKind != "" {
			host = &remoteMoodyHost{remoteHost{h: h, pkg: hc.Package}, hc.MoodKind}
		}
		hw.Hosts = append(hw.Hosts, core.PluginHost{Package: hc.Package, Host: host, Outcomes: hc.Outcomes})
	}
	if caps.Publish {
		hw.Publish = func(state string, attrs map[string]any) {
			go func() {
				ctx, cancel := callCtx()
				defer cancel()
				if err := h.call(ctx, homeToolPrefix+"publish", map[string]any{"state": state, "attrs": attrs}, nil); err != nil {
					stdlog.Printf("home: %v", err)
				}
			}()
		}
	}
	if caps.Presence {
		hw.Presence = func(ctx context.Context, set func(core.Presence)) {
			h.mu.Lock()
			h.presence = set
			h.mu.Unlock()
			<-ctx.Done()
		}
	}
	if caps.Albums {
		hw.Albums = func(ctx context.Context) ([]string, error) {
			var r struct {
				Albums []string `json:"albums"`
			}
			err := h.call(ctx, homeToolPrefix+"albums", nil, &r)
			return r.Albums, err
		}
	}
	// Watch gives the process her world's apply, also when it watches nothing itself (the host plugin as an office's
	// only home provider, 2026-12-07): without it its posted readings (home_event: the owner's phone near) were
	// refused for ever as "she is starting". And a process that watches nothing sends no settle: her world's clock
	// stood still, so what fades with time (the phone no longer heard) never faded; her own second, then.
	watches := caps.Watch
	hw.Watch = func(ctx context.Context, apply func(semhome.Event) (semhome.Out, error), line func(key, text string)) {
		h.mu.Lock()
		h.apply, h.line = apply, line
		h.mu.Unlock()
		if watches || h.first != nil { // it sends settle itself, or the first provider's clock is her world's
			<-ctx.Done()
			return
		}
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_, _ = apply(semhome.Event{At: h.clock.unix(), Kind: "settle"})
			}
		}
	}
	if caps.Observed {
		hw.Observed = func() []string {
			h.mu.Lock()
			defer h.mu.Unlock()
			return append([]string(nil), h.observed...)
		}
	}
}

var errHomeNotReady = errors.New("her home is not taking it yet (she is starting)")

// post: what the home's process posts to her panel (procs.Action, its token checked there).
func (h *remoteHome) post(action string, arg []byte) error {
	_, err := h.posted(action, arg)
	return err
}

func (h *remoteHome) posted(action string, arg []byte) (any, error) {
	src := h
	if h.first != nil { // a further provider: into her world as the first's posts go
		src = h.first
	}
	src.mu.Lock()
	apply, line, presence := src.apply, src.line, src.presence
	src.mu.Unlock()
	switch action {
	case "home_event":
		var a struct {
			Event semhome.Event `json:"event"`
		}
		if err := json.Unmarshal(arg, &a); err != nil {
			return nil, fmt.Errorf("home_event: %v", err)
		}
		if apply == nil {
			return nil, errHomeNotReady
		}
		if a.Event.At == 0 { // a module has no clock of its own to give: her time (her clock's: simclock.go)
			a.Event.At = h.clock.unix()
		}
		return apply(a.Event)
	case "home_line":
		var a struct{ Key, Text string }
		if err := json.Unmarshal(arg, &a); err != nil || a.Key == "" {
			return nil, fmt.Errorf("home_line: a key (%v)", err)
		}
		if line == nil {
			return nil, errHomeNotReady
		}
		line(a.Key, a.Text)
	case "home_observed":
		var a struct {
			Lines []string `json:"lines"`
		}
		if err := json.Unmarshal(arg, &a); err != nil {
			return nil, fmt.Errorf("home_observed: %v", err)
		}
		h.mu.Lock()
		h.observed = a.Lines
		h.mu.Unlock()
	case "home_rediscover": // its home may have changed (Home Assistant back after a loss): discovered again (subject.go)
		src.ask(h.name)
	case "home_presence":
		var a struct {
			Presence core.Presence `json:"presence"`
		}
		if err := json.Unmarshal(arg, &a); err != nil {
			return nil, fmt.Errorf("home_presence: %v", err)
		}
		if presence == nil {
			return nil, errHomeNotReady
		}
		presence(a.Presence)
	}
	return nil, nil
}

// remoteDevice: her rules' commands to the home's devices.
type remoteDevice struct{ h *remoteHome }

func (d remoteDevice) Do(kind, role, op string, value any) bool {
	ctx, cancel := callCtx()
	defer cancel()
	var r struct {
		OK bool `json:"ok"`
	}
	if err := d.h.call(ctx, homeToolPrefix+"do", map[string]any{"kind": kind, "role": role, "op": op, "value": value}, &r); err != nil {
		stdlog.Printf("home: %v", err)
		return false
	}
	return r.OK
}

// remoteMusic: the home's player.
type remoteMusic struct{ h *remoteHome }

func (m remoteMusic) Play(ctx context.Context, url string) error {
	return m.h.call(ctx, homeToolPrefix+"music", map[string]any{"op": "play", "url": url}, nil)
}
func (m remoteMusic) Stop(ctx context.Context) error {
	return m.h.call(ctx, homeToolPrefix+"music", map[string]any{"op": "stop"}, nil)
}
func (m remoteMusic) Volume(ctx context.Context, v float64) error {
	return m.h.call(ctx, homeToolPrefix+"music", map[string]any{"op": "volume", "volume": v}, nil)
}

// HushByStop (music.HushByStop): the home's player has no pause in its tool (an older plugin): her station is
// stopped while the person and she talk, and played again, live, when she sleeps.
func (remoteMusic) HushByStop() bool { return true }

// remotePausingMusic: the home's player whose tool pauses, resumes and says its state (music_pause): her hush
// pauses it (music.Pauser), and resumes it only if it is still paused on what it played.
type remotePausingMusic struct{ remoteMusic }

type playerState struct {
	State string `json:"state"` // playing, paused, idle
	Media string `json:"media"`
}

func (m remotePausingMusic) state(ctx context.Context) (playerState, error) {
	var s playerState
	err := m.h.call(ctx, homeToolPrefix+"music", map[string]any{"op": "state"}, &s)
	return s, err
}

// Pause (music.Pauser): paused if it plays; what it played ("?" when it does not say).
func (m remotePausingMusic) Pause(ctx context.Context) (string, error) {
	s, err := m.state(ctx)
	if err != nil || s.State != "playing" {
		return "", err
	}
	if err := m.h.call(ctx, homeToolPrefix+"music", map[string]any{"op": "pause"}, nil); err != nil {
		return "", err
	}
	if s.Media == "" {
		return "?", nil
	}
	return s.Media, nil
}

// Resume (music.Pauser): played again only if still paused on what (stopped, or another media: left be).
func (m remotePausingMusic) Resume(ctx context.Context, what string) (bool, error) {
	s, err := m.state(ctx)
	if err != nil || s.State != "paused" || (what != "?" && s.Media != what) {
		return false, err
	}
	return true, m.h.call(ctx, homeToolPrefix+"music", map[string]any{"op": "resume"}, nil)
}

// remoteHush: the home's other players (its hush_players), paused while the person and she talk and played on
// when she sleeps, by the plugin (nina_home_hush).
type remoteHush struct{ h *remoteHome }

func (r remoteHush) Hush()     { r.do("hush") }
func (r remoteHush) Continue() { r.do("continue") }
func (r remoteHush) do(op string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := r.h.call(ctx, homeToolPrefix+"hush", map[string]any{"op": op}, nil); err != nil {
		stdlog.Printf("home: %s: %v", op, err)
	}
}

// remoteAgenda: the home's lists and calendars.
type remoteAgenda struct{ h *remoteHome }

func (a remoteAgenda) CreateEvent(ctx context.Context, id, summary, start, end, note string) error {
	return a.h.call(ctx, homeToolPrefix+"agenda", map[string]any{"op": "create_event", "id": id, "summary": summary, "start": start, "end": end, "note": note}, nil)
}
func (a remoteAgenda) AddItem(ctx context.Context, id, summary, due, note string) error {
	return a.h.call(ctx, homeToolPrefix+"agenda", map[string]any{"op": "add_item", "id": id, "summary": summary, "due": due, "note": note}, nil)
}
func (a remoteAgenda) RemoveItem(ctx context.Context, id, item string) error {
	return a.h.call(ctx, homeToolPrefix+"agenda", map[string]any{"op": "remove_item", "id": id, "item": item}, nil)
}
func (a remoteAgenda) Items(ctx context.Context, id string) ([]string, error) {
	var r struct {
		Items   []string `json:"items"`
		Unknown bool     `json:"unknown"`
	}
	if err := a.h.call(ctx, homeToolPrefix+"agenda", map[string]any{"op": "items", "id": id}, &r); err != nil {
		return nil, err
	}
	if r.Unknown {
		return nil, agenda.ErrNoItems
	}
	return r.Items, nil
}

// remoteReader: what her read tools show of the home (its names kept a minute).
type remoteReader struct {
	h     *remoteHome
	mu    sync.Mutex
	at    time.Time
	named struct{ Lists, Calendars, Weathers []registry.Named }
}

func (r *remoteReader) names() (l, c, w []registry.Named) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.at) > time.Minute {
		ctx, cancel := callCtx()
		var n struct{ Lists, Calendars, Weathers []registry.Named }
		if err := r.h.call(ctx, homeToolPrefix+"read", map[string]any{"op": "named"}, &n); err == nil {
			r.named, r.at = n, time.Now()
		} else {
			stdlog.Printf("home: %v", err)
		}
		cancel()
	}
	return r.named.Lists, r.named.Calendars, r.named.Weathers
}

func (r *remoteReader) Lists() []registry.Named     { l, _, _ := r.names(); return l }
func (r *remoteReader) Calendars() []registry.Named { _, c, _ := r.names(); return c }
func (r *remoteReader) Weathers() []registry.Named  { _, _, w := r.names(); return w }
func (r *remoteReader) Items(ctx context.Context, id, status string) ([]string, error) {
	var o struct {
		Items []string `json:"items"`
	}
	err := r.h.call(ctx, homeToolPrefix+"read", map[string]any{"op": "items", "id": id, "status": status}, &o)
	return o.Items, err
}
func (r *remoteReader) Events(ctx context.Context, id string, window time.Duration, n int) ([]string, error) {
	var o struct {
		Items []string `json:"items"`
	}
	err := r.h.call(ctx, homeToolPrefix+"read", map[string]any{"op": "events", "id": id, "window_s": window.Seconds(), "n": n}, &o)
	return o.Items, err
}
func (r *remoteReader) Forecast(ctx context.Context, id, kind string, n int) (string, error) {
	var o struct {
		Text string `json:"text"`
	}
	err := r.h.call(ctx, homeToolPrefix+"read", map[string]any{"op": "forecast", "id": id, "kind": kind, "n": n}, &o)
	return o.Text, err
}

// remoteHost: a rule package's host that lives in the home's process (Home Assistant's glow): each beat and each
// fired event crosses over; its taste is its own there (her world's taste does not cross).
type remoteHost struct {
	h   *remoteHome
	pkg string

	mu  sync.Mutex
	now string // the mood it holds the home in, as its last beat said
}

func (r *remoteHost) Tick(counts map[string]int) []string {
	ctx, cancel := callCtx()
	defer cancel()
	var o struct {
		Lines   []string `json:"lines"`
		MoodNow string   `json:"mood_now"`
	}
	if err := r.h.call(ctx, homeToolPrefix+"host", map[string]any{"package": r.pkg, "op": "tick", "counts": counts}, &o); err != nil {
		return nil
	}
	r.mu.Lock()
	r.now = o.MoodNow
	r.mu.Unlock()
	return o.Lines
}

func (r *remoteHost) OnEvent(name string, args []string, payload map[string]any) {
	ctx, cancel := callCtx()
	defer cancel()
	if err := r.h.call(ctx, homeToolPrefix+"host", map[string]any{"package": r.pkg, "op": "event", "name": name, "args": args, "payload": payload}, nil); err != nil {
		stdlog.Printf("home: %v", err)
	}
}

// OnConcluded: what the fired rule concluded (metishome.Concluder), told in the same event as its name, so a plugin's
// host need not know a rule by it; a plugin of before reads the name alone.
func (r *remoteHost) OnConcluded(name string, effects []string, payload map[string]any) {
	ctx, cancel := callCtx()
	defer cancel()
	if effects == nil {
		effects = []string{} // a rule that concludes nothing: told so
	}
	if err := r.h.call(ctx, homeToolPrefix+"host", map[string]any{"package": r.pkg, "op": "event", "name": name, "effects": effects, "payload": payload}, nil); err != nil {
		stdlog.Printf("home: %v", err)
	}
}

func (r *remoteHost) Name(handle string) (string, bool) {
	ctx, cancel := callCtx()
	defer cancel()
	var o struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
	}
	if err := r.h.call(ctx, homeToolPrefix+"host", map[string]any{"package": r.pkg, "op": "name", "handle": handle}, &o); err != nil {
		return "", false
	}
	return o.Name, o.OK
}

// remoteMoodyHost: one that follows the home's moods (core.Moody).
type remoteMoodyHost struct {
	remoteHost
	kind string
}

func (r *remoteMoodyHost) MoodKind() string { return r.kind }
func (r *remoteMoodyHost) SetMoods(tags map[string][]string) {
	r.h.mu.Lock()
	if r.h.moods == nil {
		r.h.moods = map[string]map[string][]string{}
	}
	r.h.moods[r.pkg] = tags
	r.h.mu.Unlock()
	ctx, cancel := callCtx()
	defer cancel()
	r.h.call(ctx, homeToolPrefix+"host", map[string]any{"package": r.pkg, "op": "set_moods", "tags": tags}, nil)
}
func (r *remoteMoodyHost) HerMood(m string) {
	ctx, cancel := callCtx()
	defer cancel()
	r.h.call(ctx, homeToolPrefix+"host", map[string]any{"package": r.pkg, "op": "her_mood", "mood": m}, nil)
}
func (r *remoteMoodyHost) MoodNow() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

// webAddr is her panel's address as her dialogue's config sets it (its web plugin), "" the default.
func webAddr(c Config) string {
	if c.Panel.Web != "" { // given at her start (panelat.go)
		return c.Panel.Web
	}
	dcfg, err := dialogue.LoadConfig(expand(c.Dialogue))
	if err != nil {
		return ""
	}
	var web struct {
		Addr string `yaml:"addr"`
	}
	if n, ok := dcfg.Plugins["web"]; ok {
		n.Decode(&web)
	}
	return web.Addr
}
