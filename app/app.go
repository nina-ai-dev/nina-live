// Package app is Nina in one process, as a library: her voice (fsttm-live's pkg/dialogue) and the core
// (core/: her log, the world rebuilt from it, the home's rules composed under the director, her System 2
// on pi), assembled from her config and the backends a deployment gives her (Backends: nina-ha-plugin's Home
// Assistant at home, Google's APIs and the tablet's own player elsewhere). The persona depends on no
// deployment; a deployment's cmd/nina builds the backends and calls Run (the redesign, s-b478fe59).
//
// Gemini Live (System 1) has the home's cards and, with tasks on, delegate(goal): an open-ended goal
// becomes a pi task (System 2) whose result she says as a NOTE.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nina-ai-dev/nina-core/explain"
	"github.com/nina-ai-dev/nina-live/guests"
	"github.com/nina-ai-dev/nina-live/homedomain"
	"github.com/nina-ai-dev/nina-live/sun"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-core/agenda"
	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-core/music"
	"github.com/nina-ai-dev/nina-core/tasks"
	semhome "github.com/nina-ai-dev/nina-home/home"
	"github.com/nina-ai-dev/nina-live/mcp"
	"github.com/nina-ai-dev/nina-live/narration"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/services/weather"
	"github.com/nina-ai-dev/nina-live/setup"
	"github.com/nina-ai-dev/nina-live/stage"
	"github.com/nina-ai-dev/nina-live/websearch"
	"google.golang.org/genai"
	"gopkg.in/yaml.v3"
)

// Config is nina.yaml (the persona's part: a deployment's own sections beside it, as the home plugin's hass).
type Config struct {
	Log string `yaml:"log"`
	// Workspace: her Metis workspace, where her surprises are dropped for the loop to take and rule, and her panel's
	// /metis/ ("": metis beside her log, her own data; never the catalog's checkout, 2026-12-18)
	Workspace string `yaml:"workspace"`
	// Backups: her log copied each day to backups/ beside it, the newest Keep kept (0: 7; negative: none)
	Backups struct {
		Keep int `yaml:"keep"`
	} `yaml:"backups"`
	// Screen: her screens on this machine. Still: her face does not move while she is asleep (a small machine that
	// runs hot: pero's Pi 4, the user 2026-12-08); her Settings may turn it on or off ("still" action)
	Screen struct {
		Still bool `yaml:"still"`
	} `yaml:"screen"`
	// Plan: her planner (core/plan.go). Off: not opened on this machine: it is loaded whole at her start, 44 MB of Go
	// memory and as much beside it, a third of her start on a Fire 7 (912 MB), whose memory it took past her limit
	// (v0.1.107, 2026-12-14: all four cores collecting without end). Her app turns it off on a small device
	// (mobile/memory.go); she answers there as she does where no planner is built.
	Plan struct {
		Off bool `yaml:"off"`
	} `yaml:"plan"`
	// Rules: keep: what her director keeps is rebuilt from her log at a start (rules-run-on step 1; off by default)
	// spans: the minutes of the spans her rules name for how long a deed takes to show (moment, quarter, half_hour,
	// hour; core.DefaultSpans for one left out)
	Rules struct {
		Keep  bool               `yaml:"keep"`
		Spans map[string]float64 `yaml:"spans"`
	} `yaml:"rules"`
	Home struct {
		Root            string        `yaml:"root"`
		Metisc          string        `yaml:"metisc"`
		Packages        []string      `yaml:"packages"`
		Beat            time.Duration `yaml:"beat"`
		CheckpointEvery int           `yaml:"checkpoint_every"`
		CallTimeout     time.Duration `yaml:"call_timeout"`
		Composed        bool          `yaml:"composed"`
		// GlowRoom: the room of her home's map whose light her glow's rules drive (its colours by her taste and the
		// home's character), whichever plugin provides it; default the bedroom
		GlowRoom  string        `yaml:"glow_room"`
		WorldBeat time.Duration `yaml:"world_beat"` // the semantic world's own clock (0: the rules' beat)
		// the ontology's source folder, when it is not beside the catalog (core ontologyOf); its gate is always on
		Ontology               string   `yaml:"ontology"`
		ChoiceShadowAddressees []string `yaml:"choice_shadow_addressees"`
		// the choice port live (docs/design/choice-port.md): who may answer the remedy choices her director offers
		// instead of drawing (roles or persons: owner, member, guest); none: drawn by weight, as an unattended home
		ChoiceAddressees []string `yaml:"choice_addressees"`
		Route            string   `yaml:"route"` // director: every card's intent through the director (the redesign's step 4); "" straight to the card
		// the home's map (discover/): Map, where it is (default: <root>/world/home.map.json, or with Discover
		// <log's dir>/home.map.json); Discover, from Home Assistant's registries at each start (the user,
		// 2026-11-29); Overrides, the person's corrections to it (words to add, ids to leave out; YAML)
		Map string `yaml:"map"`
		// Catalog: the deployment's own root (its catalog: world/home.map.json) when a binding's composition replaced
		// Root; "" when none did (configureHome)
		Catalog string `yaml:"-"`
		// Fallback: a bound premises' own map (its plugin's world/*.map.json, configureHome), read until her home's
		// providers have discovered one, in place of <root>/world/home.map.json; "" a house's
		Fallback  string `yaml:"-"`
		Discover  bool   `yaml:"discover"`
		Overrides string `yaml:"overrides"`
	} `yaml:"home"`
	Dialogue string `yaml:"dialogue"`
	// Persona is Nina herself: her persona plugin's folder (personas/nina: plugin.yaml, persona.yaml, persona.md, as
	// every persona's; the user, 2026-12-14), or her character's file (a phone's assets; prompts/nina.md, from before,
	// is found at ../personas/nina); Voice, the voice's protocol (prompts/voice.md), every persona's: with her
	// character, the dialogue's charter. Her task model is given neither (taskSystem).
	// Role: no longer read (said once in her log when set): the plugins installed decide her rules, the widest image
	// among them (binding.go activeBinding)
	Role    string            `yaml:"role"`
	Persona string            `yaml:"persona"`
	Voice   string            `yaml:"voice"`
	Levels  map[string]string `yaml:"levels"`
	// Agenda: a target handle (catalog/domains/agenda) → its id in the agenda's backend (default: the backend's own,
	// its plugin's AgendaHandles)
	Agenda map[string]string `yaml:"agenda"`
	Tasks  struct {
		Enabled   bool          `yaml:"enabled"`
		Provider  string        `yaml:"provider"`
		Model     string        `yaml:"model"`
		Key       string        `yaml:"key"`
		Charter   string        `yaml:"charter"`
		MaxTurns  int           `yaml:"max_turns"`
		Timeout   time.Duration `yaml:"timeout"`
		Transform *bool         `yaml:"transform"`
		Steer     *bool         `yaml:"steer"`
		FollowUp  *bool         `yaml:"follow_up"`
		// Typed: her panel takes a goal straight to her task runner (POST /api/do {"action":"task","arg":GOAL}), as a
		// person's request past her voice: a harness's or a benchmark's (scripts/harness/office.sh task), never a house's
		Typed bool `yaml:"typed"`
		// Trace: each request of her tasks and its answer logged whole ("turn": what was put before, her thinking, calls,
		// tokens, time): a harness's or a benchmark's, never a house's (the log would keep her every request)
		Trace bool `yaml:"trace"`
		// her memory before each request: what the task's words find of before (default on; memory subject, step 1)
		Recall *bool `yaml:"recall"`
		// an answer accountable to what its calls did (tasks.Mechanisms.Account; default on)
		Account *bool `yaml:"account"`
		// a goal goes through the escalate package's rules (the redesign's step 6): whether one starts, and steering or
		// stopping the one that runs. Default on (the maintainer, 2026-12-06: the rules decide); false: the voice's own
		// delegate tool, as before
		Escalate *bool `yaml:"escalate"`
		Fallback []struct {
			Provider string `yaml:"provider"`
			Model    string `yaml:"model"`
			Key      string `yaml:"key"`
		} `yaml:"fallback"` // the one-shot asks' (narration) next models when the first fails
		// thinking: how much her models think before answering (low, medium, high; default low): her Settings may change it
		Thinking string `yaml:"thinking"`
	} `yaml:"tasks"`
	Search struct { // web_search (websearch/): Google Search grounding through Gemini Flash
		Enabled bool     `yaml:"enabled"`
		SearXNG string   `yaml:"searxng"` // its URL: tried first
		Models  []string `yaml:"models"`  // Gemini grounding, tried in order after it
		Key     string   `yaml:"key"`
		Daily   int      `yaml:"daily"` // web queries a day at most
	} `yaml:"search"`
	Music struct { // one knob for the music and her voice (music.Link; fsttm-live scripts/calib)
		Top       float64  `yaml:"top"`       // the stream's level at 100 %, dBFS RMS on the speakers' feed (0: the music's own volume)
		Under     float64  `yaml:"under"`     // unused since the hush (2026-12-05: the music stops while the person and she talk); kept so old configs load
		Curve     string   `yaml:"curve"`     // the player's volume law: mpd (software mixer) | pulse (MPD's mixer_type hardware on PulseAudio)
		Languages []string `yaml:"languages"` // the stations' languages this place listens to (Radio Browser's: english, romanian…; empty: any)
		// Directory: Radio Browser's address ("": its own); a harness's stand-in (office.sh FAKEWEB=1), where the web is
		// not asked
		Directory string `yaml:"directory"`
		// MPD: the player, a Music Player Daemon spoken to directly (host:port, 127.0.0.1:6600), where no plugin gives her
		// one (the persona alone in Docker on a Pi: the user, 2026-12-04, "we lost music in the Docker image")
		MPD         string `yaml:"mpd"`
		MPDPassword string `yaml:"mpd_password"`
		// the taste's evidence: a station on this long is kept, one left within this is skipped (0: 10 min, 90 s)
		KeepAfter  time.Duration `yaml:"keep_after"`
		SkipWithin time.Duration `yaml:"skip_within"`
	} `yaml:"music"`
	// YouTube (youtube/): her screen's videos found by search (an API key), her own playlists by name
	YouTube struct {
		Key       string            `yaml:"key"`       // the API key's file
		Playlists map[string]string `yaml:"playlists"` // her own: name → id (unlisted ones the key cannot list)
	} `yaml:"youtube"`
	// WhatsApp (whatsapp/): her own number's channel, a linked device (linked from the communication plugin's card)
	WhatsApp struct {
		Enabled bool          `yaml:"enabled"`
		Store   string        `yaml:"store"`    // its SQLite file (whatsmeow's keys, her messages)
		Names   []string      `yaml:"names"`    // words naming her in a group (nina)
		Show    []string      `yaml:"show"`     // groups on her screen's card, by name
		MinGap  time.Duration `yaml:"min_gap"`  // between two answers in one chat (10 s)
		PerHour int           `yaml:"per_hour"` // answers an hour in all (30)
		Answer  string        `yaml:"answer"`   // named (direct and named in groups) | self (only the number's own chat) | none
		Keep    []string      `yaml:"keep"`     // chats kept: self, names, all (none: all)
	} `yaml:"whatsapp"`
	// Narration: what her domains did and why, told as it happens by a local model, on its card (narration/)
	Narration narration.Config `yaml:"narration"`
	// Explain: "why?" by the act's why-cone inside its domain (on when absent: the user, 2026-12-01); cone: false, the
	// time window as before
	Explain struct {
		Cone *bool  `yaml:"cone"`
		Stop string `yaml:"stop"` // full (default), window, repeat
	} `yaml:"explain"`
	// Presence: a radar's readings posted to her panel (POST /api/do {"action":"presence","arg":JSON}: the Pi's LD2410C,
	// fsttm-live cmd/radar -nina; no Home Assistant). Engage: woken by someone stepping up, she sleeps again when nobody
	// speaks to her this long (the user, 2026-12-03: 10 s; 0: as her dialogue keeps her)
	Presence struct {
		Engage time.Duration `yaml:"engage"`
	} `yaml:"presence"`
	Radar *bool `yaml:"radar"` // the radar's distance aims her voice (default true); false where her speakers are not where it is
	// Path: the config file this was read from (set by the deployment's main): a plugin reads its old section there
	// (registry.Env.Section: Home Assistant's hass:)
	Path string `yaml:"-"`
	// SimClock: her clock is a harness's simulated one (simclock.go). Set by cmd/nina's -simulated-clock flag alone:
	// no key of nina.yaml reaches it, so a deployed start has the machine's clock whatever its config says.
	SimClock bool `yaml:"-"`
	// Panel: her panel's addresses given at her start (cmd/nina -web, -grpc: panelat.go) over the config's
	Panel PanelAt `yaml:"-"`
	// Plugins: the deployment's plugins (their registry names and checkouts: plugin.yaml there), whose cards her
	// screens add (docs/design/plugin-cards.md); until nina-lead's registry reads them
	Plugins []Plugin `yaml:"plugins"`
	// PluginStore: where nina-plugin keeps the plugins installed from marketplaces (default
	// ~/.local/share/nina/plugins; "none": none loaded). They load beside Plugins; a name in both is Plugins'.
	PluginStore string `yaml:"plugin_store"`
	// PluginMarkets: the marketplaces a fresh install starts with (owner/repo, owner/repo#branch, a git URL), added once
	// at her first start, in the background, so her settings show their plugins to pick from; the person can remove or
	// replace them. A store that has had marketplaces (or had them all removed) is never changed by it.
	PluginMarkets []string `yaml:"plugin_markets"`
	// Services: the far ends she reaches directly, part by part (services.go: the agenda on Google, the weather on Met.no)
	Services Services `yaml:"services"`
	// Cards: the voice's home tools, "" one per package, "two" director and attended (cards.go, the redesign's step 5)
	Cards string `yaml:"cards"`
	// Gate: the dialogue gate between the voice's understanding and her deeds (dialoguegate):
	// "" or "enforce" (what it does not commit is refused), "shadow" (verdicts in the log's gate stream, nothing blocked), "off"
	Gate string       `yaml:"gate"`
	MCP  []mcp.Server `yaml:"mcp"` // MCP servers whose tools her tasks use (mcp/): Home Assistant's first
}

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// Expand is a path with ~/ at the home directory.
func Expand(p string) string { return expand(p) }

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, p[2:])
	}
	return p
}

