// Package plugin is Nina's plugin registry (docs/design/plugins.md, the way there, step 3; docs/design/registry.md).
// A plugin's Go part (its binding) is linked by the deployment's binary, nina-ha-integration's cmd/nina or the
// tablet's mobile/, and registers itself in its init:
//
//	func init() { plugin.Register(googlePlugin{}) }
//
// A registered part does nothing until the deployment lists the plugin (nina.yaml plugins:, or installed from a
// marketplace): Active is those of the list that are registered. Each brings what its faces say, all optional:
// Integrations (its steps in her guided setup) and Wire (its backends: her agenda, the read tools' lists and
// calendars, the albums, its tools, its channels). Its domains are her composition's (certified in nina-narratives), its cards
// its web/ (plugin-cards.md).
//
// The package is a leaf: it imports only packages below the app (agenda, setup, tasks), so a plugin's repository
// imports it and nina-live never imports a plugin.
package plugin

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/agenda"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/mcp"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/setup"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Plugin is a plugin's Go part: its name is its plugin.yaml name (the registry's key).
type Plugin interface {
	Name() string
}

// Integrations: the plugin's steps in her guided setup (its keys, its sign-in), beside her own.
type Integrations interface {
	Integrations() []setup.Integration
}

// EnvIntegrations: Integrations made with its Env (its config, its settings' folder: Home Assistant's token step).
type EnvIntegrations interface {
	IntegrationsFor(env Env) []setup.Integration
}

// TestTool is the same check where a plugin is not a Go part: its own tool, by this name, in its contract (a process's
// MCP tool, a module's tool listed in its plugin.yaml; docs/design/plugin-unification.md), called with {"config": its
// settings as saved}, its answer in words. Her Settings' Test calls it, wherever the plugin runs.
const TestTool = "nina_plugin_test"

// Tester: the plugin's own check of its settings, from her Settings' Test (plugin.yaml test:): with what the person
// saved (env.Config read again), reach its service and say what was found ("connected to Home Assistant 2026.11:
// 3 rooms, 1 light, 2 ventilation units"), changing nothing. An error says what is wrong in the person's words.
type Tester interface {
	Test(ctx context.Context, env Env) (string, error)
}

// Home: the plugin is the home's integration (Home Assistant's: nina-ha-plugin). Before her start, discovery reads
// its registries (Discover: nil, nil for a home it cannot list: the map as written); then, over the home's map,
// WireHome gives the home's far ends (app.WithHome; the deployment's own parts stay the deployment's).
type Home interface {
	// Discover: the home's map from the integration's own registries, the slots kept from prev (the last map's JSON;
	// nil: none) and the person's corrections (overrides: home.overrides.yaml's bytes; nil: none). How a home is
	// read is the integration's (nina-ha-plugin discover/, moved from nina-live 2026-12-03); the map's form is the
	// semantic world's (world/home.map.json).
	Discover(ctx context.Context, env Env, prev, overrides []byte) (*Discovery, error)
	WireHome(ctx context.Context, env Env, m *semhome.Map, mapPath string, h *HomeWiring) error
}

// Discovery is one discovery of the home: the map's JSON, its report's JSON (home.discovery.json; her settings show
// its "candidates"), a line for her log and notes (each logged).
type Discovery struct {
	Map, Report []byte
	Summary     string
	Notes       []string
}

// HomeWiring is what the home's integration brings, every part optional.
type HomeWiring struct {
	Has    []string         // what the deployment then has, for the plugins' needs ("hass")
	Device metishome.Device // the home's devices (her rules' commands)
	Agenda agenda.Backend   // her lists and calendars there
	// AgendaHandles: the agenda domain's handles on its lists and calendars (with Agenda; the shopping list stays
	// the home's when another plugin's agenda takes the rest)
	AgendaHandles map[string]string
	Music         music.Backend                            // its media players
	Hosts         []core.PluginHost                        // its rules' hosts (Home Assistant's glow: the bedroom light through Alexa)
	Publish       func(state string, attrs map[string]any) // her persona, where the home's screens show it
	Reader        Reader                                   // the read tools' lists, calendars, weather
	Observed      func() []string                          // its lines for her silent context
	// Watch: the home's readings into her world (apply), and its lines (line), until ctx ends
	Watch    func(ctx context.Context, apply func(semhome.Event) (semhome.Out, error), line func(key, text string))
	Presence func(ctx context.Context, set func(core.Presence)) // a radar's
	Albums   func(ctx context.Context) ([]string, error)
	Tools    []tasks.Tool
	// TaskTools: her tasks' only, not the voice's (what no card of hers covers: each call logged as uncovered)
	TaskTools []tasks.Tool
	// Hush: its players that stop while the person and she talk, and go on when she sleeps (her dialogue's hushers;
	// her own radio is the music host's: Music)
	Hush []Husher
	// Carrier: a subject package's orders, each to the provider of its device (metishome subject.go); Discovered:
	// what each provider found, as the semantic world's discovered event takes it (for a subject package only)
	Carrier    metishome.Carrier
	Discovered func(ctx context.Context, fresh bool) []*semhome.Discovered
	// Rediscover: a provider's name each time its home should be discovered again (Home Assistant back after a loss,
	// its process started anew)
	Rediscover <-chan string
}