func on(b *bool) bool { return b == nil || *b }

// code is what computed the world's checkpoints: this build and the semantic world's version.
func code() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	rev := bi.Main.Version
	for _, s := range bi.Settings {
		if s.Key == "vcs.revision" {
			rev = s.Value
		}
	}
	for _, d := range bi.Deps {
		if strings.HasSuffix(d.Path, "semantic-world/go") {
			rev += " " + d.Version
		}
	}
	return rev
}

const taskCharter = `You are the task runner of the voice the person talks with: a goal the person gave her, carried out with the home's tools and her memory, then answered in two or three short sentences the voice will say.
- The home's tools ask the home's rules; a refusal says why: believe it, and say it.
- A message beginning "HOME" is what the home's systems report (their current beliefs, an outcome after your call): use it, never read it out as such.
- If something you did has not been confirmed yet, say so plainly.
- Say only what the tools and HOME tell you: what you did and how things are now.
- A home tool's ` + "`it`" + `: true only when the person's words name the deed and no thing ("cancel it", "stop") and the thing is
  before them (a card they touched, a timer that is ringing): the host fills it in, or tells you what to ask first; leave
  the thing's own field empty then. A thing your goal or HOME names, name yourself (its number) and leave ` + "`it`" + ` out.

# Your home's rules, as they speak to you

A tool result or a message with the blocks RULES and PATH is your home's rules, not a person. They are a logic that
reasons over the home; you are told what they did, as they did it.
- RULES gives a rule as it is written: its name and its sentence, {X} a slot. Each rule is given once in a task: when a
  PATH names a rule that is not under RULES this time, it was given in an earlier step, above.
- PATH lists the rules that fired in this step, in order: rule[slot=value,…]: what it took -> what it left. Read a line
  by putting its values into its rule's sentence. The lines are one chain: what an earlier line left, a later one took.
- WORDS, when there, gives the person's own word for a value: use it when you speak.
- What the last lines left is what stands: a cause, an idea of the rules, their verdict on your step. Act on it, and
  say it to the person in your own words, the cause first. Never read out a rule's name, a value with an underscore,
  or an atom. "(on a person's word, not read)" marks what somebody said and no sensor shows: say it as said, not as known.

Example, a verdict on your step:
RULES
- no_progress: "That brought nothing new: I try another way."
PATH
1. no_progress[A=wish,Q=light,L=fair,B=eight,C=seven,P=two,R=one]: round(wish,light,fair) budget(wish,light,fair,eight) patience(wish,light,fair,two) -> go_on(wish,light,fair) budget(wish,light,fair,seven) patience(wish,light,fair,one)
Read: your last call brought the wish (the light, fair) no nearer; you may go on, seven steps are left, and one more
empty step ends it. So change something now: call the tool that does the deed, not another question.

Example, a cause and an idea (the rule notice was given in an earlier step, so it is not under RULES here):
RULES
- local: "{Q} is {L} here: a {C} is going on here."
- by_opposing: "A {K} pushes {Q} the other way."
- own: "I {D} a {K}."
PATH
1. notice[Q=freshness,L=low]: became(freshness,here,low) -> why(freshness,low)
2. local[Q=freshness,L=low,C=cooking]: at(cooking,here) -> cause(freshness,low,cooking,here) want(oppose,freshness,low,cooking,here)   (on a person's word, not read)
3. by_opposing[Q=freshness,L=low,C=cooking,K=airing]: want(oppose,freshness,low,cooking,here) -> remedy_option(begin,airing)
4. own[D=begin,K=airing]: remedy_option(begin,airing) -> propose(begin,airing)
Read: the air is stale because cooking is going on (a person said so; nothing measures it); airing works against it;
the rules' idea is to begin airing. Lines 3 and 4 are the steps to the idea: say the cause and the idea, not the steps.`

// Backends are the far ends Nina's hosts and tools reach; nil leaves that part out.
type Backends struct {
	Device metishome.Device // the home's devices (lights, air, media): the world's commands
	// Carrier, Discovered: a subject package's orders to its devices' providers, and the homes they found (subject.go)
	Carrier    metishome.Carrier
	Discovered func(ctx context.Context, fresh bool) []*semhome.Discovered
	Rediscover <-chan string
	Agenda     agenda.Backend // her calendars and lists
	// AgendaHandles: the agenda domain's handles on the deployment's (or its home's) lists and calendars
	AgendaHandles map[string]string
	homeProcs     *procs                                   // her home's process, started before her (remotehome.go): adopted by her plugins' processes
	Music         music.Backend                            // the music's player
	Hush          []registry.Husher                        // the home's other players, stopped while the person and she talk (her dialogue's hushers)
	Hosts         []core.PluginHost                        // her plugins' rules' hosts (Home Assistant's glow)
	Publish       func(state string, attrs map[string]any) // her persona where the home's screens see it
	Reader        Reader                                   // the lists, calendars and weather to read
	Observed      func() []string                          // the integrations' lines now (her silent context)
	// Watch runs until ctx ends: the house's states folded into her world (apply), the integrations'
	// lines as they change (line)
	Watch func(ctx context.Context, apply func(sw.Event) (sw.Out, error), line func(key, text string))
	// ViewItems: a list line's items for her screens (the direct services' lists: a numbered list with their times)
	ViewItems func(key string) []registry.Item
	// AgendaChanged: something may have changed her calendars or lists: they are read again now, and every card that
	// shows them follows (Direct's observer; nil: none)
	AgendaChanged func()
	AgendaFollow  func(func(ctx context.Context)) // F at each reading of her agenda's lines, AgendaChanged's too (nil: none)
	// Presence runs until ctx ends: the radar's presence and distance (her voice's aim)
	Presence func(ctx context.Context, set func(core.Presence))
	Albums   func(ctx context.Context) ([]string, error) // the photo albums her screen can show
	Photos   Photos                                      // her albums with the Picker (add_photos: photos.go)
	// Tools: the deployment's own tools, the voice's and the tasks' (the tablet's radio, alarms and timers
	// through its app; none at home). Until the plugin registry, where each integration brings its own.
	Tools []tasks.Tool
	// Builtins: the app's own plugins whose tools are in Tools (nina-android's android), each its folder: its
	// ontology.yaml ties them (adapter.go tiedBuiltins)
	Builtins map[string]string
	// TaskTools: the deployment's tools for her tasks only (its home's: Home Assistant's own three, hatools)
	TaskTools []tasks.Tool
	// Restart: her process ended to start again with what her setup wrote (nil: exit 75, for systemd's
	// Restart=on-failure; her app on a phone: it reopens itself)
	Restart func()
	// Has: what this deployment has, for the plugins' needs (market Entry.Needs): "hass" (Pascal: Home Assistant),
	// "android" (her app), "machine" (a computer of her own: cmd/nina); her screens hide a marketplace's plugin whose needs are not all here
	Has []string
	// Target: the device this deployment is (market targets.go): "host" (cmd/nina), "android" (her app), "ios"; a plugin
	// whose plugin.yaml names other targets is neither offered on her screens nor installed
	Target string
	// Weather: Met.no for her place (services.weather; set by Direct): her weather card's meteogram (weather_series).
	// A deployment may give its own (her app: its place typed in her setup, set while she runs; Unset until then)
	Weather *weather.Source
	// Setup: the deployment's own steps in her guided setup, after her plugins' (her app's place for the weather:
	// PROTOTYPE s-5621d2ba, the maintainer, 2026-12-05: the app opens her own pages only, no start page before them)
	Setup []setup.Integration
}

// Named and Reader are the registry's (a plugin's backends are read by the same tools).
type (
	Named  = registry.Named
	Reader = registry.Reader
)

// App is Nina assembled: New opens her, Start sets her running, Dialogue is her voice.
type App struct {
	// readsMu guards voiceReads and pluginReads: a plugin's reads are added while she runs (addReads)
	readsMu sync.Mutex
	// pluginReads: her plugins' reads her voice has, those of her start and those added since (whose plugin each is)
	pluginReads []tasks.Tool
	// noDeeds: the gate's reads, to add a plugin's to (gate.go gateRead)
	noDeeds *noDeeds
	// voiceHave: every tool declared to her voice, at her start and since (addReads, addCards)
	voiceHave map[string]bool

	// voiceReads: her voice's plugin reads made at her start (pluginreads.go), for her store's wireReads
	voiceReads map[string]bool
	active     []registry.Active // her plugins with a Go part (the registry)
	c          Config
	b          Backends
	L          *nlog.Log
	K          *core.Core
	D          *dialogue.Dialogue
	gate       *dialoguegate.Gate
	programs   *programs          // what plays with its sound (program.go)
	personas   *personaHost       // who is here (personas.go)
	hooks      *pluginHooks       // what her plugins call back once she runs
	canMu      sync.Mutex         // canSaid's
	canSaid    string             // what her tasks can read and do, as last told her voice (tasksCan; reloadPlugins)
	chans      []registry.Channel // her plugins' messaging channels (the communication plugin's WhatsApp)
	// Setup: her guided setup (setup/): her keys, her Google account, her channels, from her settings
	Setup   *setup.Setup
	Market  *marketUI                          // the plugin marketplaces on her screens (nil: plugin_store none)
	narr    atomic.Pointer[narration.Narrator] // the narration, once started (its switch: the panel's action "narration")
	procs   *procs                             // her plugins' own processes (processes.go), started by Start
	coming  *comingAgenda                      // her Agenda's what's coming: her agenda as last read (coming.go)
	listed  []Plugin                           // her plugins, listed and installed (at her start)
	live    *livePlugins                       // her plugins as they are now (livereg.go)
	binding *binding                           // her premises (binding.go): nil premise-free
	// SetupOnly: she started without any Gemini key (keys.go): her panel and her guided setup only, the setup's
	// Google integration (else her Gemini key's) opened at her start; its Restart brings her up whole
	SetupOnly bool
	// VoiceOff: her tasks' Gemini key and no voice key (keys.go: her voice not wanted): whole, her microphone off
	VoiceOff bool
}

// LoadConfig reads nina.yaml into the persona's Config (yaml: its own sections; a deployment reads its own).
func LoadConfig(b []byte, c *Config) error { return yaml.Unmarshal(b, c) }

// Run is New, Start and her dialogue until ctx ends.
func Run(ctx context.Context, c Config, b Backends) error {
	a, err := New(ctx, c, b)
	if err != nil {
		return err
	}
	defer a.L.Close()
	if err := a.Start(ctx); err != nil {
		return err
	}
	a.L.Append(now(), "sys", "start", "", "", map[string]any{"code": code(), "replay": a.K.Report}, 1)
	derr := a.D.Run(ctx)
	if derr != nil {
		stdlog.Printf("the dialogue: %v", derr)
	}
	a.L.Append(now(), "sys", "stop", "", "", nil, 1)
	if derr != nil && ctx.Err() == nil { // not a stop: an error, so her service starts her again (a DNS blip at her
		return fmt.Errorf("the dialogue: %w", derr) // start, 2026-11-29 on Pascal, left her down: she exited 0)
	}
	return nil
}

// New opens her log, her core (the world rebuilt from the log), her tools and her dialogue.
func New(ctx context.Context, c Config, b Backends) (*App, error) {
	baseRoot := expand(c.Home.Root)
	listed, settings := pluginList(c)
	UseSignIn("google", GoogleSignIn(c)) // her Google sign-in, for a module that names it (signins.go: the token facility)
	disabled := disabledAtStart(c)
	goParts := map[string]bool{}                              // the plugins whose Go part her start wired (off: none)
	var taskEmit atomic.Pointer[func(string, map[string]any)] // her tasks' events to her stream, once the dialogue is made
	if c.Role != "" {
		stdlog.Printf("role: %s is no longer read: the plugins installed decide her rules (the widest image among them)", c.Role)
	}
	bound, bindErr := activeBinding(listed, disabled, stdlog.Printf)
	place, placeErr := premisesOf(bound) // who asks there and its day, from the plugin's own files
	if placeErr != nil {
		stdlog.Printf("premises: %v (her defaults apply: everybody the owner, nobody greeted, no quiet hours)", placeErr)
		place = Premises{}
	}
	if bindErr != nil {
		stdlog.Printf("premises: %v: premise-free until it is there", bindErr)
	}
	premisesIssue := ""
	var unusable map[string]bool  // images her start tried and could not take
	homeOff, issueOf := false, "" // no image taken: home controls off; issueOf: the plugin whose image was refused
	before := c                   // as her config says, for another image's try when this one cannot be taken
	if err := bound.selectComposition(ctx, &c); err != nil {
		problem := "missing or unreadable"
		if errors.Is(err, errUncertifiedImage) {
			problem = "uncertified"
		}
		stdlog.Printf("%s: %v", bound.Plugin, err) // why, for whoever updates its plugin (another ontology than hers: sameOntology)
		issueOf = bound.Plugin
		// one plugin left behind by an update never takes her rules down: the widest image that can be taken runs
		alt, set, skipped := fallbackBinding(ctx, before, listed, disabled, bound.Plugin)
		unusable = skipped
		if alt != nil {
			premisesIssue = fmt.Sprintf("The image %s brings is %s: she runs %s's in its place. Update or uninstall %s.", bound.Plugin, problem, alt.Plugin, bound.Plugin)
			stdlog.Print(premisesIssue)
			bound, c = alt, set
			if place, placeErr = premisesOf(bound); placeErr != nil {
				stdlog.Printf("premises: %v (her defaults apply: everybody the owner, nobody greeted, no quiet hours)", placeErr)
				place = Premises{}
			}
		} else {
			homeOff = true
			premisesIssue = fmt.Sprintf("The image %s brings is %s. Home controls are disabled.", bound.Plugin, problem)
			stdlog.Print(premisesIssue)
			c.Home.Root, c.Home.Map, c.Home.Discover, c.Home.Composed = baseRoot, "", false, false
			c.Home.Packages, c.MCP = nil, nil
			os.Unsetenv("METIS_HOME_MAP")
			b = Backends{Restart: b.Restart, Has: b.Has, Target: b.Target, Setup: b.Setup, Presence: b.Presence}
		}
	} else if bound != nil && bound.Composition != "" && bound.Map != "" && bound.Map != "discover" {
		if _, err := HomeMap(ctx, c, nil); err != nil {
			return nil, err
		}
	}
	root := expand(c.Home.Root)
	if err := os.MkdirAll(filepath.Dir(expand(c.Log)), 0o755); err != nil {
		return nil, err
	}
	if name, err := restoreAsked(expand(c.Log), time.Now()); err != nil { // a backup asked for from her settings
		stdlog.Printf("backup: restore: %v", err)
	} else if name != "" {
		stdlog.Printf("backup: her log restored from %s (the one replaced kept beside it)", name)
	}
	L, err := nlog.Open(expand(c.Log))
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*App, error) { L.Close(); return nil, err }
	if premisesIssue != "" {
		L.Append(now(), "sys", "premises_unavailable", issueOf, "", map[string]string{"reason": premisesIssue}, 1)
	}
	// her voice's config first: its key's file with her tasks' decides her setup mode (keys.go, PROTOTYPE s-5621d2ba)
	dcfg, err := dialogue.LoadConfig(expand(c.Dialogue))
	if err != nil {
		return fail(err)
	}
	if err := applyPanel(c.Panel, dcfg); err != nil { // an app's own socket and port, given at her start
		return fail(err)
	}
	voiceKey, tasksKey := dcfg.Key, tasksKeyFile(c, dcfg.Key) // as her config names them: where her setup writes them
	// her Gemini key, for a module that names the sign-in gemini (the camera's scene: a picture told in words): her
	// voice's key file, else her tasks' where they are on Google (geminiFile's choice, her setup's)
	gm := []string{c.Tasks.Model}
	for _, f := range c.Tasks.Fallback {
		gm = append(gm, f.Model)
	}
	UseSignIn("gemini", geminiSignIn{files: []string{geminiFile(c, voiceKey), geminiFile(c, "")}, models: slices.DeleteFunc(gm, func(m string) bool { return m == "" })})
	setupOnly, voiceOff := resolveGeminiKeys(&c, &dcfg.Key, liveVoice(dcfg.Models.Mind))
	if voiceOff {
		stdlog.Printf("no voice key (%s): her tasks' key alone, her voice off (her microphone off for this start)", voiceKey)
	}
	if setupOnly {
		setupOnlyConfig(&c)
		stdlog.Printf("setup mode: no Gemini key yet (%s, %s): her panel and her guided setup only, no voice, tasks or search until she restarts with her keys",
			firstOf(voiceKey, "no voice key file"), firstOf(tasksKey, "no tasks key file"))
	}
	// her plugins' Go parts (the registry, docs/design/registry.md): a plugin's part over the deployment's (Google's
	// agenda over Home Assistant's, as her services were), for the plugins the config lists or the person installed;
	// their config, where none is given, the deployment's old sections (services:, youtube:)
	runtimePlugins := listed // every installed plugin's: no place keeps one from starting, or a tool from her
	if homeOff {
		runtimePlugins = nil // an image that could not be taken: its providers are not started, their tools not shown
	}
	// her plugins' skills (for her task model) and the place (for both minds): charter.go taskSystem, skillsLine
	skills, skillNames, skillsErr := skillsOf(runtimePlugins, disabled)
	if skillsErr != nil {
		stdlog.Printf("skills: %v: her charters without them", skillsErr)
	}
	placeLine := ""
	if homeOff {
		placeLine = premisesIssue
	} else {
		placeLine = homeLine(MapPath(c))
	}
	active := activePlugins(runtimePlugins, disabled, L, stdlog.Printf) // off: its Go part not wired either
	for _, x := range active {
		goParts[x.Name()] = true
	}
	for i := range active {
		pluginEnv(&active[i].Env, c)
	}
	hooks := &pluginHooks{}
	hooks.give(active)
	var w registry.Wiring
	home := b // the deployment's own backends, before a plugin's are put over them
	b, w = wirePlugins(ctx, b, active, stdlog.Printf)
	if len(active) > 0 {
		stdlog.Printf("plugins: Go parts of %s", activeNames(active))
	}
	var a *App // her processes, once made: a provider's skills call them (skills.go)
	procsOf := func() *procs {
		if a == nil {
			return nil
		}
		return a.procs
	}
	// her agenda: a provider's, found at each use (liveAgenda), when nothing else has hers; else as at her start
	liveAg := liveAgenda(c, w, b.Agenda, procsOf)
	if liveAg != nil {
		w.Agenda, b.Agenda = liveAg, liveAg
		if w.Lists == nil {
			w.Lists = agendaLists{liveAg}
		}
	} else if pw := withProvidedAgenda(c, runtimePlugins, w, procsOf); pw.Agenda != w.Agenda {
		w, b.Agenda = pw, pw.Agenda // a provider's process: her agenda, as a linked plugin's was
	}
	if b, err = Direct(c, b, w); err != nil { // the plugins' lists and lines, the weather, over the deployment's
		return fail(err)
	}
	a = &App{c: c, b: b, L: L, active: active, hooks: hooks, chans: w.Channels, gate: newGate(c.Gate, L), binding: bound, SetupOnly: setupOnly, VoiceOff: voiceOff, voiceReads: map[string]bool{}}

	ents := b.AgendaHandles // the deployment's (its home's: Home Assistant's entities)
	switch {
	case len(c.Agenda) > 0:
		ents = c.Agenda
	case w.Agenda != nil && w.AgendaHandles != nil: // the plugin's agenda with its handles (Google's own lists)
		ents = w.AgendaHandles
		if home.Agenda != nil && b.Agenda != nil { // the household's shopping list stays the deployment's (services.go)
			ents, b.Agenda = keepShopping(ents, b.Agenda, home.Agenda, home.AgendaHandles)
			if m, ok := b.Reader.(*mixed); ok && home.Reader != nil {
				m.keep(home.Reader, ents["shopping"])
			}
		}
	}
	var ag *agenda.Host
	if b.Agenda != nil {
		ag = &agenda.Host{Entities: ents, Backend: b.Agenda}
		if liveAg != nil { // its handles: the provider's that runs now
			ag.EntitiesOf = liveAg.handles
		}
	}
	// her own player: the host's MPD, when her config names one, whatever plugin offers another (the user, 2026-12-06:
	// "music can play without Home Assistant": its plugin off, the radio stopped with it)
	if !homeOff && c.Music.MPD != "" {
		b.Music = &music.MPD{Addr: c.Music.MPD, Password: c.Music.MPDPassword}
	}
	var mu *music.Host
	if b.Music != nil {
		mu = &music.Host{Backend: b.Music}
		// stations in the place's languages first (2026-11-26)
		mu.Languages = c.Music.Languages
		mu.Directory = c.Music.Directory
		mu.KeepAfter, mu.SkipWithin = c.Music.KeepAfter, c.Music.SkipWithin
	}
	persona := ""
	nina, ninaErr := ninaOf(c.Persona) // Nina herself: her persona plugin (personas/nina), as every persona is
	if ninaErr == nil {
		persona = nina.CharacterMD
	} else if c.Persona != "" {
		stdlog.Printf("persona: %v", ninaErr)
	}
	cc := core.Config{Workspace: workspaceOf(c), Still: c.Screen.Still, Engage: c.Presence.Engage, ExplainConeOff: ConeOff(c), ExplainConeStop: c.Explain.Stop, Map: MapPath(c), Persona: persona, Agenda: ag, Music: mu, Hosts: b.Hosts, Publish: b.Publish, Log: L, Root: root, Metisc: expand(c.Home.Metisc), Packages: c.Home.Packages, Composed: c.Home.Composed, GlowRoom: c.Home.GlowRoom, NoHome: homeOff, PlanOff: c.Plan.Off, RouteIntents: c.Home.Route == "director", WorldBeat: c.Home.WorldBeat, Escalate: !homeOff && c.Tasks.Enabled && on(c.Tasks.Escalate),
		Device: b.Device, Carrier: b.Carrier, Discovered: homedomain.Discovering(b.Discovered), Domain: homedomain.Make, DomainParams: homedomain.Params(), Rediscover: b.Rediscover, Code: code(), CheckpointEvery: c.Home.CheckpointEvery, CallTimeout: c.Home.CallTimeout, RulesKeep: c.Rules.Keep, Spans: c.Rules.Spans,
		Levels: c.Levels, Ontology: expand(c.Home.Ontology), GreetAfter: place.GreetAfter, SmallTalkAfter: place.SmallTalkAfter, DeviceSalt: deviceSalt(filepath.Dir(expand(c.Log))), Quiet: func() bool { return place.quietAt(now()) }, Now: now, WakeName: strings.TrimSpace(dcfg.Dialog.Wake.Label)}
	dialogue.SetClock(voiceClock(c))       // the day her voice's turns carry: her clock's, as her core tells it
	if clock := clockOf(c); clock != nil { // a harness's simulated clock: her world's time is the desk's world's
		cc.Now = clock.unix
		stdlog.Printf("clock: simulated (-simulated-clock): the machine's until a world sets it; never a deployed start's")
	}
	if root != baseRoot {
		cc.Temperament = filepath.Join(baseRoot, "persona.yaml")
	}
	// what her plugins let her hold (held/): their adapters' watch: sections, read through the plugin's own tool
	cc.Holds = holdsOf(runtimePlugins, disabled, stdlog.Printf)
	// the deeds her plugins' tools are, for her planner's steps (read at each plan: a plugin may come or go)
	cc.StepTools = func() map[string][]string { return stepTools(runtimePlugins, disabled, b.Builtins) }
	// the supplies her plugins read the stock of (their adapters' stock:), read through the same call (core/stock.go)
	stocksOf(runtimePlugins, func(n string) bool { return disabled[n] }, stdlog.Printf) // what is not whole, said once
	cc.Stocks = func() []core.StockSpec {
		return stocksOf(runtimePlugins, func(n string) bool { return a.live != nil && a.live.isOff(n) || a.live == nil && disabled[n] }, nil)
	}
	// what her plugins say is planned (their adapters' coming:), read in the same look, first (core/coming.go)
	comingsOf(runtimePlugins, func(n string) bool { return disabled[n] }, stdlog.Printf) // what is not whole, said once
	cc.Comings = func() []core.ComingSpec {
		return comingsOf(runtimePlugins, func(n string) bool { return a.live != nil && a.live.isOff(n) || a.live == nil && disabled[n] }, nil)
	}
	cc.HoldRead = func(ctx context.Context, provider, tool string, args map[string]any) (json.RawMessage, error) {
		var raw json.RawMessage
		err := (&procSkill{name: provider, procs: func() *procs { return a.procs }}).call(ctx, tool, args, &raw)
		return raw, err
	}
	planned := false // her planner is here: its ways can be offered as a choice (core/ways.go)
	choiceLive := len(c.Home.ChoiceAddressees) > 0
	if !cc.NoHome && (choiceLive || len(c.Home.ChoiceShadowAddressees) > 0) {
		if !c.Home.Composed || a.gate == nil {
			return fail(fmt.Errorf("the choice port requires a composition and the dialogue gate"))
		}
		cc.ChoiceHooks = remedyChoices(append(slices.Clone(c.Home.ChoiceAddressees), c.Home.ChoiceShadowAddressees...))
	}

	if c.Tasks.Enabled {
		charter := taskCharter
		if c.Tasks.Charter != "" {
			if b, err := os.ReadFile(expand(c.Tasks.Charter)); err == nil {
				charter = string(b)
			}
		}
		charter = taskSystem(charter, placeLine, skills) // never her character: her voice says the answer (charter.go)
		var fbs []tasks.Fallback
		for _, f := range c.Tasks.Fallback {
			fbs = append(fbs, tasks.Fallback{Provider: f.Provider, Model: f.Model, KeyFile: expand(f.Key)})
		}
		cc.Tasks = &tasks.Config{Provider: c.Tasks.Provider, Model: c.Tasks.Model, KeyFile: c.Tasks.Key, System: charter, Fallbacks: fbs,
			MaxTurns: c.Tasks.MaxTurns, Timeout: c.Tasks.Timeout, Thinking: c.Tasks.Thinking, Trace: c.Tasks.Trace,
			Health: filepath.Join(filepath.Dir(expand(c.Log)), "task-models.json"), // her models' health and the ones found
			Mech:   tasks.Mechanisms{Transform: on(c.Tasks.Transform), Steer: on(c.Tasks.Steer), FollowUp: on(c.Tasks.FollowUp), Recall: on(c.Tasks.Recall), Account: on(c.Tasks.Account)},
			Strain: func(err error) { strainOf("mind", err) },
			Emit: func(kind string, data map[string]any) { // her stream, once it is there (the dialogue comes after)
				if f := taskEmit.Load(); f != nil {
					(*f)(kind, data)
				}
			}}
		if a.gate != nil {
			cc.Tasks.Gate = a.gate.TaskCall
			cc.TaskForce = a.gate.TaskFrom
		}
	}
	t0 := time.Now()
	k, err := core.Open(ctx, cc)
	if err != nil {
		return fail(err)
	}
	strainCore.Store(k)
	a.K = k
	hooks.useCore(k)        // her plugins' answers through her task runner
	k.Observed = b.Observed // the integrations' lines (at home: Home Assistant's weather, lists, calendars, timers, people, players)
	var reads []tasks.Tool
	if b.Reader != nil {
		reads = readTools(b.Reader)
	}
	if c.Search.Enabled { // web_search: Google Search grounding through Gemini Flash, the voice's and the tasks'
		key := ""
		if len(c.Search.Models) > 0 {
			k, err := tasks.Key("google", expand(c.Search.Key))
			if err != nil {
				return fail(fmt.Errorf("search: %w", err))
			}
			key = k
		}
		ws, err := websearch.New(ctx, c.Search.SearXNG, key, c.Search.Models, c.Search.Daily, L, now)
		if err != nil {
			return fail(fmt.Errorf("search: %w", err))
		}
		ws.Strain = func(err error) { strainOf("search", err) }
		ws.Engine = (&searchPlugin{procs: func() *procs { return a.procs }}).search // her search plugin, tried first: found at each call
		reads = append(reads, ws.Tool())
	}
	reads = append(reads, withMail(procsOf)...) // her mail skill (skills.go): whichever running plugin provides it
	reads = append(reads, withNews(procsOf)...) // her news skill: her voice's own read, as mail
	var stageLog func(string, map[string]any)   // her screens, once her voice is (the stage's "stage" events)
	yt := w.Videos                              // her screen's videos: a plugin's (Google's YouTube), nil: none
	if yt == nil {                              // a running plugin's that provides videos (procmedia.go): found at each call
		yt = &procMedia{liveSkill(procsOf, hasMedia("videos"))}
	}
	photosLive := b.Photos == nil
	if photosLive { // as videos; her add_photos offered to her voice only while one runs (liveOffer)
		b.Photos = &procMedia{liveSkill(procsOf, hasMedia("photos"))}
	}
	var pick *tasks.Tool
	var pickCancel func() bool
	if b.Photos != nil { // add_photos: the Picker's QR code on her screens, the picked photos into her album
		var pt tasks.Tool
		pt, pickCancel = pickTool(b.Photos, func(kind string, d map[string]any) {
			if stageLog != nil {
				stageLog(kind, d)
			}
		}, func(level, text string) { k.View.Say("photos", level, text, text) }) // its notes are worded for the person already
		pick = &pt
		reads = append(reads, pt)
	}
	reads = append(reads, tiedBuiltins(b.Tools, b.Builtins, k.JudgeDeedIn, stdlog.Printf, k.HoldDoubted)...) // a builtin's by its adapter
	news := &stageNews{voice: k.Voice}                                                                       // the person's ✕ on her stage, told to her voice (stagenews.go)
	reads = append(reads, stage.Tool(yt, b.Albums, func(d map[string]any) {
		news.shown(d)
		if stageLog != nil {
			stageLog("stage", d)
		}
	}))
	k.RoutineShows(reads) // what only shows something on her screens: a routine may hold it as a step (the forecast at seven)
	// memory and recall (core/memory.go): the world's taste and what was said and played, the voice's and the tasks'
	reads = append(reads, k.Recall(), k.SurprisedTool())
	if ct, ok := k.ConsiderTool(); ok { // the lift: what is said of the world, to her rules (core/loop.go)
		reads = append(reads, ct)
	}
	if pt, err := k.PlanTool(); err == nil { // her planner: the whole way ahead, a read (core/plan.go)
		planned = true
		reads = append(reads, pt)
	} else {
		stdlog.Printf("plan: no planner here (%v)", err)
	}
	reads = append(reads, k.HoldTools()...) // a thing the person settled on, held (held/; none when no plugin lets her)
	if k.Tasks != nil {
		reads = append(reads, k.ExplainTool()) // the voice's and the tasks' (the loop below)
	}
	if k.Tasks != nil {
		for _, t := range reads {
			k.Tasks.AddTool(t)
		}
		k.Tasks.AddTool(k.MemoryReadTool())
		// the deployment's tools for her tasks only (its home's: Home Assistant's, nina-ha-plugin hatools) and the raw
		// MCP servers' own (mcp.Raw). Each call is what no card covered: logged (stream mcp, uncovered) for the Metis
		// workspace and the SITL's coverage metric (the redesign's channel C, s-b478fe59)
		for _, t := range append(b.TaskTools, mcp.Raw(ctx, c.MCP, stdlog.Printf)...) {
			k.Tasks.AddTool(uncovered(L, t))
		}
	}
	if k.Home != nil {
		stdlog.Printf("the world rebuilt from snapshot %d (%s) and %d events (%d checkpoints checked, %d missed, genesis %v; %d pruned); %s backend, composed %v, tasks %v; %.2fs",
			k.Report.Snapshot, k.Report.Refused, k.Report.Events, k.Report.Checked, len(k.Report.Mismatch), k.Report.Genesis, k.Report.Pruned, k.Home.Backend(), c.Home.Composed,
			k.Tasks != nil, time.Since(t0).Seconds())
	}

	reads = append(reads, k.MemoryTool())
	// her plugins' reads (pluginreads.go): a tool a plugin marks read: true is her voice's own, with no task; given
	// her voice only (her tasks have the plugin's tools as they are)
	// and a plugin's voice deeds (voice: true): her voice's own, their deeds judged by her rules as her tasks' are
	deedOf := func(plugin, dir string, t tasks.Tool) []tasks.Tool {
		return tied(plugin, dir, []tasks.Tool{t}, k.JudgeDeedIn, nil, nil, stdlog.Printf, k.HoldDoubted)
	}
	pr := pluginReads(runtimePlugins, procsOf, toolNames(reads), deedOf)
	for _, t := range pr {
		a.voiceReads[t.Name] = true
	}
	reads = append(reads, pr...)
	reads = append(reads, contactsRead(procsOf)) // her contacts facility, a read of her voice's (offered while provided)

	// her voice: the dialogue, its preferences from the log, the core's tools (and delegate)
	// their cards: served at /plugins/<name>/, told in the settings event; as they are now (livereg.go)
	a.live = &livePlugins{web: filepath.Join(filepath.Dir(expand(c.Log)), "plugins-web"), disabled: disabled}
	plugins := a.live.show(listed, settings, stdlog.Printf)
	if err := servePlugins(dcfg.Plugins, a.live.web, workspaceOf(c), len(plugins) > 0); err != nil {
		return fail(err)
	}
	if len(plugins) > 0 {
		stdlog.Printf("plugins: cards of %s", pluginNames(plugins))
	}
	k.PluginsView = a.live.view
	k.AccountView = func() string { // her Google sign-in's account, as kept (setup's sign-in restarts her: read at each settings event)
		if t := GoogleSignIn(c).Token(); t != nil {
			return t.Account
		}
		return ""
	}
	var web struct {
		Addr string `yaml:"addr"`
	}
	if n, ok := dcfg.Plugins["web"]; ok {
		n.Decode(&web)
	}
	a.listed = runtimePlugins
	a.coming = newComingAgenda(agendaComing(func() *procs { return a.procs }, herClock(k))) // her Agenda's what's coming (coming.go)
	if b.AgendaFollow != nil {
		b.AgendaFollow(a.coming.refresh) // read with her agenda's lines, after any change to it
	}
	a.procs = &procs{logf: stdlog.Printf, panel: panelURL(web.Addr), data: filepath.Join(filepath.Dir(expand(c.Log)), "plugins-data"), clock: clockOf(c),
		tool:  func(t tasks.Tool) tasks.Tool { return uncovered(L, t) }, // each call: an action no card covered (as Home Assistant's MCP)
		judge: k.JudgeDeedIn, hold: k.HoldDoubted, agendaChanged: b.AgendaChanged,
		surprises: func() *explain.Workspace {
			if k.Explain == nil {
				return nil
			}
			return k.Explain.WS
		}, confirm: k.HoldForConfirmation, confirmFrom: k.ConfirmFromLater, turnOf: a.hooks.turnOf, which: k.OfferWhich, it: k.ItFor,
		cards:   &cardsHooks{open: k.OpenCards, answer: k.CardAnswerAs, tick: k.CardTickAs},
		ready:   k.StockReady, // a provider ready: its stock looked at (core/stock.go)
		observe: k.Observe, task: a.hooks.Task, event: a.hooks.Event, changed: k.WhatsAppChanged,
		whatsapp: func(w *remoteWhatsApp) { k.UseWhatsApp(w) }, world: k.World, taste: k.Taste,
		strain: func(err error) { strainOf("chat", err) }, health: k.PluginHealth}
	if k.Tasks != nil { // each task's tools as it starts: hers, and her plugins' ready now (plugin-lifecycle step 3)
		k.Tasks.SetCatalog(func(_ *tasks.Task, base []tasks.Tool) []tasks.Tool {
			base = append(base, k.PackageTools(core.FromTask)...) // installed plugins' own rules' cards (packages.go)
			every := func(string) bool { return true }
			return append(base, append(a.procs.toolsFor(every), a.procs.chatTools()...)...) // chat_read: her channels' (channels.go)
		})
	}
	a.loadPackages(runtimePlugins) // installed plugins' own rules, before her cards are made (packages.go)
	a.procs.adopt(b.homeProcs)     // her home's process, started before her (remotehome.go): its posts and tools hers now
	defaults := dcfg.Prefs
	L.Read(ctx, 0, func(e nlog.Event) error {
		p := defaults // the config's: a setting newer than the one saved keeps its default (the phone's noise
		// filter, 2026-11-30, read as off from settings saved before it existed)
		if e.Kind == "set" && json.Unmarshal(e.Data, &p) == nil {
			dcfg.Prefs = p
		}
		return nil
	}, "prefs")
	if setupOnly || voiceOff { // no voice key: her microphone off for this start (not saved: her next start has her own choice)
		dcfg.Prefs.Mic = false
	}
	can := tasksCan(runtimePlugins, disabled) // what her tasks can read and do through her plugins (delegate's words)
	stdlog.Printf("her tasks can: %s", firstOf(strings.Join(can, "; "), "nothing of her plugins'"))
	a.canMu.Lock()
	a.canSaid = strings.Join(can, "; ")
	a.canMu.Unlock()
	gated, nd := gateToolsLive(voiceTools(k, reads, c.Cards, can), a.gate, k, reads...)
	a.noDeeds = nd
	tools := withPersonWords(gated)
	// choose is live for her director's remedy choices where they are configured, and for her plan's ways wherever
	// she plans (no shadow trial running: a trial records answers and hands none over)
	choosing := a.gate != nil && (choiceLive || planned && len(c.Home.ChoiceShadowAddressees) == 0)
	if choosing { // the person here answers, in their role, as a spoken yes is taken (core Yes)
		a.gate.Here = func() (string, string) { r := k.AsksAs(); return r, r }
		// a card of several (choice-cards 7b): ticks by words, judged as an answer is; nothing answered until done
		a.gate.Several = k.CardSeveral
		a.gate.Tick = func(an metishome.ChoiceAnswer, on bool) (string, error) {
			if err := k.CardTick(an.Card, an.Generation, an.Option, on); err != nil {
				return "", err
			}
			return tickedWords(k.Ticked(an.Card, an.Generation)), nil
		}
		tools = addChoiceTool(tools, a.gate.Choose(func(an metishome.ChoiceAnswer) (string, error) {
			if strings.HasPrefix(an.Card, core.ConfirmCard) { // a held call's question: the person's own answer only
				return "", errConfirmNotYours
			}
			// an answer in words, her model's and judged by the gate: its card's view says "said" (core/cardview.go)
			return k.AnswerSaid(an, core.BySaid, func() (string, error) {
				if an.Card == core.WaysCard {
					return k.TakeWay(an)
				}
				if an.Card == core.WhichCard { // which one of a tool's several (core/which.go)
					return k.TakeWhich(an)
				}
				return "", k.Home.Choose(an)
			})
		}), true)
	} else if cc.ChoiceHooks != nil {
		tools = addChoiceTool(tools, a.gate.ShadowChoose(k.Home.ObserveChoice), false)
	}
	tools = withToolDiagnostics(tools, L, k.Cfg.Now)
	// a plugin's skills, declared to each voice session while it runs; its reads and its own rules' card while it is on
	isOff := func(n string) bool { return a.live != nil && a.live.isOff(n) || a.live == nil && disabled[n] }
	a.pluginReads = pr
	tools.Offer = bothOffer(liveOffer(procsOf, photosLive), pluginsOnNow(func() []tasks.Tool {
		a.readsMu.Lock()
		defer a.readsMu.Unlock()
		return a.pluginReads
	}, isOff, k.PackageOn))
	if a.gate != nil { // a question's call refused names her reads offered now (dialoguegate Gate.Reads)
		a.gate.Reads = readsOffered(reads, tools)
	}
	// her charter, once her voice's tools are known: it names only those (cardsHad; the user, 2026-12-14: "There is no
	// TV", and her voice called the TV's tool the charter named, given none)
	have := map[string]bool{}
	for name := range tools.Funcs {
		have[name] = true
	}
	a.readsMu.Lock()
	a.voiceHave = maps.Clone(have)
	a.readsMu.Unlock()
	var charterFor func(character, said string) (string, error) // her charter with another character block (personas.go)
	if nina != nil && c.Voice != "" {                           // the charter: Nina's character, then the voice's protocol, bound to her premises
		if bound != nil {
			if bound.Day != "" {
				stdlog.Printf("her rules: %s's image and day (the widest installed)", bound.Plugin)
			} else {
				stdlog.Printf("her rules: %s's image (the widest installed)", bound.Plugin)
			}
		} else {
			stdlog.Printf("her rules: her own image (no installed plugin brings one)")
		}
		// the place's rooms, from its map (one charter for every place, the user's 2026-11-29 discovery); of the
		// skills only their names: their text is her task model's (taskSystem)
		skills := skillsLine(skillNames)
		charterPath := bound.charterPath()
		charterFor = func(character, said string) (string, error) { // her defaults beside the voice's protocol (premises.md)
			return charterWith([]byte(character), said, filepath.Dir(expand(c.Voice)), expand(c.Voice), charterPath, skills, placeLine, have)
		}
		ch, err := charterFor(nina.CharacterMD, nina.Said)
		if err != nil {
			return fail(fmt.Errorf("her charter: %w", err))
		}
		path := filepath.Join(filepath.Dir(expand(c.Log)), "charter.md")
		if os.WriteFile(path, []byte(ch), 0o644) == nil {
			dcfg.Charter = path
		}
	}
	d, err := dialogue.New(ctx, dcfg, dialogue.NewEvents(io.Discard), tools)
	if err != nil {
		return fail(err)
	}
	a.D = d
	// her cards' views (core/cardview.go): every screen draws them in the conversation, and a screen starting gets
	// them again with it (/api/conversation), as asked, answered or gone; her own Calendar panel's week (panels.go
	// calendar_read): to the page that asked, drawn as it comes (an undeclared kind never reaches a page)
	d.DeclareKinds(map[string]dialogue.Kind{"card": {Shown: true, Convo: true}, "calendar": {Shown: true}, "surprises_page": {Shown: true},
		"task_tool": {Shown: true}}) // task_tool: each tool call of her tasks, live (tests see a plugin's own call)
	dl := d.Log
	taskEmit.Store(&dl)
	// no key yet: a line typed to her is answered with where her setup asks for it
	d.Unreachable = unreachableWords(voiceKey, func() *setup.Setup { return a.Setup })
	d.Asking = k.QuestionOpen // her open question holds her attention until it is answered or lapses
	if charterFor != nil {    // who can be here: Nina (#0) and the installed personas; who was here before her start
		premises := "" // which attire a persona wears unless chosen: work in an office, weekend at home
		if a.binding != nil {
			premises = a.binding.Premises
		}
		a.personas = startPersonas(nina, cc, k, d, L, listed, charterFor, filepath.Join(filepath.Dir(a.live.web), "personas-web"), premises)
		if k != nil {
			k.SetHere(a.personas.wakeWord) // the name of who is here, in her lines and her words' addresses
		}
		if a.procs != nil { // and in her chats: the name she answers as, the names that call her there
			ph := a.personas
			a.procs.setHere(func() (string, []string, []string) {
				b := ph.Active()
				if b == nil {
					return "", nil, nil
				}
				return b.Said, b.Names, ph.othersThan(b)
			})
		}
	}
	if choosing || cc.ChoiceHooks != nil {
		k.Cfg.OnChoiceCards = publishChoices(d, a.gate, choosing, k.CardSeveral)
	}
	d.SavePrefs = func(p dialogue.Prefs) error {
		_, err := L.Append(now(), "prefs", "set", "", "", p, 1)
		return err
	}
	k.SetVoice(d)
	// the radio's volume is the person's own, apart from her voice's (the user, 2026-12-06: "radio should be independent
	// from Nina voice because it's user preferences", her voice following the computer's own volume; the radio stops
	// while they talk, so it does not drown her): the one knob of 2026-11-25 (music.Link) is no longer set
	if k.Music != nil { // the radio stops while the person and she talk, and goes on when she sleeps (music/hush.go; the
		// maintainer, 2026-12-05: "when we detect the wake word, we just stop output sound from any source"); the core's
		// host, rebuilt from the log at start, not the one given to it
		d.OnHush(k.Music)
	}
	for _, hu := range b.Hush { // the home's other players (Home Assistant's hush_players)
		d.OnHush(hu)
	}
	// one sound at a time (program.go): the radio and her screens' videos; her voice in program audio while either is heard
	var videoTo func(bool)
	if k.Music != nil {
		videoTo = k.Music.Video
	}
	a.programs = newPrograms(videoTo, func(on bool) {
		arg := "off"
		if on {
			arg = "on"
		}
		if err := d.Do("program", arg); err != nil {
			stdlog.Printf("program audio: %v", err)
		}
	})
	if k.Music != nil {
		k.Music.OnAudible = a.programs.Radio
		k.Music.OnGone = func(url string) { go a.RadioStopped(url, false) }   // no station would play: her rules told it stopped
		k.Music.OnSilent = func(url string) { go a.RadioStopped(url, false) } // hers gone quiet: the next of its kind
		k.Music.OnStopped = func(url string) { go a.RadioQuiet(url) }         // the person's gone quiet: told, nothing in its place
		k.Music.OnWarn = func(st music.Station, why string) {                 // the person's station gave no sound: her screens and her voice
			d.Log("music_warning", map[string]any{"station": st.Name, "why": why})
			_ = d.Note("info", fmt.Sprintf("The radio: %q %s. Tell the person in a few words, and offer another station.", st.Name, music.PlainWhy(why)))
		}
		go k.Music.Watch(ctx, 4*time.Second) // the station still heard (her own player: MPD)
		k.Music.OnVideoOver = func() {       // a station chosen over a video: the person's latest choice, the video closed
			if stageLog != nil {
				stageLog("stage", map[string]any{"show": "close", "why": "music"})
			}
		}
	}
	go a.programs.Every(ctx.Done())
	a.Setup = newSetup(c, voiceKey, tasksKey, b, d, a, L)
	// her plugins' steps (her own Google card where google-services is hers: signin.go), then the deployment's own
	a.Setup.Only = a.SetupOnly // her screens open her setup's page at their start
	own := append(googleCard(c, a.listed, a.active), registry.SetupIntegrations(a.active)...)
	a.Setup.List = withIntegrations(a.Setup.List, append(own, b.Setup...))
	if premisesIssue != "" {
		a.Setup.List = append(a.Setup.List, setup.Integration{
			ID: "premises", Title: "Premises", Why: premisesIssue,
			Status: func(context.Context, *setup.Setup) setup.Result { return setup.Result{} },
		})
	}
	k.SetupView, a.Setup.Changed = a.Setup.View, k.SetupChanged    // each step and check: her screens told
	if a.Market = newMarket(c, a.Setup.Restart); a.Market != nil { // the plugin marketplaces (market.go): plugin_… actions
		a.Market.restarting = func() { // her voice, until her start a few seconds away: no deed, and none claimed
			if v := k.Voice(); v != nil {
				v.Context("restarting", restartingWords)
			}
		}
		a.Market.has = b.Has // what the deployment has, for the plugins' needs
		a.Market.st.Has = b.Has
		a.Market.st.Target = b.Target
		a.Market.st.Ontology = herOntology(baseRoot) // which of a plugin's listed versions fit her (market fit.go)
		a.Market.settings = a.live.settingsNow
		a.Market.choice = func() string { return premisesChoiceNow(c) }
		a.Market.readsNow = func() map[string]bool {
			a.readsMu.Lock()
			defer a.readsMu.Unlock()
			return maps.Clone(a.voiceReads)
		}
		// a plugin's reads her voice has not: given to it while she runs, from its next turn (fsttm-live AddTools: the
		// session replaced between turns, resumed), never by a start of hers (the user, 2026-12-20: "for Android build,
		// all plugins are restarting")
		a.Market.addReads = func(name string, proc Process) error {
			a.readsMu.Lock()
			var ts []tasks.Tool
			for _, t := range proc.Tools {
				if t.Name == "" || a.voiceReads[t.Name] || a.voiceHave[t.Name] {
					continue
				}
				if v := pluginVoiceTool(name, proc.dir, t, procsOf, deedOf); v != nil {
					ts = append(ts, *v)
				}
			}
			a.readsMu.Unlock()
			if len(ts) == 0 {
				return nil
			}
			add := withToolDiagnostics(withPersonWords(gateRead(readsTools(ts), a.gate, a.noDeeds, ts...)), L, k.Cfg.Now)
			if err := d.AddTools(add); err != nil {
				return err
			}
			a.readsMu.Lock()
			for _, t := range ts {
				a.voiceReads[t.Name] = true
				a.voiceHave[t.Name] = true
			}
			a.pluginReads = append(a.pluginReads, ts...)
			a.readsMu.Unlock()
			return nil
		}
		a.Market.goWired = func(n string) bool { return goParts[n] }
		a.Market.goLinked = func(n string) bool { return slices.Contains(registry.Names(), n) }
		a.Market.binder = func() (string, string, string) {
			now := ""
			if bound != nil {
				now = bound.Plugin
			}
			next, premises := nextBinding(c, unusable)
			return now, next, premises
		}
		a.Market.dir = func(name string) string { return a.listedPlugin(name).Path }
		a.Market.procs = func() *procs { return a.procs }
		a.Market.reload = a.reloadPlugins
		a.Market.rules = a.packageAgain // a plugin's own rules, installed or upgraded, loaded while she runs
		a.Market.disable, a.Market.enable, a.Market.off = a.DisablePlugin, a.EnablePlugin, a.live.isOff
		a.Market.test = func(ctx context.Context, name string) (string, error) {
			if addr := a.procs.addr(name); addr != "" { // a plugin's own process: its nina_plugin_test, with its settings as saved now
				return testProcess(ctx, name, "http://"+addr+"/mcp", listed)
			}
			if said, ok, err := testModule(ctx, name, a.listedPlugin(name).Path, savedConfig(name, listed)); ok {
				return said, err // a module not running (installed, her next start loads it): its own check
			}
			return testPlugin(ctx, c, listed, name)
		}
		if c.Home.Discover { // the home's candidates in her plugins' view (what she controls, read only)
			a.Market.discovery = filepath.Join(filepath.Dir(mapTarget(c)), "home.discovery.json")
		}
		k.MarketView, a.Market.Changed = a.Market.View, k.MarketChanged
		go func() { a.Market.seed(c.PluginMarkets); a.Market.follow() }() // then her plugins follow her (market.go follow)
	}
	if backupKeep(c) > 0 {
		logPath := expand(c.Log)
		k.BackupsView = func() any { return listBackups(logPath) }
	}
	d.OnAction = func(action, arg string) (bool, error) { // her settings from her screens: name, persona, temperament
		if ok, err := a.procs.Action(action, arg); ok { // her plugins' own processes (processes.go): their calls to her
			return true, err
		}
		if ok, err := notesAction(k.Log, k.Cfg.Now, a.procs.event, action, arg); ok { // her Keep panel (panels.go): her memory's notes
			return true, err
		}
		if action == "task" && c.Tasks.Typed { // a typed goal to her task runner (tasks.typed: a harness's)
			if k.Tasks == nil {
				return true, errors.New("task: no task runner (her config's tasks:)")
			}
			goal := strings.TrimSpace(arg)
			if goal == "" {
				return true, errors.New("task: a goal")
			}
			t := k.Tasks.Delegate(goal, tasks.Quiet)
			d.Log("typed_task", map[string]any{"task": t.ID, "goal": goal})
			return true, nil
		}
		if action == "gesture" { // a touch on a thing on one of her cards (gesture.go; core/attention.go)
			return true, a.gesture(arg)
		}
		if action == "choice_answer" { // a tap on any of her cards (core/cardview.go): no words, the card's own option
			// (a guest's session cannot ask it: the panel lets a guest only the actions its grant names, type and wake
			// by default; the controller, 2026-12-18: no card answers from guests)
			var t struct{ Card, Generation, Option string }
			if err := json.Unmarshal([]byte(arg), &t); err != nil {
				return true, fmt.Errorf("choice_answer: {card, generation, option}: %v", err)
			}
			res, err := k.CardAnswer(t.Card, t.Generation, t.Option)
			if err == nil && strings.TrimSpace(res) != "" && k.View != nil {
				k.View.Say("card", "info", res, chosenForThem(res)) // what came of it: the call made again, the way's steps
			}
			return true, err
		}
		if action == "choice_tick" { // a tap ticking or unticking an option of a card of several (choice-cards 7b)
			var t struct {
				Card, Generation, Option string
				On                       bool
			}
			if err := json.Unmarshal([]byte(arg), &t); err != nil {
				return true, fmt.Errorf("choice_tick: {card, generation, option, on}: %v", err)
			}
			return true, k.CardTick(t.Card, t.Generation, t.Option, t.On)
		}
		if action == "confirm_answer" { // the older screens' tap on a held call's question: as choice_answer
			var t struct{ Card, Choice string }
			if err := json.Unmarshal([]byte(arg), &t); err != nil {
				return true, fmt.Errorf("confirm_answer: {card, choice}: %v", err)
			}
			_, err := k.CardAnswer(t.Card, strings.TrimPrefix(t.Card, core.ConfirmCard), t.Choice)
			return true, err
		}
		if action == "presence" { // a radar's reading, posted to her panel (fsttm-live cmd/radar -nina)
			if c.Radar != nil && !*c.Radar {
				return true, nil // her speakers are not where the radar is
			}
			var p struct {
				Present, Near bool
				InReach       bool    `json:"in_reach"`
				Distance      float64 `json:"distance"`
				Trend         string  `json:"trend"`
			}
			if err := json.Unmarshal([]byte(arg), &p); err != nil {
				return true, fmt.Errorf("presence: %v (JSON: present, near, in_reach, distance, trend)", err)
			}
			k.Presence(core.Presence{Present: p.Present, Near: p.Near, InReach: p.InReach, Distance: p.Distance, Trend: p.Trend})
			return true, nil
		}
		if action == "dnd" { // do-not-disturb from her settings card or the person's phone (core/quiet.go): "on" or
			// "off", optionally "on phone" (where it was set; the card's by default)
			v, ref, _ := strings.Cut(strings.TrimSpace(arg), " ")
			if v != "on" && v != "off" {
				return true, fmt.Errorf("dnd: on or off, not %q", arg)
			}
			if ref == "" {
				ref = "settings"
			}
			return true, k.DNDFrom(v == "on", ref) // with her settings' times of day: core/dnd.go
		}
		if action == "seen" { // a scanner's report of the devices around (core/seen.go): a JSON list of
			// {address, rssi, via}. Addresses are hashed at once; a device nobody linked stays in memory, unlogged
			var report []core.Sighting
			if err := json.Unmarshal([]byte(arg), &report); err != nil {
				return true, fmt.Errorf("seen: %v (JSON: [{address, rssi, via}])", err)
			}
			k.Seen(report)
			return true, nil
		}
		if action == "narration" { // its switch and where it runs (narration/where.go)
			n := a.narr.Load()
			if n == nil {
				return true, errors.New("narration: not on this device (narration.enabled in her config)")
			}
			return true, n.Action(arg)
		}
		if ok, err := a.Setup.Action(action, arg); ok { // her guided setup's (setup_…)
			return true, err
		}
		if ok, err := a.Market.Action(action, arg); ok { // the plugin marketplaces' (plugin_…)
			return true, err
		}
		if ok, err := ownRestart(a.Market, a.Setup.Restart, action, arg); ok { // her own restart, with no market
			return true, err
		}
		if action == "routine" { // her Routines card's switch and its remove: "on|off|forget <id>", the person's own hand
			o, err := k.RoutineButton(arg)
			if o.Status != "" {
				d.Log("routine_button", map[string]any{"arg": arg, "status": o.Status, "text": o.Text})
			}
			return true, err
		}
		if k.Home == nil && (action == "music" || action == "music_play") {
			return true, errors.New(premisesIssue)
		}
		if (action == "music" || action == "music_play") && k.Music != nil && !k.Music.HasPlayer() {
			return true, errors.New(music.NoPlayer)
		}
		if action == "music" { // her Music card's buttons (off Home Assistant): her music rules' own verbs, nothing else
			verb := strings.ToUpper(strings.TrimSpace(arg))
			switch verb { // her Radio card's ⏭ ⏮ 🔇: the host, directly (no voice, no reply), as a car radio's buttons
			case "NEXT", "PREV", "MUTE", "UNMUTE", "LOUDER", "QUIETER":
				if k.Music == nil {
					return true, errors.New("music: no music here")
				}
				var err error
				switch verb {
				case "NEXT":
					err = k.Music.Next()
				case "PREV":
					err = k.Music.Prev()
				case "LOUDER", "QUIETER": // + and -: the radio's own volume, whoever started the station (her rules step it
					// only while the music is theirs: a station picked on the card left them idle, and the buttons dead)
					k.Music.Step(verb == "LOUDER")
				default:
					k.Music.Mute(verb == "MUTE")
				}
				f := map[string]any{"intent": verb, "status": "done"}
				if err != nil {
					f["status"], f["text"] = "error", err.Error()
				}
				d.Log("music_button", f)
				return true, err
			}
			switch verb {
			case "SOMETHING", "AGAIN", "STOP":
			default:
				return true, fmt.Errorf("music: %q is not one of something, again, next, stop, louder, quieter", arg)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			o := k.Home.Call(metishome.WithRole(ctx, core.FromPanel), "home_music", map[string]any{"intent": verb})
			d.Log("music_button", map[string]any{"intent": verb, "status": o.Status, "text": o.Text}) // her screens: what it did
			return true, cardOutcome(o)
		}
		// playPicked: a station picked on her card (its tile, a search's result), through her music rules as a play
		// said (one path for deeds: her world knows it plays, and ⏸ stops it); id "": by its name alone
		playPicked := func(id, name string) error {
			if k.Home == nil || k.Music == nil { // no rules to play it through (no premises), or no radio here
				return errors.New(firstOf(premisesIssue, "music: no music here"))
			}
			if !k.Music.HasPlayer() {
				return errors.New(music.NoPlayer)
			}
			if id != "" {
				n, err := k.Music.Picked(id)
				if err != nil {
					return err
				}
				name = n
			} else {
				k.Music.Named(name) // a station's name: looked up by it, the person's pick
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			o := k.Home.Call(metishome.WithRole(ctx, core.FromPanel), "home_music", map[string]any{"intent": "PLAY", "genre": name, "words": name})
			d.Log("music_button", map[string]any{"intent": "PLAY", "station": name, "id": id, "status": o.Status, "text": o.Text})
			return cardOutcome(o)
		}
		if action == "music_search" || action == "music_play_id" { // her Radio card's search, and a station by its id
			if k.Music == nil {
				return true, errors.New("music: no music here")
			}
			if action == "music_play_id" {
				return true, playPicked(strings.TrimSpace(arg), "")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			found, err := k.Music.Find(ctx, arg) // "" clears it: her favourites and top stations again
			f := map[string]any{"intent": "SEARCH", "words": strings.TrimSpace(arg), "found": len(found), "status": "done"}
			if err != nil {
				f["status"], f["text"] = "error", err.Error()
			}
			d.Log("music_button", f)
			if err == nil && len(found) == 1 { // one: it plays, through her rules
				err = playPicked(found[0].ID(), "")
			}
			return true, err
		}
		if ok, err := a.personas.Action(action, arg); ok { // who is here, each one's voice and temperament (personas.go)
			return true, err
		}
		if action == "music_fav" { // her Radio card's ⭐: "on NAME" / "off NAME" (NAME "": the station playing), kept for good
			if k.Music == nil {
				return true, errors.New("music: no music here")
			}
			on, name, _ := strings.Cut(strings.TrimSpace(arg), " ")
			if on != "on" && on != "off" {
				return true, fmt.Errorf("music_fav: %q is not on NAME or off NAME", arg)
			}
			err := k.Music.Fav(name, on == "on")
			d.Log("music_button", map[string]any{"intent": "FAV", "on": on == "on", "station": name, "status": map[bool]string{true: "error", false: "done"}[err != nil]})
			return true, err
		}
		if action == "music_play" { // her Radio card's tile: that station, through her music rules as if its name were said
			name := strings.TrimSpace(arg)
			if name == "" {
				return true, fmt.Errorf("music_play: which station")
			}
			return true, playPicked("", name)
		}

		if action == "weather_series" { // her weather card's meteogram: the hourly forecast as an event (not in the log)
			if b.Weather == nil {
				return true, fmt.Errorf("weather: no place for the forecast (services.weather: lat, lon in her config)")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			hs, err := b.Weather.Series(ctx)
			if err != nil {
				return true, err
			}
			lat, lon, _ := b.Weather.At()
			d.Log("weather_series", map[string]any{"hours": hs, "lat": lat, "lon": lon, "source": weatherSource(b.Weather)})
			return true, nil
		}
		if action == "backup_now" || action == "backup_restore" { // her settings' backups card
			if c.Backups.Keep < 0 {
				return true, errors.New("backup: off in her config (backups.keep)")
			}
			if action == "backup_restore" {
				if err := askRestore(expand(c.Log), strings.TrimSpace(arg)); err != nil {
					return true, err
				}
				d.Log("backup", map[string]any{"restore_next_start": strings.TrimSpace(arg)})
				k.BackupsChanged()
				return true, nil
			}
			bk, err := backupNow(L, expand(c.Log), backupKeep(c), time.Now())
			d.Log("backup", map[string]any{"name": bk.Name, "size": bk.Size, "err": errString(err)})
			k.BackupsChanged()
			return true, err
		}
		if action == "stage_closed" { // a screen's stage closed by the person's ✕ (its arg: videos, photos, weather): her voice told
			news.closedByPerson(arg)
			if stageLog != nil {
				stageLog("stage_closed", map[string]any{"what": arg})
			}
			return true, nil
		}
		if action == "stage_audio" { // a screen's stage: a video playing with its sound, or not ("SCREEN on|off")
			return true, a.programs.Action(arg)
		}
		if action == "album_photos" { // her screens' slideshow: the album's photos (its arg; "" her gallery) as the event album_photos
			// (the user, 2026-12-07: the gallery showed her 26 scenes: this action was lost when Google became a plugin)
			lib, ok := b.Photos.(interface {
				AlbumPhotos(context.Context, string) (string, []string, error)
			})
			if !ok {
				return true, fmt.Errorf("photos: no album here (services.photos: google)")
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				t, urls, err := lib.AlbumPhotos(ctx, arg)
				ev := map[string]any{"album": t, "asked": arg}
				if err != nil {
					ev["error"] = err.Error()
				} else {
					ev["photos"] = urls
				}
				if stageLog != nil {
					stageLog("album_photos", ev)
				}
			}()
			return true, nil
		}
		if action == "pick_photos_cancel" { // her screen's × on the picker's QR code
			if pickCancel == nil || !pickCancel() {
				if stageLog != nil { // none waiting here: her screens close it all the same
					stageLog("photos_pick", map[string]any{"state": "cancelled"})
				}
			}
			return true, nil
		}
		if action == "pick_photos" { // a button's add_photos (its arg: the album; "" Nina's gallery)
			if pick == nil {
				return true, fmt.Errorf("photos: not enabled in her config (services.photos: google)")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if st, text := pick.Call(ctx, map[string]any{"album": arg}); st == "error" {
				return true, errors.New(text)
			}
			return true, nil
		}
		return a.personas.around(func() (bool, error) { return k.Action(action, arg) }) // her look on Who is here today too
	}
	stageLog = func(kind string, data map[string]any) { d.Log(kind, data) }
	return a, nil
}

// Start sets her running: her channels (WhatsApp), the radar, the dialogue's log and plugins, the house's states into
// her world, her beat.
func (a *App) Start(ctx context.Context) error {
	c, b, k, d, L := a.c, a.b, a.K, a.D, a.L
	if a.procs != nil {
		var on []Plugin // her plugins' own processes (processes.go), those turned off not started
		for _, p := range a.listed {
			if !a.live.isOff(p.Name) {
				on = append(on, p)
			}
		}
		a.procs.start(ctx, on)
	}
	if b.Presence != nil && (c.Radar == nil || *c.Radar) { // the radar's distance aims her voice (radar: false where her speakers are not where it is)
		go b.Presence(ctx, k.Presence)
	}
	a.hooks.setEvent(func(kind string, data map[string]any) { d.Log(kind, data) }) // her screens hear her channels now
	// the questions she asks before a held call: a card on every screen (yes, no, always), its tap a person's answer
	k.Cfg.OnConfirmCards = func(cards []metishome.ChoiceCard) { d.Log("confirm", map[string]any{"cards": cards}) }
	// which one and her plan's ways on her screens: a touch answers them (choice_answer)
	k.Cfg.OnScreenChoices = func(cards []metishome.ChoiceCard) { d.Log("choices", map[string]any{"cards": cards}) }
	k.Cfg.OnCard = func(v core.CardView) { d.Log("card", map[string]any{"card": v}) }  // every screen's chat card (core/cardview.go)
	k.Cfg.AttendWeights = func() map[string]float64 { return a.procs.AttendWeights() } // w_attend: her plugins' weights
	k.Cfg.ReadItem = a.readItem                                                        // what a person touches on her cards, read again by its id (gesture.go)
	k.Cfg.Heed = func() { _ = d.Do("wake", "") }                                       // a touch opens her ear, before it is told of (gesture.go)
	for _, ch := range a.chans {
		if w, ok := ch.(core.WhatsAppShows); ok {
			k.UseWhatsApp(w) // her settings' groups on her screen
		}
		ch.Start(ctx) // it connects in the background
	}
	// a person's turn (said or typed at any of her devices) may answer a question she asked before a held call
	var claim *claims // her reply after a refused deed, read for a claim that it was done (claims.go)
	if k.Tasks != nil {
		claim = &claims{ask: k.Tasks.Ask, note: d.Note, log: func(words, said, what string) {
			L.Append(now(), "gate", "claim", "", "", map[string]any{"turn": words, "said": said, "claim": what}, 1)
		}}
	}
	var toolCard func(string) map[string]any // a plugin tool's card over her face (guests.Maker.Plugin)
	if a.live != nil {
		toolCard = a.live.toolCard
	}
	go logDialogue(ctx, d, L, k.Floor, k.Woke, a.gate, claim, toolCard, func(words string, taken func()) (bool, string) {
		return k.ConfirmSaysTaken(core.ViaRoom, words, taken)
	})
	if keep := backupKeep(c); keep > 0 { // her memory copied each day
		go runBackups(ctx, L, expand(c.Log), keep, func(bk Backup, err error) {
			if err != nil {
				stdlog.Printf("backup: %v", err)
			}
			d.Log("backup", map[string]any{"name": bk.Name, "size": bk.Size, "err": errString(err)})
			k.BackupsChanged()
		})
	}
	go func() { // what this machine has: each integration checked
		a.Setup.Refresh(ctx)
		if a.SetupOnly { // her setup mode: the guide that gives her keys, opened (and said) at once
			if _, err := a.Setup.Action("setup_add", a.Setup.KeysGuide()); err != nil {
				stdlog.Printf("setup mode: %v", err)
			}
		}
		k.SetupChanged()
	}()
	if err := d.StartPlugins(ctx); err != nil {
		return err
	}
	if a.personas != nil { // who can be here, again now her panel listens (its sticky event: her Settings at load)
		a.personas.publish()
		time.AfterFunc(3*time.Second, a.personas.publish)
	}
	a.procs.screens() // her channels' shown chats, again now her panel listens (told at their attach, before it did)
	time.AfterFunc(3*time.Second, a.procs.screens)
	var v *view
	if k.World != nil { // her world's clock: a provider's settles, or her own second where none settles it (ownsecond.go)
		own := newOwnSecond(k.Cfg.Now)
		if b.Watch != nil {
			v = newView(d.Log)
			v.items = b.ViewItems
			go b.Watch(ctx, own.wrap(k.World.Apply), func(key, text string) { k.Observe(key, text); v.set(key, text) })
		}
		go own.run(ctx, k.World.Apply)
	}
	if k.Timers != nil { // her timers on her screens, a list (the Timers card): hers, with or without a home integration
		// (the user, 2026-12-06: Home Assistant's plugin off, its watch gone, and the card said "none running" over a timer)
		if v == nil {
			v = newView(d.Log)
		}
		go v.watchTimers(ctx, k.Timers.Items)
	}
	if k.Routines != nil && b.Weather != nil { // the sun's hours at her place (the weather's): a routine "at sunset"
		w := b.Weather // its place now (the app's may change while she runs)
		k.Routines.Sun = func(after float64, what string) (float64, bool) {
			lat, lon, ok := w.At()
			if !ok {
				return 0, false
			}
			return sun.Next(lat, lon, after, what)
		}
	}
	if k.Routines != nil { // her routines on her screens, a list with its switches (the Routines card)
		if v == nil {
			v = newView(d.Log)
		}
		go v.watchRoutines(ctx, k.Routines.Items)
	}
	{ // her Agenda: what's coming, one list by time (coming.go)
		if v == nil {
			v = newView(d.Log)
		}
		ts, rs := herComing(k)
		go v.watchComing(ctx, a.coming, ts, rs, herClock(k))
	}
	if k.Music != nil { // her Radio card's lines, with or without a home integration (her own player: MPD)
		if v == nil {
			v = newView(d.Log)
		}
		go v.watchStations(ctx, func() []music.Listed { return k.Music.Stations(12) }) // its tiles
		go v.watchRadio(ctx, k.Music.Radio)                                            // what plays, its warning
	}
	if k.World != nil { // her rooms on her screens, a row a room (her Sensors card): whichever plugin provides the devices
		if v == nil {
			v = newView(d.Log)
		}
		w := homeOf(k.World)
		go v.watchRooms(ctx, func() []sensorRoom {
			path := os.Getenv("METIS_HOME_MAP")
			if path == "" { // no home map (a deployment with no home): no rooms
				return nil
			}
			rs, err := homeRooms(w, path)
			if err != nil {
				return nil
			}
			return sensorRooms(rs)
		})
	}
	if v != nil && a.procs != nil { // her plugins' lines on her screens too (her calendar's: the Agenda card)
		a.procs.toScreens(v.set)
	}
	if c.Narration.Enabled && k.Explain != nil && k.Explain.Rules != nil {
		nc := c.Narration
		if nc.File == "" {
			nc.File = filepath.Join(filepath.Dir(expand(c.Log)), "narration.jsonl")
		}
		var doms []string
		if es, err := os.ReadDir(filepath.Join(expand(c.Home.Root), "domains")); err == nil {
			for _, e := range es {
				if e.IsDir() && k.Explain.Rules(e.Name()) != "" {
					doms = append(doms, e.Name())
				}
			}
		}
		if nc.Key == "" { // OpenRouter's key: her tasks' when one of their models is OpenRouter's
			if c.Tasks.Provider == "openrouter" {
				nc.Key = expand(c.Tasks.Key)
			}
			for _, f := range c.Tasks.Fallback {
				if nc.Key == "" && f.Provider == "openrouter" {
					nc.Key = expand(f.Key)
				}
			}
		}
		n := &narration.Narrator{Log: L, Rules: k.Explain.Rules, Domains: doms, Emit: d.Log, Cfg: nc}
		a.narr.Store(n)
		k.Readings = func() []core.Reading { // "why?" from what she told already
			var rs []core.Reading
			for _, t := range n.History() {
				if t.Err == "" {
					var rules []string
					for _, r := range t.Rules {
						name, _, _ := strings.Cut(r.Name, "[")
						rules = append(rules, name)
					}
					rs = append(rs, core.Reading{Text: t.Text, SeqFrom: t.SeqFrom, SeqTo: t.SeqTo, Rules: rules})
				}
			}
			return rs
		}
		go n.Run(ctx)
	}
	go k.Run(ctx, c.Home.Beat)
	return nil
}

// answerLine: her voice's live context for a turn that answered her question (became: what became of it); "" for
// a turn that answered nothing.
func answerLine(answered bool, became string) string {
	if !answered || strings.TrimSpace(became) == "" {
		return ""
	}
	return "The person's words just now answered your question: " + became + " Say that in a few words; call nothing for it."
}

// restartingWords: her voice's live context while she is about to start again (marketUI restartSoon).
const restartingWords = "You start again in a few seconds, to take a new skill: until then do nothing the person asks, and " +
	"never say anything is done, set, added, sent or turned on. Say you will do it in a moment, once you are back."

// readsOffered: the names of her voice's reads (Bound: they change nothing) that it declares, each while it is
// offered (tools.Offer: news, mail, contacts only while a plugin provides them), in the reads' order.
func readsOffered(reads []tasks.Tool, tools dialogue.Tools) func() []string {
	return func() []string {
		var out []string
		for _, t := range reads {
			if t.Bound && tools.Funcs[t.Name] != nil && (tools.Offer == nil || tools.Offer(t.Name)) {
				out = append(out, t.Name)
			}
		}
		return out
	}
}

// readTools read the lists, the calendars and the weather for the voice and the tasks (whatever
// keeps each: Home Assistant's integrations, Google's APIs). Reading only: what changes them is a
// Metis package's command, like the home's.
func readTools(o Reader) []tasks.Tool {
	obj := func(props map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": props}
	}
	ts := []tasks.Tool{
		{Name: "lists", Domain: "lists", Description: "Read the person's to-do and shopping lists: their open items (whatever keeps them: Google Tasks, Home Assistant). For \"what's on my list\"; adding or removing is home_agenda's.",
			Parameters: obj(map[string]any{"list": map[string]any{"type": "string", "description": "a list's name; empty: every list"}}),
			Call: func(ctx context.Context, a map[string]any) (string, string) {
				want, _ := a["list"].(string)
				var out []string
				for _, l := range o.Lists() {
					n := l.Name
					if want != "" && !strings.Contains(strings.ToLower(n+" "+l.ID), strings.ToLower(want)) {
						continue
					}
					items, err := o.Items(ctx, l.ID, "needs_action")
					if err != nil {
						nlog.ReportDiagnostic(ctx, "reader", "lists", err.Error())
						return "error", "I couldn't read the list service."
					}
					if len(items) == 0 {
						out = append(out, n+": empty")
					} else {
						out = append(out, n+": "+strings.Join(items, ", "))
					}
				}
				if len(out) == 0 {
					return "done", "no such list"
				}
				return "done", strings.Join(out, "\n")
			}},
		{Name: "calendar", Domain: "calendar", Description: "Read the calendars' coming events (whatever keeps them: Google Calendar, Home Assistant).",
			Parameters: obj(map[string]any{"days": map[string]any{"type": "number", "description": "how many days ahead (default 7)"}}),
			Call: func(ctx context.Context, a map[string]any) (string, string) {
				days, _ := a["days"].(float64)
				if days <= 0 {
					days = 7
				}
				var out []string
				for _, cal := range o.Calendars() {
					evs, err := o.Events(ctx, cal.ID, time.Duration(days*24)*time.Hour, 20)
					if err != nil {
						nlog.ReportDiagnostic(ctx, "reader", "calendar", err.Error())
						return "error", "I couldn't read the calendar service."
					}
					n := cal.Name
					if len(evs) == 0 {
						out = append(out, n+": nothing")
					} else {
						out = append(out, n+": "+strings.Join(evs, "; "))
					}
				}
				if len(out) == 0 {
					return "done", "no calendar is connected yet"
				}
				return "done", strings.Join(out, "\n")
			}},
		{Name: "weather", Domain: "weather", Description: "The weather forecast: the next days, or the next hours.",
			Parameters: obj(map[string]any{"hourly": map[string]any{"type": "boolean", "description": "the next hours instead of the next days"}}),
			Call: func(ctx context.Context, a map[string]any) (string, string) {
				kind, n := "daily", 5
				if h, _ := a["hourly"].(bool); h {
					kind, n = "hourly", 12
				}
				var out []string
				for _, w := range o.Weathers() {
					f, err := o.Forecast(ctx, w.ID, kind, n)
					if err != nil {
						nlog.ReportDiagnostic(ctx, "reader", "weather", err.Error())
						return "error", "I couldn't get the weather forecast."
					}
					out = append(out, f)
				}
				if len(out) == 0 {
					return "done", "no weather integration"
				}
				return "done", strings.Join(out, "\n")
			}},
	}
	for i := range ts { // they only read: Bound (her tasks that only read have them; a refused question names them)
		ts[i].Bound = true
	}
	return ts
}

// voiceTools are Gemini Live's: the home's cards, the read tools and, with tasks, delegate.
func voiceTools(k *core.Core, reads []tasks.Tool, cards string, can []string) dialogue.Tools {
	return escalateCan(voiceToolsOf(k, newsToTasks(reads, can), cards, can), can, hasNews(reads), boundNames(reads)...)
}

// boundNames: the names of the tools that only read (Bound), in order.
func boundNames(ts []tasks.Tool) []string {
	var out []string
	for _, t := range ts {
		if t.Bound {
			out = append(out, t.Name)
		}
	}
	return out
}

// readsFirstWords: escalate's words for her own reads (G5, Pocket 184: "what's in the news today?" was handed to
// escalate as a question, refused, and her news read was never called, though declared and named in the refusal).
func readsFirstWords(reads []string) string {
	if len(reads) == 0 {
		return ""
	}
	return " Never hand over a question one of your own reads answers (they change nothing: " + strings.Join(reads, ", ") +
		"): call that read yourself. Hand over only what takes several steps, or what none of your tools reads."
}

// escalateCan: the escalate card, where it takes delegate's place, hands her tasks a goal: its words say what they can
// read and do, as delegate's do (tasksCanWords).
func escalateCan(t dialogue.Tools, can []string, news bool, reads ...string) dialogue.Tools {
	if w := readsFirstWords(reads) + tasksCanWordsOf(can, news); w != "" {
		for _, g := range t.Decls {
			for _, d := range g.FunctionDeclarations {
				if d.Name == "home_escalate" {
					d.Description += w
				}
			}
		}
	}
	return t
}

func voiceToolsOf(k *core.Core, reads []tasks.Tool, cards string, can []string) dialogue.Tools {
	var del *genai.FunctionDeclaration
	var delFn dialogue.ToolFunc
	if k.Tasks != nil && !k.Cfg.Escalate { // with tasks.escalate, the escalate card instead
		del = &genai.FunctionDeclaration{Name: "delegate", Description: delegateWordsOf(can, hasNews(reads)),
			ParametersJsonSchema: map[string]any{"type": "object", "properties": map[string]any{
				"goal": map[string]any{"type": "string", "description": "the goal, in the person's terms, complete"}},
				"required": []any{"goal"}}}
		delFn = func(ctx context.Context, args map[string]any) map[string]any {
			goal, _ := args["goal"].(string)
			if strings.TrimSpace(goal) == "" {
				return map[string]any{"status": "error", "text": "a goal is needed"}
			}
			t := k.Tasks.DelegateContext(ctx, goal, "important")
			return map[string]any{"status": "accepted", "task": t.ID, "text": "I'm on it; the result will come as a note."}
		}
	}
	if cards == "two" && !k.Cfg.NoHome { // the redesign's step 5 (cards.go)
		return twoCards(k, reads, del, delFn)
	}
	var decls []*genai.FunctionDeclaration
	funcs := map[string]dialogue.ToolFunc{}
	home := k.HomeTools()
	if rt := k.ReportTool(); rt != nil { // the cognition's report verbs (the redesign's W4)
		home = append(home, *rt)
	}
	for _, t := range append(home, reads...) {
		decls = append(decls, voiceTool(t, funcs))
	}
	if del != nil {
		decls = append(decls, del)
		funcs["delegate"] = delFn
	}
	// (the Live API's own google_search beside them was tried, 2026-11-25: on a key without billing the
	// session's setup itself is refused, "exceeded your current quota": her voice would not start)
	return dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: decls}}, Funcs: funcs, Ordered: voiceOrdered}
}

// voiceOrdered: the voice's tools whose calls in one message run one after another, in the model's order: consider,
// whose wish is weighed against the level a statement before it told ("the air is stale; I'd like it fresh" is two
// calls in one message: run at once, the wish was read before the statement landed: claudia, rules-run-on step 5).
var voiceOrdered = map[string]bool{"consider": true}

// musicWords: the voice gives the person's words alone ("calm") to PLAY: they are the kind asked for
// (intent.yaml: genre is a known kind or what the person said); the mapper wants one. PLAY with neither names no
// kind ("play the radio": the voice sent PLAY alone, and the mapper's "no genre given" left the studio silent, the
// office harness 2026-12-09): it is SOMETHING, the card's "play something, no kind named".
func musicWords(tool string, args map[string]any) {
	if g, _ := args["genre"].(string); tool == "home_music" && args["intent"] == "PLAY" && g == "" {
		if w, _ := args["words"].(string); strings.TrimSpace(w) != "" {
			args["genre"] = w
		} else {
			args["intent"] = "SOMETHING"
		}
	}
}

// strainCore is the core once open: her services' API errors (and successes) go to it as strain
// (core.Strain), whoever meets them first.
var strainCore atomic.Pointer[core.Core]

func strainOf(source string, err error) {
	if k := strainCore.Load(); k != nil {
		k.Strain(source, err)
	}
}

// quietOf: the voice's narration level, to the core once open (as strainOf).
func quietOf(level, ref string) {
	if k := strainCore.Load(); k != nil {
		k.Narration(level, ref)
	}
}

// voiceStrain: the voice's and the ears' events that say something about their service.
func voiceStrain(kind string, e map[string]any) {
	er, _ := e["err"].(string)
	switch kind {
	case "mind_error", "voice_closed", "voice_resume_failed":
		strainOf("voice", errors.New(er))
	case "voice_connected":
		strainOf("voice", nil)
	case "ears_error", "ears_closed":
		strainOf("ears", errors.New(er))
	case "ears_connected":
		strainOf("ears", nil)
	}
}

// logDialogue writes the dialogue's events to the log (stream dialog) and indexes what was
// heard and said for recall.
func logDialogue(ctx context.Context, d *dialogue.Dialogue, L *nlog.Log, floor func(string), woke func(), g *dialoguegate.Gate, claim *claims, toolCard func(string) map[string]any, person func(words string, taken func()) (bool, string)) {
	ch, cancel := d.Subscribe()
	defer cancel()
	// her tools' cards, made here and put in the record her screens share (guests: the qt-view design, step 5b)
	cards := guests.New(func(f map[string]any) { d.Log("screen_set", f) }, nil)
	cards.Plugin = toolCard
	quietOf(d.Prefs().Narration, "her settings at start") // as it stands (the world keeps it only when it changed)
	asleep := true                                        // the voice logs wake for every line typed; a conversation opens only from her sleep
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			kind, _ := e["ev"].(string)
			if g != nil {
				g.Observe(e) // the turns its tool calls belong to
			}
			cards.Observe(e)
			voiceStrain(kind, e)
			claim.observe(ctx, kind, e)
			if kind == "prefs" { // what she may bring up by herself, as the person set it: the world's (core/quiet.go)
				quietOf(d.Prefs().Narration, "settings")
			}
			if note, _ := e["note"].(bool); kind == "turn" && !note && person != nil { // the person's words, never hers
				if words, _ := e["text"].(string); strings.TrimSpace(words) != "" {
					spend := func() { // their answer to her question: the turn asks for nothing else, from the moment it is known
						if g != nil {
							g.Spend("")
						}
					}
					answered, became := person(words, spend)
					if answered && g != nil { // and what became of it, once told
						g.Spend(became)
					}
					// what became of their answer, in her live context with this turn: the note that says it came after
					// her reply, and a bare "Yes." met as being called got "Yes?" (claudia, G6 on Pascal: nine of
					// eleven consented removals said nothing of it). A turn that answers nothing ends it.
					if d != nil {
						d.Context("answer", answerLine(answered, became))
					}
				}
			}
			if kind == "floor" && floor != nil {
				to, _ := e["to"].(string)
				floor(to)
			}
			switch kind {
			case "sleep":
				asleep = true
			case "wake":
				if asleep && woke != nil { // a conversation opened: the cognition's floor
					woke()
				}
				asleep = false
			}
			if kind == "interim" || kind == "said" || kind == "setup_say" || kind == "view" || kind == "weather_series" || kind == "narration" || kind == "contacts" || kind == "contact" || kind == "" { // setup_say: the setup's narration, for the page to say; view: her screens' copy of her context lines; narration: its own file (narration.jsonl)
				continue
			}
			if _, png := e["png"]; png && (kind == "wa_status" || kind == "photos_pick") || kind == "album_photos" { // a link's QR, an album's hour-long URLs: on her screens, not in the log
				c := map[string]any{}
				for k, v := range e {
					if k != "png" && k != "photos" {
						c[k] = v
					}
				}
				e = c
			}
			rec, err := L.Append(now(), "dialog", kind, "", "", e, 1)
			if err != nil {
				continue
			}
			var text string
			switch kind {
			case "heard", "turn", "typed":
				text, _ = e["text"].(string)
			case "reply_done":
				text, _ = e["said"].(string)
			}
			if strings.TrimSpace(text) != "" {
				L.Episode(rec, text)
			}
		}
	}
}