// Husher is a sound of the home that stops while the person and she talk (Hush) and goes on after (Continue):
// fsttm-live's dialogue.Husher, without its import.
type Husher interface {
	Hush()
	Continue()
}

// Wirer: the plugin's backends, wired at her start.
type Wirer interface {
	Wire(ctx context.Context, env Env, w *Wiring) error
}

// Env is what a plugin is given at her start.
type Env struct {
	Name   string         // its name
	Dir    string         // its checkout (plugin.yaml there); "" when the deployment lists none
	Config map[string]any // its config: nina.yaml plugins: [{name, path, config: {…}}]
	Expand func(string) string
	Logf   func(format string, args ...any)
	// MCP: the deployment's MCP servers (nina.yaml mcp:); a plugin uses those of its roles (Home Assistant's: assist,
	// config)
	MCP []mcp.Server
	// ConfigDir: the plugin's settings folder on this machine (~/.config/nina/plugins/<name>: its secrets' files)
	ConfigDir string
	// Section is a top-level section of the deployment's config file by name (nil: none), for a plugin's old one
	// (Home Assistant's hass:)
	Section func(name string) map[string]any
	// Last is the newest event of a kind in her log (its data; nil: none): a plugin's choices kept there
	// (her setup's Google services: stream setup, kind services)
	Last func(stream, kind string) map[string]any
	// Log puts an event in her log (her setup's: stream setup)
	Log func(stream, kind, key string, data map[string]any)
	// Task runs a goal as a quiet task of hers (its result is the caller's: a channel's answer, no NOTE); an error
	// while she has no task runner. Callable once she runs (her channels' answers), not during Wire.
	Task func(ctx context.Context, goal string) (string, error)
	// Event puts an event on her screens' stream (a card's); dropped before her screens listen
	Event func(kind string, data map[string]any)
	// Changed: something of the plugin's changed by itself (a channel linked, its groups read): her settings redrawn
	Changed func()
	// Strain: an outside service failed the plugin, or answered again (err nil), for her strain, by its source's name
	// ("whatsapp": her models busy for an answer)
	Strain func(source string, err error)
}

// Channel is a messaging channel a plugin brings (the communication plugin's WhatsApp): opened in Wire, started
// with her (Start, once her screens listen; it connects in the background and returns). One that is also her
// settings' WhatsApp (core.WhatsAppShows) or her setup's (setup.WhatsApp) is given to them.
type Channel interface {
	Name() string
	Start(ctx context.Context)
}

// Named is a list, a calendar or a weather source by its id and its name.
type Named struct{ ID, Name string }

// Reader reads what her read tools show (reading only: what changes them is a domain's command).
type Reader interface {
	Lists() []Named
	Items(ctx context.Context, id, status string) ([]string, error)
	Calendars() []Named
	Events(ctx context.Context, id string, window time.Duration, n int) ([]string, error)
	Weathers() []Named
	Forecast(ctx context.Context, id, kind string, n int) (string, error)
}

// Lists is a plugin's lists and calendars for her read tools (the weather stays the deployment's).
type Lists interface {
	Lists() []Named
	Items(ctx context.Context, id, status string) ([]string, error)
	Calendars() []Named
	Events(ctx context.Context, id string, window time.Duration, n int) ([]string, error)
}

// Line is one keyed line of her silent context (a calendar's coming week, a list's open items).
type Line struct {
	Key, Text string
	Items     []Item // a list's items one by one, for her screens (a numbered list with their times); her context keeps Text
}

// Item is one item of a list line: its text and when it was put there (or last changed; zero: not known).
type Item struct {
	Text string    `json:"text"`
	At   time.Time `json:"at,omitempty"`
	Due  string    `json:"due,omitempty"` // its due date, as the list gives it
}

// PickerSession is a photo picking: its page (for the QR code), whether the person is done, until when.
type PickerSession struct {
	ID, URI string
	Done    bool
	Expires time.Time
}

// Photos is her albums with a picker: the person picks photos, she copies them into her own album.
type Photos interface {
	NewPicking(ctx context.Context) (PickerSession, error)
	Picking(ctx context.Context, id string) (PickerSession, error)
	CopyPicked(ctx context.Context, id, album string) (int, error)
}

// Video is one video found.
type Video struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Channel string `json:"channel"`
}