// uncovered wraps an MCP tool: every call is logged as an action no card covered (its name, arguments, status).
func uncovered(L *nlog.Log, t tasks.Tool) tasks.Tool {
	call := t.Call
	t.Call = func(ctx context.Context, args map[string]any) (string, string) {
		status, text := call(ctx, args)
		L.Append(now(), "mcp", "uncovered", t.Name, "", map[string]any{"tool": t.Name, "args": args, "status": status}, 1)
		return status, text
	}
	return t
}

// NoDevice is the home's devices where there are none (the tablet): every command refused, so the whole
// composition runs (the semantic world, the director, timers, agenda, music, her mood) and a "lights on" gets
// an honest refusal, not a false done. With an empty home map (no rooms, no entities).
type NoDevice struct{}

// Do refuses: there is no device here.
func (NoDevice) Do(kind, role, op string, value any) bool { return false }

// ConeOff: "why?" reads the time window only when her config says explain: {cone: false}; absent, the why-cone.
func ConeOff(c Config) bool { return c.Explain.Cone != nil && !*c.Explain.Cone }

// weatherSource names where her weather card's forecast comes from (their licences ask for it).
func weatherSource(w *weather.Source) string {
	if w.OpenMeteo != "" {
		return "MET Norway (api.met.no) and Open-Meteo (open-meteo.com: the chance of precipitation, snowfall), CC BY 4.0"
	}
	return "MET Norway (api.met.no), CC BY 4.0"
}

// errConfirmNotYours: her model's choose given a held call's card (core/confirm.go): never hers to answer.
var errConfirmNotYours = errors.New("this question is the person's to answer, on her screen or in their own words: not yours")

// an outcome's statuses that are not a deed done (metishome.Outcome.Status)
const (
	outcomeError   = "error"
	outcomeRefused = "refused"
)

// cardOutcome: what her rules answered a card's action, as her panel returns it: an error or a refusal is its text (the
// card shows it: R3's finding 2, 2026-12-18, a refused ⏸ showed nothing), done is no error.
func cardOutcome(o metishome.Outcome) error {
	switch o.Status {
	case outcomeError, outcomeRefused:
		return errors.New(o.Text)
	}
	return nil
}

// voiceTool: one of her tools as her voice declares it, its function put in funcs.
func voiceTool(t tasks.Tool, funcs map[string]dialogue.ToolFunc) *genai.FunctionDeclaration {
	funcs[t.Name] = func(ctx context.Context, args map[string]any) map[string]any {
		musicWords(t.Name, args)
		return core.ToolResult(t.Call(ctx, args))
	}
	return &genai.FunctionDeclaration{Name: t.Name, Description: t.Description, ParametersJsonSchema: t.Parameters}
}

// readsTools: reads as her voice's tools (a plugin's, added while she runs).
func readsTools(ts []tasks.Tool) dialogue.Tools {
	var decls []*genai.FunctionDeclaration
	funcs := map[string]dialogue.ToolFunc{}
	for _, t := range ts {
		decls = append(decls, voiceTool(t, funcs))
	}
	return dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: decls}}, Funcs: funcs}
}

// chosenForThem: a tapped choice's answer for the person who tapped it, as her core words it (core/shown.go
// shownChosen): "They chose X. ..." for her model is "You chose X. ..." for them; any other answer as it is.
func chosenForThem(res string) string {
	if rest, ok := strings.CutPrefix(res, "They chose "); ok {
		return "You chose " + rest
	}
	return res
}