// Videos is her screen tool's search and her own playlists.
type Videos interface {
	Search(ctx context.Context, words string, n int) ([]Video, error)
	Playlist(ctx context.Context, name string) (id, title string, err error)
}

// Wiring is what plugins bring to her start. A part the deployment already has stays the deployment's; a
// plugin fills one still empty, the first in the deployment's order.
type Wiring struct {
	Agenda agenda.Backend                              // her calendars and lists (the agenda domain's backend)
	Reader Reader                                      // the read tools' lists, calendars, weather
	Albums func(ctx context.Context) ([]string, error) // the photo albums her screen can show
	Tools  []tasks.Tool                                // its tools, the voice's and the tasks' (added, not filled)
	// AgendaHandles: the agenda domain's handles on the plugin's own lists and calendars (with Agenda)
	AgendaHandles map[string]string
	Lists         Lists                              // the read tools' lists and calendars (merged with the deployment's by part)
	Lines         []func(ctx context.Context) []Line // what the plugin observes, for her silent context (added)
	Photos        Photos                             // her albums with a picker
	Videos        Videos                             // her screen tool's videos
	Channels      []Channel                          // her messaging channels (added)
}

var (
	mu  sync.Mutex
	reg = map[string]Plugin{}
)

// Register adds a plugin's Go part (in its init). A name registered twice is a build's mistake: it panics.
func Register(p Plugin) {
	mu.Lock()
	defer mu.Unlock()
	n := p.Name()
	if n == "" {
		panic("plugin: a plugin without a name")
	}
	if _, ok := reg[n]; ok {
		panic(fmt.Sprintf("plugin: %q registered twice", n))
	}
	reg[n] = p
}

// Lookup is a registered plugin by name.
func Lookup(name string) (Plugin, bool) {
	mu.Lock()
	defer mu.Unlock()
	p, ok := reg[name]
	return p, ok
}

// Names are the registered plugins' names, sorted.
func Names() []string {
	mu.Lock()
	defer mu.Unlock()
	var out []string
	for n := range reg {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Listed is one plugin the deployment lists: its name, its checkout, its config.
type Listed struct {
	Name   string
	Dir    string
	Config map[string]any
}

// Active is a listed plugin with its Go part registered.
type Active struct {
	Plugin
	Env Env
}

// Activate are the listed plugins whose Go part is registered, in the list's order (a listed plugin with no Go part
// brings its cards and domains only).
func Activate(list []Listed, expand func(string) string, logf func(string, ...any)) []Active {
	var out []Active
	seen := map[string]bool{}
	for _, l := range list {
		if seen[l.Name] {
			continue
		}
		seen[l.Name] = true
		if p, ok := Lookup(l.Name); ok {
			out = append(out, Active{p, Env{Name: l.Name, Dir: l.Dir, Config: l.Config, Expand: expand, Logf: logf}})
		}
	}
	return out
}

// Wire wires each active plugin, in order, into w; a plugin's error is reported and the rest go on. A part a plugin
// brings fills w's only when w's is still empty; tools are added.
func Wire(ctx context.Context, active []Active, w *Wiring) []error {
	var errs []error
	for _, a := range active {
		wr, ok := a.Plugin.(Wirer)
		if !ok {
			continue
		}
		var got Wiring
		if err := wr.Wire(ctx, a.Env, &got); err != nil {
			errs = append(errs, fmt.Errorf("plugin %s: %w", a.Name(), err))
			continue
		}
		tookAgenda := w.Agenda == nil && got.Agenda != nil
		if tookAgenda {
			w.Agenda = got.Agenda
		}
		if w.Reader == nil {
			w.Reader = got.Reader
		}
		if w.Albums == nil {
			w.Albums = got.Albums
		}
		if tookAgenda && got.AgendaHandles != nil { // its handles go with its agenda
			w.AgendaHandles = got.AgendaHandles
		}
		if w.Lists == nil {
			w.Lists = got.Lists
		}
		if w.Photos == nil {
			w.Photos = got.Photos
		}
		if w.Videos == nil {
			w.Videos = got.Videos
		}
		w.Tools = append(w.Tools, got.Tools...)
		w.Lines = append(w.Lines, got.Lines...)
		w.Channels = append(w.Channels, got.Channels...)
	}
	return errs
}

// SetupIntegrations are the active plugins' steps in her guided setup, in order.
func SetupIntegrations(active []Active) []setup.Integration {
	var out []setup.Integration
	for _, a := range active {
		if in, ok := a.Plugin.(EnvIntegrations); ok {
			out = append(out, in.IntegrationsFor(a.Env)...)
		} else if in, ok := a.Plugin.(Integrations); ok {
			out = append(out, in.Integrations()...)
		}
	}
	return out
}
