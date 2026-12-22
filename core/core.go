// Package core is Nina without her voice and without the home's devices: her log, the world
// rebuilt from it, the home's rules (composed under the director, on the tick), her System 2
// (tasks on pi) and the routing between them. cmd/nina adds the voice (fsttm-live's dialogue) and
// Home Assistant (nina-ha-plugin's hass); the integration tests drive this with a simulated device and
// pi's faux provider.
//
// The routing (ARCHITECTURE.md §3.2, §4):
//   - a rule's line (an outcome, a thing noticed) → the log (stream reasoning); to the voice by its
//     kind's level (Voice: silent context, or a NOTE); into the running tasks that used its package
//     (Steer, or FollowUp for a late outcome);
//   - the director's forward → the log (stream tick); the target joins the tasks that used its source;
//   - a beat's projected lines → the voice's silent context when their words change;
//   - a task's result → the voice as a NOTE.
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/metis-lang-dev/metis-runtime/pkg/plan"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-live/agenda"
	"github.com/nina-ai-dev/nina-live/cognition"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/display"
	"github.com/nina-ai-dev/nina-live/escalate"
	"github.com/nina-ai-dev/nina-live/explain"
	"github.com/nina-ai-dev/nina-live/glow"
	"github.com/nina-ai-dev/nina-live/habits"
	"github.com/nina-ai-dev/nina-live/held"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/persona"
	"github.com/nina-ai-dev/nina-live/port"
	"github.com/nina-ai-dev/nina-live/routines"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/taste"
	"github.com/nina-ai-dev/nina-live/timers"
	"github.com/nina-ai-dev/nina-live/view"
	"github.com/nina-ai-dev/nina-live/world"
	"gopkg.in/yaml.v3"
)

// Voice is where Nina speaks (the dialogue; a test's recorder).
type Voice interface {
	Context(key, line string)
	Note(level, text string) error
}

type Config struct {
	Log *nlog.Log
	// Holds: what her providers let her hold (their adapters' watch: sections, by provider/class; held/), and how a
	// provider's read tool is asked for one
	Holds    map[string]held.Spec
	HoldRead func(ctx context.Context, provider, tool string, args map[string]any) (json.RawMessage, error)
	// Stocks: her enabled plugins' stock: entries now (their adapters), each read through HoldRead (stock.go)
	Stocks func() []StockSpec
	// Comings: her enabled plugins' coming: entries now (their adapters), each read through HoldRead (coming.go)
	Comings  func() []ComingSpec
	WakeName string // the name declared by the dialogue's wake label
	// Still: her screens' face does not move while she is asleep, unless her settings say otherwise (nina.yaml
	// screen.still; a small machine that runs hot)
	Still   bool
	PlanOff bool // her planner is not opened on this machine (a small device: app Config.Plan)
	// Engage: someone who stepped up to the screen woke her; nobody speaking to her within this long, she sleeps again
	// (the user, 2026-12-03: "give her 10 seconds to engage in conversation"). 0: she stays awake as her dialogue keeps her
	Engage time.Duration
	// GreetAfter: somebody coming in after the place was empty this long is an occasion for a word of hers
	// (greet.go). 0: none. Quiet: the premises' quiet hours now? (nil: none; the person's own setting is the
	// world's: quiet.go)
	GreetAfter time.Duration
	// SmallTalkAfter: somebody greeted who is still here this long later, nobody having spoken, is an occasion for one
	// remark of hers (greet.go). 0: none.
	SmallTalkAfter time.Duration
	// DeviceSalt: the salt of a carried device's key (seen.go); "": no device is kept.
	DeviceSalt string
	Quiet      func() bool
	Root       string // the catalog (nina-live/catalog)
	Metisc     string
	Packages   []string // default metishome.Packages
	Composed   bool
	NoHome     bool // a binding with an unavailable image: voice and tasks without a home world or rules
	// Escalate: a goal for the task runner goes through the escalate package's rules (the redesign's step 6:
	// its card replaces the voice's delegate); off, its card is hidden and it starts no task
	Escalate bool
	// TaskForce tells the dialogue gate the force a task's calls are said with (the turn that asked for it; a
	// steer that says to change nothing).
	TaskForce func(task, force string)
	// RouteIntents: every card's intent enters through the composition's director (the redesign's channel A,
	// s-b478fe59: home.route director); off, straight into the card as before
	RouteIntents bool
	// Ontology: the ontology's source folder, when it is not where the catalog keeps it (ontologyOf). Its gate is
	// always on: every request of a card is asked of the composition's director, which has the ontology.
	Ontology string
	// ExplainConeOff: "why?" reads the time window, as before. By default (false: the user, 2026-12-01, "keep it
	// on") it reads the act's why-cone inside its domain (metishome Service.Why) where the act is a rule's row of a
	// known run. ExplainConeStop: full ("" too), window or repeat; anything else stops her start.
	ExplainConeOff  bool
	ExplainConeStop string
	// WorldBeat: the semantic world settles on its own clock, this often (the redesign's step 3: its updates
	// never wait for the rules or the LLMs in the loop); 0: on the rules' beat, as before
	WorldBeat time.Duration
	Device    metishome.Device
	// Carrier, Discovered: a subject package's (metishome subject.go; HOME-MODEL.md §10 step 5): where its orders
	// go, and the homes its providers found, told to the world at her start when her composition has one (the
	// product's: it tells them through apply, her log first, and says what changed)
	Carrier         metishome.Carrier
	Discovered      func(ctx context.Context, fresh bool, apply func(sw.Event) (sw.Out, error)) world.Discovery
	Rediscover      <-chan string // a provider's ask: its home discovered again (rediscover.go)
	Code            string        // the build, for the world's checkpoints
	CheckpointEvery int
	CallTimeout     time.Duration
	// RulesKeep: what her director keeps is rebuilt from her log at a start (core/keep.go; rules-run-on step 1).
	// Off: as before, it starts empty.
	RulesKeep bool
	// Spans: the minutes of each span her rules name for how long a deed takes to show (rules.spans; nil or a span left
	// out: DefaultSpans, core/member.go). A test harness gives fractions of a minute.
	Spans  map[string]float64
	Levels map[string]string // a rule's reply kind → context | info | important | urgent | drop
	Tasks  *tasks.Config     // nil: no System 2 (its Tools, World, Log, Note and Now are filled here)
	Timers bool              // the timers package (catalog/domains/timers), its host rebuilt from the log (always when Composed: the composition has it)
	Agenda *agenda.Host      // the agenda package's host (writes through Home Assistant); nil when Composed: one that writes nothing
	Map    string            // the home's map (home.map.json; "": Root/world/home.map.json): discovered, or written by hand
	// Domain builds what her world is about (a home: nina-live's homedomain.Make) on its map, DomainParams its
	// parameters as her world's genesis keeps them (nina-split 2c): nil, no world (NoHome)
	Domain       func(mapPath string) (world.Domain, error)
	DomainParams any
	Persona      string // Nina's character (her persona plugin's, personas/nina/persona.md): the explainer's voice
	Character    string // the home's character (default Root/character.yaml): the taste's priors, loaded when it changes
	// Hosts: her plugins' rules' hosts (a package of a plugin's domains with a Go side), each registered when the
	// composition has its package; a package without one reaches nothing. The glow's is her own (glow/) unless one
	// is given here
	Hosts []PluginHost
	// GlowRoom: the room of her home's map whose light the glow's rules drive, by its slot, name or words (default
	// the bedroom), whichever plugin provides it
	GlowRoom    string
	Music       *music.Host // the music package's host (MPD through Home Assistant), its taste rebuilt from the log; nil when Composed: one that plays nothing
	Workspace   string      // the Metis loop's workspace .metis dir (default Root/domains/.metis; the app gives hers: app.workspaceOf): surprises dropped there for the pi loop
	Records     string      // the Metis runtime's surprise records ("catalog", the default: each domain's records/ in the catalog, the formalization loop's input; "off")
	Temperament string      // Nina's temperament (default Root/persona.yaml; "-": none): her mood, its prompt and persona
	// Publish puts Nina's persona where the dashboard sees it (Home Assistant's sensor.nina_persona); nil: nowhere
	Publish       func(state string, attrs map[string]any)
	ChoiceHooks   *metishome.ChoiceHooks
	OnChoiceCards func([]metishome.ChoiceCard)
	// OnConfirmCards: the confirmations open now (core/confirm.go), for every screen: never the voice's to choose
	OnConfirmCards func([]metishome.ChoiceCard)
	// OnCard: one card's view, each time it changes (opened, closed with why; core/cardview.go), for every screen and
	// channel that draws her cards; nil: none
	OnCard func(CardView)
	// ReadItem: an item a person touched on one of her cards, read again by its id from whoever provides it (core/
	// attention.go); nil: a touch reaches nothing
	ReadItem func(ctx context.Context, it Item) (Entry, error)
	// Heed: a touch opens her ear at that screen as her name does (her voice awake: she listens and says nothing);
	// called once what was touched is read, before anything of it is told, so what is told reaches her awake (Pascal,
	// 2026-12-14: woken after it, her voice had dropped a touched room's note as said to her asleep). nil: nothing
	Heed func()
	// AttendWeights: each plugin's attention weights ({"class draw": weight}: plugin.yaml's attention), for w_attend
	AttendWeights func() map[string]float64
	// OnScreenChoices: the choice cards a person can answer by a touch on her screens (core/which.go: which one; a
	// plan's ways), every screen's; nil: no screen shows them
	OnScreenChoices func([]metishome.ChoiceCard)
	// StepTools: the deeds her plugins' tools are, "deed class" → the tools (their adapters'; core/plan_steps.go)
	StepTools func() map[string][]string
	Now       func() float64
}

type Core struct {
	speaker                string      // "": the owner's standing, always; a test of her rules' other standings sets it (told.go asksAs)
	doubts                 doubtBook   // the deeds her rules doubted, to be asked on her card (deed.go HoldDoubted)
	late                   lateAnswers // the person's requests left pending by her voice's call: their outcome owed to them (late.go)
	keep                   keeping     // rules.keep (keep.go)
	mbr                    memberHost  // her host under rules.keep (member.go)
	again                  againHost   // her again-guards under rules.keep (again.go)
	redraw                 sync.Mutex  // her settings' drawing, asked by a plugin's change (WhatsAppChanged)
	redrawing, redrawAgain bool

	judged       map[string]string // a class of the united vocabulary → the class of hers it is judged as (judged.go; read once, when first needed)
	judgedOnce   sync.Once
	subjectHome  bool                // a subject package served: the world holds the home its providers found (rediscover.go)
	subjectTakes map[string][]string // a subject package served → the occurrences it takes (its subject.yaml)
	carried      sync.Map            // "deed class" → whether her rules hand "it" on (itCarried)
	slotsMu      sync.Mutex
	slots        map[string]map[string]dagent.SlotCalls // a package's card's calls slots (cardSlots), read once
	framedMu     sync.Mutex
	framed       map[string][]string                // a subject package → its last subject's devices, by handle (pluginhealth.go)
	rediscoverMu sync.Mutex                         // one discovery at a time, hers (an ask while one runs waits for it)
	ways         ways                               // a plan's ways offered to the person (core/ways.go)
	which        which                              // several answered a tool: which one, asked of the person (core/which.go)
	views        cardViews                          // her cards as read, last sent (core/cardview.go)
	pointing     pointing                           // what a person touched on her screens is before them (core/attention.go)
	attendPrefs  atomic.Pointer[map[string]float64] // her settings' attention weights (core/attention.go)
	planner      *plan.Planner                      // her planner, once its tool is had (core/plan.go)
	// the home's levels for her rules (core/levels.go): the ontology's table of ways in, and what was so at the last look
	carriers   []carrier
	levelMu    sync.Mutex
	levelWas   map[string]string
	levelMoved map[string]float64 // "quality,sphere" → when its read level last changed (a person's word said before it no longer stands)
	health     pluginHealth       // her plugins' states, as last applied and told (pluginhealth.go)
	sense      sensing            // the world's settle → her rules (core/sensing.go)
	// a supply's stock, read through its providers' tools (stock.go): the ontology's stocks: rows, and what was read
	stockRows []stockRow
	planRows  []planRow
	stock     stockState
	loop      loopState  // what was lifted from language and stands, and her own ideas (core/loop.go)
	planMu    sync.Mutex // one search at a time: the sandbox is one program
	owed      sync.Map   // card domain → the verb its last call for a while owes (core/owed.go)
	strainState
	// SetupView: her guided setup as her screens show it (the settings event's setup; nil: none)
	SetupView func() map[string]any
	// PluginsView: the deployment's plugins as her screens add their cards (the settings event's plugins; nil: none)
	PluginsView func() any
	// AccountView: the Google account she is signed in with ("" none): the settings event's account, her Qt app's
	// profile named by it (the user, 2026-12-21: a data profile per account)
	AccountView func() string
	// MarketView: the plugin marketplaces as her settings page shows them (the settings event's market; nil: none)
	MarketView func() map[string]any
	// BackupsView: her memory's backups for her settings (newest first; nil: none kept)
	BackupsView func() any
	Cfg         Config
	Log         *nlog.Log
	World       *world.World
	Home        *metishome.Service
	checkers    map[string]Checker // the domains' hosts that say, doing nothing, what they would refuse (gate.go Checker)
	Tasks       *tasks.Runner
	Timers      *timers.Host
	Held        *held.Host     // the things held for the person (held/)
	gate        *ontolink.Gate // the home's gate, when the ontology is on
	her         herPort        // her own port's rows (herrows.go)
	confirm     confirmBook    // the calls held for a person's yes (confirm.go)
	pk          packages       // installed plugins' own rules (packages.go)
	bridgeMu    sync.Mutex
	bridges     map[string]map[string]bool // a package → its own reads (offered)
	showsMu     sync.Mutex
	shows       map[string]tasks.Tool // her tools that only show something on her screens: a routine's steps too (RoutineShows)
	Routines    *routines.Host        // what she does by herself when its moment comes (catalog/domains/routines), when the composition has it
	// View is the one view port: the rules' lines, the world's, the services' and what she is to say
	// on her own reach the voice and the tasks through it (view/)
	View   *view.Port
	Agenda *agenda.Host
	Music  *music.Host
	Glow   *glow.Host // her own glow host (nil: none, or a plugin's)
	Habits *habits.Host
	moody  []Moody // the hosts that follow the home's moods (the glow's)
	// Cognition: the cognition members' world (the redesign's W4), when the composition has them
	Cognition *cognition.World
	Taste     *taste.World // the semantic world's taste, as the hosts use it
	// Explain narrates the inference trace ("why did you do that?", a surprise); nil without tasks
	Explain *explain.Explainer
	// Readings: her narration's chains told already, in the background (narration History, newest last): "why?" is
	// answered from the one that covers the act asked about, at once, before any model (the maintainer, 2026-12-05)
	Readings func() []Reading

	lastSurprise float64
	unseen       int               // surprises since the person last asked about them
	names        map[string]string // a map id (u2, l1) → the home's words for it ("living room ventilation")
	presence     Presence          // the radar's last reading
	emptySince   float64           // when the radar last saw the place become empty (0: not yet)
	presenceSeen bool              // a presence was ever reported (a radar): nobody there is known, not only nobody seen
	nobodyNear   atomic.Bool       // the radar's last reading: nobody near her (a reading for her rules: quiet.go)
	machineHot   bool              // her machine is past its limit (machine.go)
	seenState
	settings   Settings // her screens' settings (core/settings.go)
	dndPhone   bool     // the person's phone asks do-not-disturb (core/dnd.go)
	dndOn      bool     // what the sources asked together, as last told
	dndWhy     string
	dndKnown   bool
	base       *Settings // the temperament's numbers from its file
	lastMinute string
	mood       *persona.Selector // Nina's temperament; nil without one
	moodAt     time.Time
	moodAct    string
	moodState  persona.State
	Character  *taste.Character // the home's character (its moods, its routines)
	Report     world.Report

	mu sync.Mutex
	// here: who is here now, the name that wakes them (app/personas.go, SetHere): a persona standing in is called by
	// her own name, never "Nina" (the user, 2026-12-14); nil: WakeName, else Nina
	here  func() string
	voice Voice
	port  *port.Port // the world's lines to the voice and the tasks: on a new value or confidence level
	// Observed: the integration layer's lines now (Home Assistant's weather, lists, calendars: nina-ha-plugin's
	// hass.Observer), with the world's before each task request
	Observed func() []string
	// WhatsApp: her WhatsApp channel (UseWhatsApp), for her settings' groups
	WhatsApp WhatsAppShows
}

// Open builds the core: the world rebuilt from the log, the home's rules on it, the tasks.
func Open(ctx context.Context, c Config) (*Core, error) {
	switch c.ExplainConeStop {
	case "", metishome.WhyFull, metishome.WhyWindow, metishome.WhyRepeat:
	default:
		return nil, fmt.Errorf("explain.stop %q: full, window or repeat", c.ExplainConeStop)
	}
	if c.Now == nil {
		c.Now = func() float64 { return float64(time.Now().UnixNano()) / 1e9 }
	}
	has := func(string) bool { return true }
	if c.NoHome {
		has = func(string) bool { return false }
	} else if c.Composed { // only what its composition links: a persona alone has no home's packages
		in, err := Specialists(c.Root)
		if err != nil {
			return nil, err
		}
		has = func(n string) bool { return slices.Contains(in, n) }
	}
	if len(c.Packages) == 0 {
		for _, p := range metishome.Packages {
			if has(p) {
				c.Packages = append(c.Packages, p)
			}
		}
		// a subject package of the composition (a subject.yaml beside its program: its host is metishome's own, its
		// home the world's as the providers found it): the member devices since HOME-MODEL.md §10 step 7
		if c.Composed && !c.NoHome {
			in, _ := Specialists(c.Root)
			for _, n := range in {
				if _, ok, _ := metishome.ReadSubject(filepath.Join(c.Root, "domains", n)); ok && !slices.Contains(c.Packages, n) {
					c.Packages = append(c.Packages, n)
				}
			}
		}
	}
	if c.Records == "" {
		c.Records = "catalog"
	}
	if c.CallTimeout == 0 {
		c.CallTimeout = 6 * time.Second
	}
	if c.Levels == nil {
		c.Levels = map[string]string{"result": "context", "event": "info", "surprise": "info", "error": "context"}
	}
	k := &Core{Cfg: c, Log: c.Log, port: port.New(port.Default)}
	k.View = &view.Port{Levels: c.Levels,
		Voice: func() view.Voice {
			if v := k.Voice(); v != nil {
				return v
			}
			return nil
		},
		Tasks: func() view.Tasks {
			if k.Tasks != nil {
				return k.Tasks
			}
			return nil
		},
		// the cognition's rules are its bookkeeping (the books' citations): what it has to say is its say command
		Skip: func(d string) bool { return k.Cognition != nil && slices.Contains(cognition.Members, d) },
		Log: func(l view.Line, voice, tasks string) {
			c.Log.Append(c.Now(), "view", l.Source, l.Domain+l.Key, "", map[string]any{"domain": l.Domain, "kind": l.Kind,
				"key": l.Key, "level": l.Level, "text": l.Text, "voice": voice, "tasks": tasks}, 1)
		}}
	k.Taste = &taste.World{Now: c.Now} // its world is filled in once the world is open
	var hosts map[string]metishome.HostSpec
	if (c.Timers || c.Composed) && has("timers") {
		var past []timers.Event
		c.Log.Read(ctx, 0, func(e nlog.Event) error {
			var te timers.Event
			if json.Unmarshal(e.Data, &te) == nil {
				past = append(past, te)
			}
			return nil
		}, "timers")
		k.Timers = timers.New(c.Now, func(e timers.Event) {
			c.Log.Append(c.Now(), "timers", e.Kind, "", "", e, 1)
			go k.timersContext()  // the host's lock is held here
			if e.Kind == "rang" { // a wait of an installed plugin's procedure, over (packages.go)
				k.waitRang(e.Subject)
			}
			if e.Kind == "rang" || e.Kind == "rang_every" { // it draws their attention by itself (core/attention.go)
				go k.Rang(e.Slot, e.Subject)
			}
			if said := e.Said(); said != "" {
				// a ring is said whether she is talking or asleep (urgent: the next free floor, never
				// over the person); the rules' own line stays the context's (2026-11-28: as an info
				// note, a ring was filtered while she was awake and never said)
				go k.View.Say("timers", "urgent", said)
			}
		}, past)
		hosts = map[string]metishome.HostSpec{"timers": {New: func() metishome.Host { return k.Timers }, Outcomes: timers.Outcomes}}
		if !slices.Contains(c.Packages, "timers") {
			c.Packages = append(slices.Clone(c.Packages), "timers")
		}
	}
	if c.Composed && has("routines") {
		if _, err := os.Stat(filepath.Join(c.Root, "domains", "routines", "domain.yaml")); err == nil {
			var past []routines.Event
			c.Log.Read(ctx, 0, func(e nlog.Event) error {
				var re routines.Event
				if json.Unmarshal(e.Data, &re) == nil {
					past = append(past, re)
				}
				return nil
			}, routines.Owner)
			k.Routines = routines.New(c.Now, func(e routines.Event) {
				c.Log.Append(c.Now(), routines.Owner, e.Kind, e.ID, "", e, 1)
				go k.routinesContext() // the host's lock is held here
			}, past)
			k.Routines.Card = func(card string) bool {
				if _, ok := k.shownBy(card); ok { // one that only shows something on her screens (RoutineShows)
					return true
				}
				_, err := metishome.ToolFor(c.Root, strings.TrimPrefix(card, "home_"))
				return err == nil && strings.HasPrefix(card, "home_")
			}
			k.Routines.Call = k.standing
			k.Routines.Deed = k.deedOf
			if hosts == nil {
				hosts = map[string]metishome.HostSpec{}
			}
			hosts["routines"] = metishome.HostSpec{New: func() metishome.Host { return k.Routines }, Outcomes: routines.Outcomes}
			if !slices.Contains(c.Packages, "routines") {
				c.Packages = append(slices.Clone(c.Packages), "routines")
			}
		}
	}
	if c.Composed { // what she is told: the rules say yes or no, the world keeps it (told.go)
		if _, err := os.Stat(filepath.Join(c.Root, "domains", "told", "domain.yaml")); err == nil {
			if hosts == nil {
				hosts = map[string]metishome.HostSpec{}
			}
			hosts["told"] = metishome.HostSpec{New: func() metishome.Host { return toldHost{} }, Outcomes: []string{"said", "refused"}}
			if !slices.Contains(c.Packages, "told") {
				c.Packages = append(slices.Clone(c.Packages), "told")
			}
		}
	}
	if c.Composed && has("escalate") {
		if _, err := os.Stat(filepath.Join(c.Root, "domains", "escalate", "domain.yaml")); err == nil {
			eh := &escalate.Host{}
			if c.Escalate { // its start rule starts the task; the load is the runner's
				// what a task does on its way is said with the force of the turn that asked for it (the gate's)
				said := func(id string, payload map[string]any, force string) {
					if f, _ := payload["force"].(string); force == "" {
						force = f
					}
					if c.TaskForce != nil && id != "" {
						c.TaskForce(id, force)
					}
				}
				eh.Start = func(goal string, payload map[string]any) {
					if k.Tasks != nil {
						said(k.Tasks.Delegate(goal, "important").ID, payload, "")
					}
				}
				eh.Steer = func(words string, payload map[string]any) {
					if k.Tasks == nil {
						return
					}
					id := k.Tasks.Latest()
					if !k.Tasks.SteerTask(id, words) {
						return
					}
					// "change nothing now": from here on its calls are said as taken back
					if ch, _ := payload["changes"].(string); strings.EqualFold(strings.TrimSpace(ch), "none") {
						said(id, payload, "withdrawal")
					}
				}
				eh.Stop = func() {
					if k.Tasks != nil {
						k.Tasks.StopTask(k.Tasks.Latest())
					}
				}
				eh.Running = func() int {
					if k.Tasks == nil {
						return 0
					}
					return k.Tasks.Running()
				}
			}
			if hosts == nil {
				hosts = map[string]metishome.HostSpec{}
			}
			hosts["escalate"] = metishome.HostSpec{New: func() metishome.Host { return eh }, Outcomes: escalate.Outcomes}
			if !slices.Contains(c.Packages, "escalate") {
				c.Packages = append(slices.Clone(c.Packages), "escalate")
			}
		}
	}
	if (c.Composed || c.Agenda != nil) && has("agenda") {
		ag := c.Agenda
		if ag == nil {
			ag = &agenda.Host{} // no handles: writes nothing
		}
		if ag.Save == nil {
			ag.Save = func(w agenda.Write) { c.Log.Append(c.Now(), "agenda", w.Kind, w.Entity, "", w, 1) }
		}
		k.Agenda = ag
		if ag.HandleOf == nil { // her card's words for its calendars and lists, for its check before a write
			ag.HandleOf = func(word string) (string, bool) {
				if k.Home == nil {
					return "", false
				}
				return k.Home.HandleOf("agenda", "target", word)
			}
		}
		k.checkers = map[string]Checker{"agenda": ag}
		if hosts == nil {
			hosts = map[string]metishome.HostSpec{}
		}
		hosts["agenda"] = metishome.HostSpec{New: func() metishome.Host { return ag }, Outcomes: agenda.Outcomes}
		if !slices.Contains(c.Packages, "agenda") {
			c.Packages = append(slices.Clone(c.Packages), "agenda")
		}
	}
	if (c.Composed || c.Music != nil) && has("music") {
		var past []music.Event
		c.Log.Read(ctx, 0, func(e nlog.Event) error {
			var me music.Event
			if json.Unmarshal(e.Data, &me) == nil {
				past = append(past, me)
			}
			return nil
		}, "music")
		mh := c.Music
		if mh == nil {
			mh = &music.Host{}
		}
		fresh := music.New(past) // the stations played last at each time of day: from the log
		fresh.Backend, fresh.Search, fresh.Now, fresh.KeepAfter, fresh.SkipWithin = mh.Backend, mh.Search, mh.Now, mh.KeepAfter, mh.SkipWithin
		// Directory too (it was not carried: music.directory was dropped, 2026-12-18)
		fresh.Languages, fresh.Directory = mh.Languages, mh.Directory
		fresh.Taste = k.Taste // the person's taste: the semantic world's
		fresh.Save = func(e music.Event) {
			ev, err := c.Log.Append(c.Now(), "music", e.Kind, e.Genre, "", e, 1)
			if err == nil && e.Kind == "tuned" { // what played, for recall as what was said (memory.go)
				c.Log.Episode(ev, playedEpisode(e))
			}
		}
		k.Music = fresh
		if hosts == nil {
			hosts = map[string]metishome.HostSpec{}
		}
		hosts["music"] = metishome.HostSpec{New: func() metishome.Host { return fresh }, Outcomes: music.Outcomes}
		if !slices.Contains(c.Packages, "music") {
			c.Packages = append(slices.Clone(c.Packages), "music")
		}
	}
	if c.Composed && has(glowPackage) && !slices.ContainsFunc(c.Hosts, func(ph PluginHost) bool { return ph.Package == glowPackage && ph.Host != nil }) {
		// the glow's host, her own: her map's light in its room, through her device layer (the user, 2026-12-18:
		// the bedroom light a Tuya one, no other assistant between)
		room := c.GlowRoom
		if room == "" {
			room = defaultGlowRoom
		}
		gh := &glow.Host{
			Light: func(op string, value any) bool {
				slot := k.lightIn(room)
				return slot != "" && c.Device != nil && c.Device.Do("light", slot, op, value)
			},
			LitNow: func() (bool, bool) { return k.litIn(room) },
		}
		k.Glow = gh
		c.Hosts = append(slices.Clone(c.Hosts), PluginHost{Package: glowPackage, Host: gh, Outcomes: glow.Outcomes})
	}
	for _, ph := range c.Hosts { // her plugins' rules' hosts (her glow's)
		if ph.Host == nil || !has(ph.Package) {
			continue
		}
		if t, ok := ph.Host.(Tasted); ok {
			t.SetTaste(k.Taste)
		}
		if m, ok := ph.Host.(Moody); ok {
			k.moody = append(k.moody, m)
		}
		if hosts == nil {
			hosts = map[string]metishome.HostSpec{}
		}
		h := ph.Host
		hosts[ph.Package] = metishome.HostSpec{New: func() metishome.Host { return h }, Outcomes: ph.Outcomes}
		if !slices.Contains(c.Packages, ph.Package) {
			c.Packages = append(slices.Clone(c.Packages), ph.Package)
		}
	}
	if c.Composed && has("habits") {
		var past []habits.Call
		c.Log.Read(ctx, 0, func(e nlog.Event) error {
			var hc habits.Call
			if json.Unmarshal(e.Data, &hc) == nil {
				past = append(past, hc)
			}
			return nil
		}, "call")
		hb := habits.New(past)
		hb.Replay = func(ctx context.Context, tool string, args map[string]any) (string, string) {
			o := k.Home.Call(metishome.WithRole(ctx, FromReplay), tool, args)
			k.Log.Append(k.Cfg.Now(), "habits", "replayed", tool, "", map[string]any{"args": args, "status": o.Status, "text": o.Text}, 1)
			return o.Status, o.Text
		}
		k.Habits = hb
		hb.Skip = func(c habits.Call) bool { return k.NoDeed(c.Tool, c.Args) } // the log's questions, kept before 2026-12-15
		if hosts == nil {
			hosts = map[string]metishome.HostSpec{}
		}
		hosts["habits"] = metishome.HostSpec{New: func() metishome.Host { return hb }, Outcomes: habits.Outcomes}
		if !slices.Contains(c.Packages, "habits") {
			c.Packages = append(slices.Clone(c.Packages), "habits")
		}
	}
	// her temperament (catalog/persona.yaml) and the persona package's host: the moments that set it aside
	if tp := c.Temperament; tp != "-" {
		if tp == "" {
			tp = filepath.Join(c.Root, "persona.yaml")
		}
		pc, err := persona.Load(tp)
		if err != nil {
			return nil, fmt.Errorf("the temperament: %w", err)
		}
		k.mood = &persona.Selector{C: pc}
		ph := &persona.Host{Sel: k.mood, Now: func() time.Time { return time.Unix(int64(c.Now()), 0) },
			OnChange: func() { k.mu.Lock(); k.moodAt = time.Time{}; k.mu.Unlock() }} // evaluated at the next beat
		if hosts == nil {
			hosts = map[string]metishome.HostSpec{}
		}
		// the temperament package (was persona: renamed for the narratives' persona member, the redesign's step 3)
		hosts["temperament"] = metishome.HostSpec{New: func() metishome.Host { return ph }, Outcomes: persona.Outcomes}
		if c.Composed && has("temperament") && !slices.Contains(c.Packages, "temperament") {
			c.Packages = append(slices.Clone(c.Packages), "temperament")
		}
	}
	if c.Composed && !c.NoHome {
		if err := k.openCognition(ctx, &c, &hosts); err != nil {
			return nil, err
		}
	}
	if hosts != nil {
		k.Cfg.Packages = c.Packages
	}
	var err error
	if !c.NoHome {
		if err := k.openHome(ctx, c, hosts); err != nil {
			return nil, err
		}
	}
	if c.Tasks != nil {
		tc := *c.Tasks
		tc.Tools = append(k.HomeToolsFrom(FromTask), tc.Tools...)
		tc.World, tc.Log, tc.Now = k.WorldLines, c.Log, c.Now
		tc.Recall = k.Earlier
		tc.Round = k.taskRound // a task that is a pursuit's body hears her rules after each step (pursuit.go)
		tc.Note = func(level, text string) { k.View.Say("tasks", level, text) }
		if k.Tasks, err = tasks.New(tc); err != nil {
			return nil, err
		}
		ws := c.Workspace
		if ws == "" {
			ws = filepath.Join(c.Root, "domains", ".metis")
		}
		k.Explain = &explain.Explainer{Log: c.Log, Root: c.Root, Ask: k.Tasks.Ask, Persona: c.Persona, Now: c.Now,
			WS: &explain.Workspace{Dir: expandHome(ws)}}
		if k.Home != nil {
			k.Explain.Rules = k.Home.Script // the image's own record of its rules (a plugin without its sources)
			k.Explain.Cone = k.Home.Why     // the why-cone of one rule row (used only with ExplainCone)
		}
		k.Explain.UseCone, k.Explain.ConeStop = !c.ExplainConeOff, metishome.WhyStopRule{Kind: c.ExplainConeStop}
	}
	k.emptySince = k.emptyAtStart(ctx) // a start is not "never seen empty": the morning's first person is greeted (greet.go)
	return k, nil
}

func (k *Core) openHome(ctx context.Context, c Config, hosts map[string]metishome.HostSpec) error {
	k.openHeld(ctx, c)
	var members []world.Member
	for _, p := range c.Packages {
		members = append(members, world.Member{Name: p, Manifest: filepath.Join(c.Root, "domains", p, "domain.yaml")})
	}
	if c.Map == "" {
		c.Map = filepath.Join(c.Root, "world", "home.map.json")
	}
	k.names = mapNames(c.Map)
	var err error
	if c.Domain == nil {
		return fmt.Errorf("the world: no domain (Config.Domain)")
	}
	k.World, k.Report, err = world.Open(ctx, c.Log, world.Config{Map: c.Map, Params: c.DomainParams,
		New: func() (world.Domain, error) { return c.Domain(c.Map) }, Members: members, Code: c.Code, Every: c.CheckpointEvery, Now: c.Now})
	if err != nil {
		return fmt.Errorf("the world: %w", err)
	}
	if len(k.Report.Mismatch) > 0 {
		c.Log.Append(c.Now(), "sys", "replay_mismatch", "", "", k.Report, 1)
	}
	k.checkContract()   // X3: her port and her host name the same contract (contract.go)
	k.migrateToldKeys() // X2's one migration: the old keys of three told relations, under their terms (toldkeys.go)
	k.Taste.W, k.Taste.Apply, k.Taste.Rev = k.World.Dom.World(), k.World.Apply, k.World.TasteRev
	if err := k.attachHeld(); err != nil { // its times, watches and statements are the world's
		return fmt.Errorf("the things held: %w", err)
	}
	if k.Timers != nil { // its times are the world's schedule (W5)
		if err := k.Timers.Attach(k.World.Schedule(timers.Owner)); err != nil {
			return fmt.Errorf("the timers' schedule: %w", err)
		}
	}
	if k.Routines != nil { // its moments are the world's: the schedule's times and the watches' changes
		k.Routines.Read = k.World.Var
		if err := k.Routines.Attach(k.World.Schedule(routines.Owner), k.World.Watches(routines.Owner)); err != nil {
			return fmt.Errorf("the routines' moments: %w", err)
		}
	}
	var gateOf func(metishome.DirectorImage) (metishome.DirectorGate, error)
	// Compositions without intent cards use their own director rules directly.
	// The home ontology adapter only connects the public intent cards.
	// Every composition with intent cards is asked through its ontology's gate (the maintainer, 2026-12-06: no
	// switch): without the ontology she does not start, rather than act with nobody asked.
	if len(k.gated()) > 0 {
		if k.Cfg.Ontology = ontologyOf(c); k.Cfg.Ontology == "" {
			return fmt.Errorf("no ontology for the catalog's cards: none at %s, nor beside the catalog's domains", filepath.Join(c.Root, "domains", "ontology"))
		}
		gateOf = k.gateOf
	}
	k.Home, err = metishome.Open(metishome.Options{GateOf: gateOf, Root: c.Root, Packages: c.Packages, Metisc: c.Metisc,
		Sem: k.World.Dom, Apply: k.World.Apply, Now: c.Now, Device: c.Device, Carrier: c.Carrier, Composed: c.Composed, RouteIntents: c.RouteIntents, OwnClock: c.WorldBeat > 0, Records: c.Records, Hosts: hosts,
		OnSurprise:  func(domain string, r map[string]any) { k.surprise(domain, r) },
		OnReasoning: k.reasoning, OnTick: k.tick, Choices: c.ChoiceHooks, QuestionSeed: k.questionSeed, Keeps: c.RulesKeep})
	if err != nil {
		return err
	}
	if c.RulesKeep && k.gate != nil {
		if err := k.startKeeping(); err != nil {
			return err
		}
	}
	for _, n := range c.Packages { // the subject packages', for a task whose scene reached them (World.OnOut below)
		if spec, ok, _ := metishome.ReadSubject(filepath.Join(c.Root, "domains", n)); ok {
			if k.subjectTakes == nil {
				k.subjectTakes = map[string][]string{}
			}
			k.subjectTakes[n] = spec.Occurrences
		}
	}
	if c.Discovered != nil && subjectPackages(c) { // the home its providers found (a subject package's: step 5)
		k.subjectHome = true
		k.discovered(ctx, false)
		go k.rediscoveries(ctx)
	}
	if err := k.loadCharacter(ctx); err != nil {
		return err
	}
	if err := k.scheduleRoutines(); err != nil {
		return err
	}
	k.World.OnOut = func(e sw.Event, out sw.Out) {
		if e.Kind == "focus" && out.Subject != nil && len(out.Subject.Members) > 0 { // a subject package's devices now
			k.framedMu.Lock()
			if k.framed == nil {
				k.framed = map[string][]string{}
			}
			k.framed[e.Member] = slices.Clone(out.Subject.Members)
			k.framedMu.Unlock()
		}
		if e.Kind == "set" && e.ID == "home" && e.Var == "mode" && e.Member != "" && k.Tasks != nil {
			// a scene set the home's mode: the world tells it to the subject packages that take it (a dark mode is
			// the lights' occurrence: HOME-MODEL.md §10 step 7), as the director relays a scene's wish to a package;
			// a task that used the scene has reached them too, and hears their lines
			for n, takes := range k.subjectTakes {
				if slices.Contains(takes, e.Value) {
					k.Tasks.Routed(e.Member, n)
				}
			}
		}
		for _, s := range out.Surprises {
			k.surprise("world", map[string]any{"kind": s.Kind, "key": s.Key, "why": s.Why})
		}
		if e.Kind == "settle" {
			k.Home.Occurred(out.Occurred) // what the world saw happen: a subject package's matters (her log writes the world)
			// what changed is told to her rules from here, the world's update: nobody looks (core/sensing.go)
			k.senseLines(out.Lines, func(m string) map[string]bool {
				h := k.World.Dom
				h.World().Lock()
				defer h.World().Unlock()
				return h.Board().LevelAtoms(m)
			})
			k.project(out.Projected)
			for _, d := range out.Due {
				k.due(d)
			}
			for _, c := range out.Changed {
				if c.Watch.Owner == routines.Owner && k.Routines != nil {
					k.Routines.Changed(c)
				}
				if c.Watch.Owner == held.Owner && k.Held != nil {
					k.Held.Changed(c)
				}
			}
		}
	}
	return nil
}

// timersContext gives the voice what is set (its silent context, keyed "timers").
func (k *Core) timersContext() {
	if v := k.Voice(); v != nil && k.Timers != nil {
		v.Context("timers", k.Timers.Summary())
	}
}

// surprise is a surprise of the Metis runtime (a domain's) or of the world: in the log (stream
// surprise), and, at most once every three minutes, narrated with the trace that led to it, as a note.
func (k *Core) surprise(domain string, r map[string]any) {
	k.surpriseSaid(domain, r, true)
}

// surpriseSaid: a surprise logged, dropped for the Metis loop, counted for her screen; and, when TELL, told to her
// voice. In a conversation (the person spoke in the last two minutes) at once, as an important note: said on the
// next free floor, and in her context meanwhile (the user, 2026-11-29: "feed surprise back to the LLM instantly";
// an info note was filtered while she was awake, and the half-hour throttle kept most from her). Outside one, as
// before: a word at most every half hour, the rest when asked.
func (k *Core) surpriseSaid(domain string, r map[string]any, tell bool) {
	now := k.Cfg.Now()
	k.Log.Append(now, "surprise", "surprise", domain, "", r, 1)
	if k.Explain != nil && k.Explain.WS != nil { // to the Metis loop's workspace, for the pi loop to take and rule
		words := k.surpriseWords(r) // her Surprises page's sentence (explain/page.go), the home's names in it
		if words != "" {
			words = strings.ToUpper(words[:1]) + words[1:] + "."
		}
		if id, err := k.Explain.WS.Drop(domain, r, words, time.Unix(int64(now), 0)); err == nil {
			k.Log.Append(now, "surprise", "dropped", domain, "", map[string]string{"id": id}, 1)
		}
	}
	talking := k.talkedWithin(context.Background(), 120)
	k.mu.Lock()
	k.unseen++
	mention := talking || now-k.lastSurprise >= 1800 // in a conversation at once; else a word every half hour at most
	if mention {
		k.lastSurprise = now
	}
	k.mu.Unlock()
	k.surprisesNow()
	if !tell {
		return
	}
	what := k.surpriseWords(r)
	level := "info"
	if talking {
		level = "important"
	}
	if mention || what != "" {
		if what != "" { // a device that did not do what it was told (B01-C02): she must not say it did
			k.View.Say("surprise", level, fmt.Sprintf("Something in the %s surprised you just now: %s. Do not say it did what was asked; "+
				"say so in a few words when the moment is quiet, and if asked.", domain, what))
		} else {
			k.View.Say("surprise", level, fmt.Sprintf("Something in the %s surprised you just now (its rules did not expect it). Mention it in a few words when the moment is quiet; the person can ask what surprised you.", domain))
		}
	}
}

// surpriseWords: a world surprise on a device's variable in the home's words ("the living room
// ventilation (power): commanded on, no reading after 15 s"), or "" (no device of the map).
func (k *Core) surpriseWords(r map[string]any) string {
	key, _ := r["key"].(string)
	id, v, ok := strings.Cut(key, ".")
	name := k.names[id]
	if !ok || name == "" {
		return ""
	}
	why, _ := r["why"].(string)
	if why == "" {
		why = "not what its rules expected"
	}
	return fmt.Sprintf("the %s (%s): %s", name, v, why)
}

// mapNames reads the home map's words: each device's or room's first word, by its id.
func mapNames(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return out
	}
	for _, sec := range m {
		var items map[string]struct {
			Words []string `json:"words"`
		}
		if json.Unmarshal(sec, &items) != nil {
			continue
		}
		for id, it := range items {
			if len(it.Words) > 0 {
				out[id] = it.Words[0]
			}
		}
	}
	return out
}

// surprisesNow tells Nina's screen how many surprises the person has not heard about, and how
// many of the domains' records are still open (her card's ⚑).
func (k *Core) surprisesNow() {
	k.mu.Lock()
	unseen := k.unseen
	k.mu.Unlock()
	if l, ok := k.Voice().(interface{ Log(string, map[string]any) }); ok {
		open := 0
		if k.Explain != nil && k.Explain.WS != nil {
			open = len(k.Explain.WS.Page(time.Unix(int64(k.Cfg.Now()), 0))) // her Surprises page's, not every file ever dropped
		}
		l.Log("surprises", map[string]any{"unseen": unseen, "open": open})
	}
}

// clock gives the voice the time, once a minute: its session knows no clock of its own (it said
// 18:17 at 17:17), and the person asks.
func (k *Core) clock() {
	now := time.Unix(int64(k.Cfg.Now()), 0)
	m := now.Format("Mon 2 Jan 2006 15:04")
	k.mu.Lock()
	same := m == k.lastMinute
	k.lastMinute = m
	k.mu.Unlock()
	if same {
		return
	}
	if v := k.Voice(); v != nil {
		zone, _ := now.Zone()
		v.Context("now", fmt.Sprintf("now: %s (%s, local time)", m, zone))
	}
}

// activity is what the home is doing, for the temperament: its sleep or wake mood, someone
// talking, music playing ("" for nothing in particular).
func (k *Core) activity() string {
	for _, h := range k.moody {
		if m := h.MoodNow(); k.mood != nil && k.mood.C.Activity[m] != "" { // a mood of the home her temperament heeds
			return m // (catalog/persona.yaml, activity: sleep and wake have a row)
		}
	}
	if k.Music != nil {
		playing, talking := k.Music.Busy()
		if talking {
			return "talking"
		}
		if playing {
			return "music"
		}
	}
	return ""
}

// temperament evaluates Nina's mood every so often (and when what the home does changes): on a
// new mood, her voice gets its prompt block (keyed "persona", between turns), the log a line and
// the dashboard her persona. Deterministic: catalog/persona.yaml and the clock decide.
func (k *Core) temperament() {
	if k.mood == nil {
		return
	}
	now := time.Unix(int64(k.Cfg.Now()), 0)
	act := k.activity()
	k.mu.Lock()
	due := k.moodAt.IsZero() || now.Sub(k.moodAt) >= k.mood.C.Every || act != k.moodAct
	if !due {
		k.mu.Unlock()
		return
	}
	first := k.moodAt.IsZero() && k.moodState.Mood == ""
	k.moodAt, k.moodAct = now, act
	if first { // once more in 30 s: the panel's pages may not have been listening yet
		k.moodAt = now.Add(30*time.Second - k.mood.C.Every)
	}
	prev := k.moodState.Mood
	st := k.mood.Eval(now, act)
	k.moodState = st
	k.mu.Unlock()
	// to Nina's own screen, every evaluation (her panel keeps the last for a page loading now)
	if l, ok := k.Voice().(interface{ Log(string, map[string]any) }); ok {
		l.Log("persona", map[string]any{"artwork": st.Artwork, "mood": st.Mood, "since": st.Since.Format(time.RFC3339),
			"moon": st.Moon, "override": st.Override})
	}
	// to Home Assistant at every evaluation, unchanged or not: a state set through its API is gone
	// after a restart until it is set again (her dashboard's card would guess by the date meanwhile)
	if k.Cfg.Publish != nil {
		go k.Cfg.Publish(st.Artwork, map[string]any{"friendly_name": "Nina's persona", "mood": st.Mood, "since": st.Since.Format(time.RFC3339),
			"moon": st.Moon, "activity": act, "temperament": st.Temperament, "icon": "mdi:drama-masks"})
	}
	if st.Mood == prev {
		return
	}
	if v := k.Voice(); v != nil {
		v.Context("persona", st.Prompt(k.mood.C))
	}
	k.herLight(st.Mood, now)
	if st.Mood != prev {
		k.Log.Append(k.Cfg.Now(), "persona", st.Mood, st.Artwork, "", map[string]any{"from": prev, "activity": act,
			"temperament": st.Temperament, "moon": st.Moon, "override": st.Override}, 1)
	}
}

// herLight tells the light's rules Nina's new mood (glow's her_glow decides), as one of the home's
// moods (the character's her_moods), between the morning's and the night's routines only: her
// mood does not wake the bedroom at night.
func (k *Core) herLight(mood string, now time.Time) {
	if len(k.moody) == 0 || k.Character == nil {
		return
	}
	if wake, sleep := k.Character.Routine["wake"], k.Character.Routine["sleep"]; wake != "" && sleep != "" {
		if hm := now.Format("15:04"); hm < wake || hm >= sleep {
			return
		}
	}
	m := mood
	if h, ok := k.Character.Her[mood]; ok {
		m = h
	}
	if _, ok := k.Character.Moods[m]; !ok {
		return // not a mood of the home's
	}
	for _, h := range k.moody {
		h.HerMood(m)
	}
}

// routineOwner is the character's routines' name in the world's schedule.
const routineOwner = "routine"

// scheduleRoutines makes the world's schedule hold the character's routines (bedtime: sleep;
// morning: wake), each a daily entry at its time (slot: the mood), and nothing else of theirs. With the routines
// package they are routines of hers like any other (her own: not the person's to forget), each a step asked of
// the scenes' card, and the entries of before go.
func (k *Core) scheduleRoutines() error {
	s := k.World.Schedule(routineOwner)
	want := map[string]string{}
	if k.Routines != nil {
		if k.Character != nil {
			for _, m := range slices.Sorted(maps.Keys(k.Character.Routine)) {
				at := k.Character.Routine[m]
				c, err := timers.CronOf(at, "daily")
				if err != nil {
					return fmt.Errorf("the character's %s routine: %w", m, err)
				}
				if err := k.Routines.Install(routines.Def{Name: m, When: routines.When{At: at, Days: "daily", Cron: c},
					Steps: []routines.Step{{Card: "home_scenes", Args: map[string]any{"intent": "MOOD", "mood": m}}}}); err != nil {
					return err
				}
			}
		}
		for _, e := range s.Entries() {
			if err := s.Cancel(e.Slot); err != nil {
				return err
			}
		}
		return nil
	}
	if k.Character != nil {
		for m, at := range k.Character.Routine {
			c, err := timers.CronOf(at, "daily")
			if err != nil {
				return fmt.Errorf("the character's %s routine: %w", m, err)
			}
			want[m] = c
		}
	}
	have := map[string]sw.Sched{}
	for _, e := range s.Entries() {
		have[e.Slot] = e
	}
	for _, m := range slices.Sorted(maps.Keys(want)) {
		if e, ok := have[m]; !ok || e.Cron != want[m] {
			if err := s.Set(sw.Sched{Slot: m, Subject: "the " + m + " routine", Cron: want[m]}); err != nil {
				return err
			}
		}
	}
	for _, m := range slices.Sorted(maps.Keys(have)) {
		if _, ok := want[m]; !ok {
			if err := s.Cancel(m); err != nil {
				return err
			}
		}
	}
	return nil
}

// due is a firing of the world's schedule, to its owner: a timer's to the timers' host (due(T) at its
// next beat), a routine's to the home.
func (k *Core) due(d sw.Sched) {
	switch d.Owner {
	case timers.Owner:
		if k.Timers != nil {
			k.Timers.Due(d.Slot)
		}
	case routineOwner:
		k.routine(d.Slot)
	case routines.Owner:
		if k.Routines != nil {
			k.Routines.Due(d.Slot)
		}
	case held.Owner:
		if k.Held != nil {
			k.Held.Due(d.Slot)
		}
	}
}

// standing is a routine's step, asked of its card as a standing request: the card's own rules decide it now, as
// they would a person's; where it comes from (which routine, which run and step, who said yes to it and in which
// turn) is kept with the call (stream routines, kind call), so "why did you do that?" reaches the routine.
func (k *Core) standing(o routines.Origin, card string, args map[string]any) (string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), k.Cfg.CallTimeout)
	defer cancel()
	k.Log.Append(k.Cfg.Now(), routines.Owner, "call", o.Routine, "", map[string]any{"origin": o, "tool": card, "args": args}, 1)
	args = maps.Clone(args)
	if args == nil {
		args = map[string]any{}
	}
	args["routine"] = o.Routine // where it comes from, for the gate and the card's own log
	if o.Consent != "" {
		args["consent"] = o.Consent
	}
	if t, ok := k.shownBy(card); ok { // it only shows something on her screens: no deed, no card's rules to ask
		delete(args, "routine")
		delete(args, "consent")
		return t.Call(ctx, args)
	}
	out := k.Home.Call(metishome.WithRole(ctx, FromStanding), card, args)
	return out.Status, out.Text
}

// RoutineShows: her tools that only show something on her screens (tasks.Tool.Shows: the forecast graph, photos,
// videos), which a routine may hold as steps beside her home's cards (the user, 2026-12-20: "Yes, let routines show
// the weather"). Given by her app once her tools are made; the others are left.
func (k *Core) RoutineShows(ts []tasks.Tool) {
	shows := map[string]tasks.Tool{}
	for _, t := range ts {
		if t.Shows && t.Call != nil {
			shows[t.Name] = t
		}
	}
	k.showsMu.Lock()
	k.shows = shows
	k.showsMu.Unlock()
}

// shownBy: the tool a routine's step names, when it is one that only shows (RoutineShows).
func (k *Core) shownBy(card string) (tasks.Tool, bool) {
	k.showsMu.Lock()
	defer k.showsMu.Unlock()
	t, ok := k.shows[card]
	return t, ok
}

// RoutineButton is her Routines card's switch or remove ("on|off|forget <id>"): asked of the routines' card as any
// request is, from the panel, the yes being the person's hand on her screen. The error is what the card shows.
func (k *Core) RoutineButton(arg string) (metishome.Outcome, error) {
	verb, id, _ := strings.Cut(strings.TrimSpace(arg), " ")
	intent := map[string]string{"on": "KEEP", "off": "OFF", "forget": "FORGET"}[verb]
	if k.Routines == nil || intent == "" || strings.TrimSpace(id) == "" {
		return metishome.Outcome{}, fmt.Errorf("routine: %q is not on, off or forget with a routine's id", arg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	o := k.Call(metishome.WithRole(ctx, FromPanel), "home_routines", map[string]any{"intent": intent, "name": strings.TrimSpace(id), "by": "the person, on her screen"})
	if o.Status != "done" {
		if o.Text == "" {
			o.Text = "the routine: " + o.Status
		}
		return o, fmt.Errorf("%s", o.Text)
	}
	return o, nil
}

// deedOf is what a call to a card is to the agency ("open door") and whether that is lasting; "" with the ontology
// off, or for what is no deed (a question).
func (k *Core) deedOf(card string, args map[string]any) (string, bool) {
	verb, _ := args["intent"].(string)
	deed, class := k.offerOf(strings.TrimPrefix(card, "home_"), verb)
	if len(deed) == 0 {
		return "", false
	}
	return deed + " " + class, k.gate.L.T.Lasting[[2]string{deed, class}]
}

// offerOf: the deed and the class a domain's verb is to her rules ("" each: none, or no rules).
func (k *Core) offerOf(domain, verb string) (deed, class string) {
	g := k.gate
	if g == nil {
		return "", ""
	}
	p := g.L.Plugins[domain]
	if p == nil {
		return "", ""
	}
	o, ok := p.Bridge.Offers[strings.ToUpper(strings.TrimSpace(verb))]
	if !ok {
		return "", ""
	}
	return o.Deed, o.Class
}

// routinesContext gives the voice the routines she keeps (its silent context, keyed "routines").
func (k *Core) routinesContext() {
	if v := k.Voice(); v != nil && k.Routines != nil {
		text := k.Routines.Summary()
		if k.World != nil { // what a routine can start on, or test: the world's own variables, by their names
			if keys, left := k.World.Watchable(80); len(keys) > 0 {
				text += "\nA routine can start on, or test, one of these (the world's variables and their readings): " + strings.Join(keys, "; ")
				if left > 0 {
					text += fmt.Sprintf("; and %d more, not listed here", left)
				}
			}
		}
		v.Context("routines", text)
	}
}

// routine turns the home to the routine's mood as a person would ask the scenes (through the
// director, with its intent route); logged as a routine (stream routine), never as the person's habit.
func (k *Core) routine(m string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), k.Cfg.CallTimeout)
		defer cancel()
		o := k.Home.Call(metishome.WithRole(ctx, FromRoutine), "home_scenes", map[string]any{"intent": "MOOD", "mood": m})
		k.Log.Append(k.Cfg.Now(), "routine", m, "", "", map[string]string{"status": o.Status, "text": o.Text}, 1)
	}()
}

// Reading is one of her narration's told chains: its sentence and the log rows it covers.
type Reading struct {
	Text           string
	SeqFrom, SeqTo int64
	Rules          []string // the rules it tells (their names, without bindings)
}

// readingFor: the newest reading about the recorded act, or "". A reading is about
// it when it covers its row and, for a rule's act, tells that rule (the Pixel, 2026-12-05: "why did you put on that
// radio station?" answered from a reading of the music's ducking that followed the station's choice).
func (k *Core) readingFor(act explain.Line) string {
	if k.Readings == nil {
		return ""
	}
	rule, _, _ := strings.Cut(act.Rule, "[")
	rs := k.Readings()
	for i := len(rs) - 1; i >= 0; i-- {
		r := rs[i]
		if strings.TrimSpace(r.Text) == "" || r.SeqFrom > act.Seq || act.Seq > r.SeqTo {
			continue
		}
		if rule != "" && !slices.Contains(r.Rules, rule) {
			continue
		}
		return strings.TrimSpace(r.Text)
	}
	return ""
}

func (k *Core) explanationSubject(question string) string {
	question = strings.TrimSpace(question)
	k.mu.Lock()
	nick := k.settings.Name // a name the people here gave her, besides the one that wakes who is here
	k.mu.Unlock()
	var addresses []string
	for _, name := range []string{k.wakeName(), nick} {
		if name != "" {
			addresses = append(addresses, "hey "+name, name)
		}
	}
	for _, address := range addresses {
		if len(question) > len(address) && strings.EqualFold(question[:len(address)], address) &&
			strings.ContainsRune(", ", rune(question[len(address)])) {
			return strings.TrimLeft(question[len(address):], ", ")
		}
	}
	return question
}

// ExplainTool is "explain yourself" as a tool: the voice's and the tasks'.
func (k *Core) ExplainTool() tasks.Tool {
	return tasks.Tool{Name: "narrate", Domain: "explain", Bound: true,
		Description: "Narrate yourself from the home's trace and its rules' comments (Metis's narrate). intent NARRATE: \"narrate\", \"explain what you did\" (focus recent: the last minutes in order), \"why did you do that?\" (focus last: only the last thing the home did and what led to it). intent SURPRISES: \"what surprised you?\": where the rules did not expect what happened, and where the loop is with it. It answers at once: say only the few words its result gives you; the explanation follows by itself, word for word, once it is ready.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"intent":   map[string]any{"type": "string", "enum": []string{"NARRATE", "SURPRISES"}},
			"focus":    map[string]any{"type": "string", "enum": []string{"last", "recent"}, "description": "NARRATE: last for \"why did you do that?\", recent for the last minutes"},
			"question": map[string]any{"type": "string", "description": "the person's question, in their words"},
			"minutes":  map[string]any{"type": "number", "description": "NARRATE recent: how far back (default 10)"}},
			"required": []string{"intent"}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			if k.Explain == nil {
				return "error", "no model to narrate with"
			}
			q, _ := args["question"].(string)
			if original := dialoguegate.PersonWords(ctx); strings.TrimSpace(original) != "" {
				q = original
			}
			intent, _ := args["intent"].(string)
			m, _ := args["minutes"].(float64)
			subject := k.explanationSubject(q)
			const noRecord = "I have nothing in my record about that."
			var act explain.Line
			switch intent {
			case "SURPRISES":
				if !k.Explain.AskedSurprise(subject) {
					// what is in her record is said as it is: "nothing in my record" with 67 open was untrue, and
					// she, believing both, took her own words for a surprise (the house, 2026-12-14: "orient yourself
					// and make investigation plan", after she had told of 67 surprises waiting)
					if n := k.Explain.OpenSurprises(); n > 0 {
						return "refused", fmt.Sprintf("Not narrated: %d surprises are open, and the person's words did not name them. Ask whether they mean the surprises; when they say so in their words, call it again.", n)
					}
					return "refused", noRecord
				}
			case "NARRATE", "":
				var found bool
				if args["focus"] == "last" {
					act, found = k.Explain.AskedAct(ctx, subject)
				} else if subject != "" {
					act, found = k.Explain.AskedRecentAct(ctx, subject, m)
				} else {
					found = true // an unqualified request for the recent trace
				}
				if !found {
					return "refused", noRecord
				}
			default:
				return "refused", noRecord
			}
			narrate := func(ctx context.Context) (string, error) {
				c, cancel := context.WithTimeout(ctx, 60*time.Second)
				defer cancel()
				switch {
				case intent == "SURPRISES":
					text, err := k.Explain.Surprises(c, q)
					k.mu.Lock()
					k.unseen = 0 // the person has heard them
					k.mu.Unlock()
					k.surprisesNow()
					return text, err
				case args["focus"] == "last":
					if r := k.readingFor(act); r != "" { // her narration told it already: at once, no model
						return r, nil
					}
					return k.Explain.WhyOf(c, q, act.Seq)
				case act.NamedSubject(subject):
					return k.Explain.WhyForRecentAct(c, q, act)
				default:
					if q == "" {
						q = "Narrate what you did, in order, and why."
					}
					return k.Explain.Explain(c, q, m)
				}
			}
			// her voice: she answers at once in a few words, and her explanation follows by itself, in full, as written
			// (the user, 2026-11-24), as her narration (a SAY line) once it is ready (the Pixel, 2026-12-05: 15 to 30 s
			// of silence while it was made, then her turn given up on)
			if d, ok := k.Voice().(interface{ Do(string, string) error }); ok {
				go func() {
					text, err := narrate(context.WithoutCancel(ctx))
					if err != nil {
						k.Explain.RecordFailure(err)
					}
					if text = strings.TrimSpace(text); text == "" { // a failed model still gives what her record holds (explain.recordText)
						text = "I could not put my explanation together this time. Ask me again in a moment."
					}
					d.Do("say", text)
				}()
				return "started", "Your explanation is being put together; it is shown and read to the person by itself as soon as it is ready, in your voice, while you stay free to talk. Now say only, at once: \"Let me look at what I did.\" (in the person's language), nothing else."
			}
			text, err := narrate(ctx) // her tasks: the explanation as the result
			if err != nil {
				k.Explain.RecordFailure(err)
				if t := strings.TrimSpace(text); t != "" { // what her record holds, without the model
					return "done", t
				}
				return "error", "I couldn't put my explanation together this time."
			}
			return "done", strings.TrimSpace(text)
		}}
}

// loadCharacter puts the home's character into the world (its priors, its curiosity) when the file
// differs from the one last loaded (the log's stream character).
func (k *Core) loadCharacter(ctx context.Context) error {
	path := k.Cfg.Character
	if path == "" {
		path = filepath.Join(k.Cfg.Root, "character.yaml")
	}
	ch, err := taste.LoadCharacter(path)
	if err != nil {
		if os.IsNotExist(err) && k.Cfg.Character == "" {
			return nil
		}
		return fmt.Errorf("the character: %w", err)
	}
	last := ""
	if e, ok, err := k.Log.Latest(ctx, "character", "loaded"); err == nil && ok {
		var x struct{ Hash string }
		if json.Unmarshal(e.Data, &x) == nil {
			last = x.Hash
		}
	}
	k.World.Dom.World().Lock()
	priors := len(k.World.Dom.World().Taste.Priors)
	k.World.Dom.World().Unlock()
	k.Character = ch
	if k.Music != nil {
		k.Music.Moods = ch.MoodTags("station")
	}
	for _, h := range k.moody {
		h.SetMoods(ch.MoodTags(h.MoodKind()))
	}
	if last == ch.Hash && (priors > 0 || len(ch.Priors) == 0) {
		return nil // loaded, and still in the world
	}
	for _, ev := range ch.Events(k.Cfg.Now()) {
		if _, err := k.World.Apply(ev); err != nil {
			return fmt.Errorf("the character: %w", err)
		}
	}
	k.Log.Append(k.Cfg.Now(), "character", "loaded", "", "", map[string]any{"hash": ch.Hash, "path": path, "priors": len(ch.Priors)}, 1)
	return nil
}

// Floor is the voice's floor machine's state (fsttm: USER, SYSTEM, FREEu, FREEs): whether anyone holds it, for her
// temperament (the music no longer goes down under it: the dialogue's Hush stops it, music/hush.go).
func (k *Core) Floor(to string) {
	if k.Music != nil {
		k.Music.Talking(to == "USER" || to == "SYSTEM")
	}
}

// SetVoice gives the core its voice (the dialogue is made after the core: its tools are the core's).
// Presence is the radar's reading (the Pi's LD2410C, fsttm-live cmd/radar: sensor.nina_viewer).
type Presence struct {
	Present, Near, InReach bool
	Distance               float64 // metres
	Trend                  string  // approaching | departing | still
}

// Presence takes the radar's reading (the user, 2026-11-25: presence and distance): her loudness
// follows the distance; on a change (someone arrives, comes near, leaves) the voice and the tasks
// get a line of context and the log a line; someone stepping up within reach of the screen and
// near (1.5 m) wakes her for the follow-up, so they can simply talk (anyone farther, passing
// through the room, does not: awake, the microphone's audio goes to the cloud).
func (k *Core) Presence(p Presence) {
	if p.Present {
		k.Viewer(p.Distance)
	} else if r, ok := k.Voice().(interface{ SetReach(float64) }); ok {
		r.SetReach(0) // nobody: her voice carries to the bubble's edge, as the person set it
	}
	k.mu.Lock()
	prev := k.presence
	k.presence, k.presenceSeen = p, true
	k.nobodyNear.Store(!p.Near)
	empty := k.emptySince
	if !p.Present && prev.Present {
		k.emptySince = k.Cfg.Now()
	}
	k.mu.Unlock()
	if p.Present == prev.Present && p.Near == prev.Near {
		return
	}
	line := "presence: nobody is in front of the screen"
	kind := "left"
	switch {
	case p.Present && p.Near:
		line, kind = fmt.Sprintf("presence: someone is at the screen, %.1f m away (%s)", p.Distance, p.Trend), "near"
	case p.Present:
		line, kind = fmt.Sprintf("presence: someone is in the room, %.1f m from the screen (%s)", p.Distance, p.Trend), "arrived"
	}
	if kind == "left" { // what was said of "me" was said of whoever was here
		k.leftHere()
	}
	k.Observe("presence", line)
	k.Log.Append(k.Cfg.Now(), "presence", kind, "", "", map[string]any{"distance": p.Distance, "trend": p.Trend, "near": p.Near}, 1)
	if l, ok := k.Voice().(interface{ Log(string, map[string]any) }); ok { // to her screens (the activity card)
		l.Log("presence", map[string]any{"kind": kind, "distance": p.Distance, "trend": p.Trend})
	}
	if p.Present && !prev.Present {
		k.greet(empty)
		k.sayKept("somebody came in") // what was kept for somebody (stock.go)
		k.loopSayKept("somebody came in")
	}
	if p.Near && !prev.Near && p.Trend != "departing" {
		if d, ok := k.Voice().(interface{ Do(string, string) error }); ok {
			k.wake(d)
		}
	}
}

// wake: someone stepped up to the screen. She wakes; when that woke her (she was asleep) and Cfg.Engage is set, the
// wake holds only if someone speaks to her (a sound that may be speech, a typed line) within it: otherwise she sleeps
// again (the user, 2026-12-03: "give her 10 seconds to engage in conversation. If not, she goes back to sleep"). Her
// own sleep ends the watch. Her events are published as they happen, so the wake's own "attention" is in ev when Do returns.
func (k *Core) wake(d interface{ Do(string, string) error }) {
	sub, ok := k.Voice().(interface {
		Subscribe() (<-chan map[string]any, func())
	})
	if !ok || k.Cfg.Engage <= 0 {
		d.Do("wake", "")
		return
	}
	ev, stop := sub.Subscribe()
	d.Do("wake", "")
	woke := false
	for drained := false; !drained; {
		select {
		case e := <-ev:
			if e["ev"] == "attention" && e["awake"] == true {
				woke = true
			}
		default:
			drained = true
		}
	}
	if !woke { // awake already: her dialogue keeps her as it does
		stop()
		return
	}
	go func() {
		defer stop()
		t := time.NewTimer(k.Cfg.Engage)
		defer t.Stop()
		for {
			select {
			case e, ok := <-ev:
				if !ok {
					return
				}
				switch e["ev"] {
				case "vad_start", "turn", "typed", "sleep":
					return // spoken to (or asleep already)
				case "attention":
					if e["awake"] == false {
						return
					}
				}
			case <-t.C:
				d.Do("sleep", "")
				k.Log.Append(k.Cfg.Now(), "presence", "unengaged", "", "", map[string]any{"after": k.Cfg.Engage.String()}, 1)
				if l, ok := k.Voice().(interface{ Log(string, map[string]any) }); ok {
					l.Log("presence", map[string]any{"kind": "unengaged", "after": k.Cfg.Engage.String()})
				}
				return
			}
		}
	}()
}

// Viewer is the person's distance: her voice's loudness follows it, closer quieter. With the
// room calibrated (fsttm-live scripts/calib, audio.level) she is aimed at them, within the
// bubble the person set; otherwise about 0.6 at 0.9 m, 1 at 1.5 m, 1.6 from 2.4 m.
func (k *Core) Viewer(distance float64) {
	if distance <= 0 {
		return
	}
	if r, ok := k.Voice().(interface {
		SetReach(float64)
		Calibrated() bool
	}); ok && r.Calibrated() {
		r.SetReach(distance)
		return
	}
	g, ok := k.Voice().(interface{ SetGain(float64) })
	if !ok {
		return
	}
	g.SetGain(math.Max(.6, math.Min(1.6, distance/1.5)))
}

func (k *Core) SetVoice(v Voice) {
	k.mu.Lock()
	k.voice = v
	k.mu.Unlock()
	if v != nil {
		v.Context("pointing", nothingBeforeLine) // nothing is before them yet (attention.go)
	}
	k.timersContext()
	go func() { time.Sleep(5 * time.Second); k.surprisesNow(); k.loadSettings(context.Background()) }() // to her screens
}

func (k *Core) Voice() Voice {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.voice
}

// Run beats the home's rules until ctx ends.
func (k *Core) Run(ctx context.Context, beat time.Duration) {
	if beat <= 0 {
		beat = time.Second
	}
	tk := time.NewTicker(beat)
	defer tk.Stop()
	go k.senseRun(ctx)                                  // the world's changes to her rules, as the world tells them (core/sensing.go)
	if wb := k.Cfg.WorldBeat; k.Home != nil && wb > 0 { // the world's own clock: its settle, whatever the rules are doing
		go func() {
			wt := time.NewTicker(wb)
			defer wt.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-wt.C:
					k.Home.Settle()
				}
			}
		}()
	}
	for {
		select {
		case <-ctx.Done():
			if k.World != nil {
				k.World.Checkpoint(k.Cfg.Now())
				k.World.Snapshot(k.Cfg.Now()) // the next start restores it; the world events before it go
			}
			return
		case <-tk.C:
			k.confirmLapse() // a question nobody answered in time (confirm.go)
			k.homeBeat()
			go k.memberBeat() // under rules.keep: what waits, and the deeds that have had their time (member.go); off this
			go k.againBeat()  // under rules.keep: what her rules said once, its span over (again.go)
			// goroutine: a deed it carries is a call her home answers in a beat
			k.clock()
			k.dndSync(false)
			k.temperament()
		}
	}
}

func (k *Core) homeBeat() {
	if k.Home == nil {
		return
	}
	k.Home.Beat()
	k.checkMachine()
	if k.Tasks != nil && !k.loop.started { // her first beat with tasks: the pursuits that stood before a restart (pursuit.go)
		k.loop.started = true
		go k.pursuitsAtStart()
	}
	k.publishCards()  // her director's open choices and her plan's ways (core/ways.go)
	k.loopGoingRead() // what goes on, for her rules' readings; a new occurrence beside another is an edge (core/loop.go)
	k.loopShow()      // what stands of what was said and concluded, for her context (core/loop.go)
	k.stockPart()     // the day's part turned: the supplies' stock looked at again (core/stock.go)
}

func (k *Core) reasoning(r metishome.Reasoning) {
	adapterFailure := r.Kind == "error" || display.AdapterFailure(r.Status)
	if adapterFailure {
		text := r.Text
		if text == "" && r.Kind != "error" {
			text = r.Line
		}
		r.Text = display.Failure(text)
		if r.Kind == "error" || r.Text != text || display.Diagnostics(r.Line) {
			if r.Line != r.Text {
				k.Log.Diagnostic(k.Cfg.Now(), "core", "reasoning:"+r.Domain, r.Line)
			}
			if text != "" && text != r.Line && r.Text != text {
				k.Log.Diagnostic(k.Cfg.Now(), "core", "reasoning:"+r.Domain, text)
			}
			r.Line = r.Text
		}
	}
	d := map[string]any{"line": r.Line, "status": r.Status, "text": r.Text}
	// the rule that fired, as the member's reply names it (its ref: seq, beat, event): what "why?" sends the
	// model, the fired rules only, and what the narration links each sentence to (narration, 2026-12-01)
	var ref struct {
		Event     string
		Seq, Beat *int
		Run       string // the shell's run: a row number means something only in its run (the why-cone)
	}
	if b, err := json.Marshal(r.Reply["ref"]); err == nil && json.Unmarshal(b, &ref) == nil && ref.Event != "" {
		if adapterFailure && display.Diagnostics(ref.Event) {
			k.Log.Diagnostic(k.Cfg.Now(), "core", "rule reference:"+r.Domain, ref.Event)
			ref.Event, _, _ = strings.Cut(ref.Event, "[")
			if display.Diagnostics(ref.Event) {
				ref.Event = ""
			}
		}
		d["rule"] = ref.Event
		if ref.Seq != nil {
			d["seq"] = *ref.Seq
		}
		if ref.Beat != nil {
			d["beat"] = *ref.Beat
		}
		if ref.Run != "" {
			d["run"] = ref.Run
		}
	}
	k.Log.Append(k.Cfg.Now(), "reasoning", r.Kind, r.Domain, "", d, 1)
	if k.lateReasoning(r) {
		return // the outcome of a request of the person's that her voice left pending: said to them (late.go)
	}
	if !adapterFailure && k.loopAdvice(r, ref.Event) {
		return // a domain's own advice is an idea of hers: her director says what becomes of it (core/loop.go)
	}
	k.View.Deliver(view.Line{Source: view.Rules, Domain: r.Domain, Kind: r.Kind, Text: r.Line})
}

func (k *Core) tick(kind string, f map[string]any) {
	switch kind {
	case "tick-director", "tick-relay", "tick-card", "tick-said", "tick-intent-bypass", "tick-choice":
		k.Log.Append(k.Cfg.Now(), "tick", kind, "", "", f, 1)
	case "gate", "tick-question", "tick-held":
		// the gate's own rows (what it turned back, held, or could not ask), and the questions its director was asked:
		// with the gate only, in a stream of their own (never "call", which is the person's habits)
		k.Log.Append(k.Cfg.Now(), "ontology", kind, "", "", f, 1)
	}
	if kind == "tick-relay" && f["what"] == "goal" && k.Tasks != nil {
		// a scene's wish routed to a package: a task that used the planner has reached it too
		for _, src := range []string{"scenes"} {
			k.Tasks.Routed(src, fmt.Sprint(f["domain"]))
		}
	}
}

var ages = regexp.MustCompile(`just now|\d+ (min|h|d) ago`)

func ageWord(s float64) string {
	switch {
	case s < 90:
		return "just now"
	case s < 600:
		return "a few min ago"
	case s < 3600:
		return "over 10 min ago"
	case s < 86400:
		return fmt.Sprintf("%.0f h ago", s/3600)
	}
	return fmt.Sprintf("%.0f d ago", s/86400)
}

// project gives the voice, and the tasks that named what they are about, the world's lines when
// what they say or their confidence's level changes (the quantized port).
func (k *Core) project(lines []sw.Line) {
	var out []view.Line
	k.mu.Lock()
	for _, l := range lines {
		if changed, _ := k.port.Step(l); !changed { // a new value or confidence level only
			continue
		}
		out = append(out, view.Line{Source: view.World, Key: l.Key, Env: l.Stream == "env",
			Text: ages.ReplaceAllString(l.Text, ageWord(l.Age))})
	}
	k.mu.Unlock() // the port asks for the voice, under the core's lock
	for _, l := range out {
		k.View.Deliver(l)
	}
}

// Observe is an integration's line that changed (its key: the entity): the voice's silent context
// and the tasks that named what it is about.
func (k *Core) Observe(key, line string) {
	k.View.Deliver(view.Line{Source: view.Service, Key: key, Text: line})
}

// WorldLines are the world's environment lines now (a task's TransformContext), then the
// integrations' and what the timers hold.
func (k *Core) WorldLines() []string {
	out := []string{"now: " + time.Unix(int64(k.Cfg.Now()), 0).Format("Mon 2 Jan 2006 15:04")}
	for _, l := range k.ToldLines() {
		out = append(out, "told: "+l)
	}
	for _, l := range k.nearLines() {
		out = append(out, "presence: "+l)
	}
	if k.World != nil {
		for _, l := range k.World.Dom.Lines(k.Cfg.Now()) {
			if l.Stream == "env" {
				out = append(out, ages.ReplaceAllString(l.Text, ageWord(l.Age)))
			}
		}
	}
	if k.Observed != nil {
		out = append(out, k.Observed()...)
	}
	if k.Timers != nil {
		out = append(out, k.Timers.Summary())
	}
	if l := k.itLine(); l != "" { // what a touch put before them (core/attention.go)
		out = append(out, l)
	}
	return out
}

// Call is a card call (the voice's, a task's): the rules' outcome; one they answered done is the
// person's habit, kept in the log (stream call) for "again" and "the usual".
func (k *Core) Call(ctx context.Context, tool string, args map[string]any) metishome.Outcome {
	if k.Home == nil {
		return metishome.Outcome{Status: "refused", Text: "Home controls are unavailable. See the premises status in Settings."}
	}
	args = k.soleIntent(tool, args)
	if out, split := k.byKinds(ctx, tool, args); split { // a deed over kinds: asked for each class it names (kinds.go)
		return out
	}
	if tool == "home_routines" && k.Routines != nil { // what its words name, before the rules answer from it
		if in, _ := args["intent"].(string); strings.EqualFold(strings.TrimSpace(in), "KEEP") && args["by"] == nil {
			args = maps.Clone(args) // whose yes it is, and the words it was said in: kept with the routine
			args["by"], args["turn"] = "the person", k.lastSaid(ctx)
		}
		k.Routines.Before(args)
		out := k.Home.Call(ctx, tool, args)
		if why := k.Routines.Why(); why != "" && out.Status == "refused" {
			out.Text = strings.TrimSpace(out.Text + " (" + why + ")")
		} else if told := k.Routines.Told(args); told != "" && out.Status == "done" {
			out.Text = strings.TrimSpace(out.Text + " " + told) // the routine itself, for her to say in her own words
		}
		return out
	}
	if msg := timers.Check(tool, args); msg != "" { // what the rules would take a slot for, and guess the rest
		in, _ := args["intent"].(string)
		// what the person's own words say of it: for a REPEAT only (a once-only alarm must not become a daily one)
		if words := k.lastSaid(ctx); words != "" && strings.EqualFold(in, "REPEAT") {
			if at, every := timers.Suggest(words); at != "" {
				msg += fmt.Sprintf(" The person said %q: call home_timers with intent REPEAT, at %q", words, at)
				if every != "" {
					msg += fmt.Sprintf(", every %q", every)
				}
				msg += "."
			}
		}
		return metishome.Outcome{Status: "error", Text: msg}
	}
	if o, missing := goalMissing(tool, args); missing {
		return o
	}
	if o, missing := k.toldMissing(tool, args, dialoguegate.PersonWords(ctx)); missing {
		return o
	}
	from := k.Log.Last()
	var wrote <-chan agenda.Write // the agenda's write, once it is done: what the calendar or the list answered
	if tool == "home_agenda" && k.Agenda != nil {
		c, stop := k.Agenda.Next()
		defer stop()
		wrote = c
	}
	ctx, late := k.lateExpect(ctx, firstNonEmpty(dialoguegate.PersonWords(ctx), k.lastSaid(ctx)))
	o := k.lateCalled(late, k.Home.Call(ctx, tool, args))
	if o.Status == "done" && wrote != nil {
		o = k.agendaTold(ctx, o, wrote)
	}
	if o.Status == "refused" || o.Status == "failed" { // a device her rules refused because its plugin is down: why
		why := k.unwellWords(ctx, from)
		if why == "" {
			why = k.subjectUnwell(strings.TrimPrefix(tool, "home_"))
		}
		if why != "" {
			o.Text = strings.TrimSpace(o.Text + " " + why)
		}
	}
	if o.Status == "done" && args["manner"] == "while" { // done for a while: what takes it back is kept, for its time
		o.Text = strings.TrimSpace(o.Text + " " + k.owe(ctx, tool, args))
	}
	if o.Status == "done" {
		if k.Timers != nil { // her timers' own: what is set now, with its time left
			o.Text = strings.TrimSpace(o.Text + " " + k.Timers.Told(tool))
		}
		if bad, failed := k.keepDone(ctx, from, tool, args); failed {
			return bad
		}
	}
	if o.Status == "error" {
		k.Log.Diagnostic(k.Cfg.Now(), "core", tool, o.Text)
		if q := k.unplacedText(tool, args, o.Unplaced); q != "" { // what was not placed goes with it, for her own deeds' callers
			return metishome.Outcome{Status: "refused", Text: q, Unplaced: o.Unplaced}
		}
		// The runtime uses this status for protocol and mapper errors. The
		// authored domain refusals and provider outcomes carry their own text.
		return metishome.Outcome{Status: o.Status, Text: display.Failed}
	}
	if text := display.Result(o.Status, o.Text); text != o.Text {
		k.Log.Diagnostic(k.Cfg.Now(), "core", tool, o.Text)
		o.Text = text
	}
	if k.NoDeed(tool, args) { // nothing was sent to the house, and a question is no habit
		return o
	}
	if o.Status == "done" && k.commanded(ctx, from) { // the house was told; a reading confirms it (B01-C02)
		o.Text += " (" + SentNote + ")"
	}
	if o.Status == "done" && tool != "home_habits" {
		hc := habits.Call{Tool: tool, Args: args, At: k.Cfg.Now()}
		k.Log.Append(hc.At, "call", strings.TrimPrefix(tool, "home_"), "", "", hc, 1)
		if k.Habits != nil {
			k.Habits.Add(hc)
		}
	}
	return o
}

// agendaWait: how long her answer waits for the calendar or the list (the host's own calls: 15 s each, a list's removal
// two of them).
var agendaWait = 32 * time.Second

// agendaTold: a done agenda request as the calendar or the list answered it (nina-controller, 2026-12-13: she said
// "I take it off my calendar" while Google had declined it, and the failure came later as a note her voice filtered). A
// write not answered in agendaWait: done, as asked, and her log says so.
// agendaAsks: how long the rule of the agenda host's refusal is waited for (a beat or two).
const agendaAsks = 3 * time.Second

func (k *Core) agendaTold(ctx context.Context, o metishome.Outcome, wrote <-chan agenda.Write) metishome.Outcome {
	select {
	case w := <-wrote:
		status, text := k.Agenda.Told(w)
		if w.Err != "" {
			k.Log.Diagnostic(k.Cfg.Now(), "core", "home_agenda", w.Kind+" "+w.Target+": "+w.Err)
		}
		if status == "" {
			return o
		}
		return metishome.Outcome{Status: status, Text: text}
	case <-ctx.Done():
	case <-time.After(agendaWait):
	}
	k.Log.Diagnostic(k.Cfg.Now(), "core", "home_agenda", "no answer from the calendar or list yet: said as asked")
	return o
}

// askedAgain: a card's refusal made by a rule that asks the person for a slot of the card (its intent.yaml's asks:
// {rule: slot}) lets her voice call again with what the person already said, naming the slot (Pascal, 2026-12-13:
// "remove all of them, every one of them" came with no scope, and she asked the person again). Which rule made it is
// read from her log, never from the sentence's words (nina-controller: a sentence reworded, or in another language,
// changes nothing). wait: how long a rule fired after the answer is looked for (the agenda's refusals are its host's,
// whose rule fires on the beat after).
func (k *Core) askedAgain(ctx context.Context, pkg string, from int64, o metishome.Outcome, wait time.Duration) metishome.Outcome {
	if o.Status != "refused" || k.Log == nil {
		return o
	}
	asks := k.asksOf(pkg)
	if len(asks) == 0 {
		return o
	}
	until := time.Now().Add(wait)
	for {
		if slot := k.askingRule(ctx, from, asks); slot != "" {
			o.Text = strings.TrimSpace(o.Text) + " (" + CallAgainWith(slot) + ")"
			return o
		}
		if !time.Now().Before(until) {
			return o
		}
		select {
		case <-ctx.Done():
			return o
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// CallAgainWith is what her voice is told with a rule's question for slot.
func CallAgainWith(slot string) string {
	return fmt.Sprintf("The rules ask for %s: if the person already said it, call again now with %s; ask them only if "+
		"they have not said it.", slot, slot)
}

// askingRule: the slot asked for by a rule that fired since from, of those asks names; "" none.
func (k *Core) askingRule(ctx context.Context, from int64, asks map[string]string) string {
	slot := ""
	k.Log.Read(ctx, from, func(e nlog.Event) error { // the events after from
		var r struct{ Rule string }
		if slot != "" || json.Unmarshal(e.Data, &r) != nil {
			return nil
		}
		name, _, _ := strings.Cut(r.Rule, "[")
		slot = asks[name]
		return nil
	}, "reasoning")
	return slot
}

// asksOf: a package's rules that ask the person for a slot of its card (intent.yaml asks: {rule: slot}): an installed
// package's from its own folder, a home package's from the catalog's domains.
func (k *Core) asksOf(pkg string) map[string]string {
	k.pk.mu.Lock()
	dir, ok := k.pk.dirs[pkg]
	k.pk.mu.Unlock()
	if !ok {
		dir = filepath.Join(k.Cfg.Root, "domains", pkg)
	}
	b, err := os.ReadFile(filepath.Join(dir, "intent.yaml"))
	if err != nil {
		return nil
	}
	var spec struct {
		Asks map[string]string `yaml:"asks"`
	}
	if yaml.Unmarshal(b, &spec) != nil {
		return nil
	}
	return spec.Asks
}

// soleIntent: a card with one intent only takes it when the voice leaves it out (Pascal, 2026-12-13: "stop following
// the BBC News feed" came to home_escalate with a goal and no intent, and failed as "the call needs an intent"); a card
// of several intents is never guessed for.
func (k *Core) soleIntent(tool string, args map[string]any) map[string]any {
	if in, _ := args["intent"].(string); strings.TrimSpace(in) != "" {
		return args
	}
	for _, t := range k.Home.Tools() {
		if t.Function.Name != tool {
			continue
		}
		props, _ := t.Function.Parameters["properties"].(map[string]any)
		intent, _ := props["intent"].(map[string]any)
		var only []string
		switch e := intent["enum"].(type) {
		case []string:
			only = e
		case []any:
			for _, v := range e {
				if s, ok := v.(string); ok {
					only = append(only, s)
				}
			}
		}
		if len(only) != 1 {
			return args
		}
		args = maps.Clone(args)
		if args == nil {
			args = map[string]any{}
		}
		args["intent"] = only[0]
		return args
	}
	return args
}

// SentNote is for the voice model only: a call that switched a device is asked, not done, until a reading confirms it
// (B01-C02). ToolResult moves it out of the text her screens show (the user, 2026-11-30: the popup showed it).
const SentNote = "Sent to the device: not confirmed until it reports back. Say it was asked, not that it runs."

// ToolResult is a tool's answer as the voice model receives it and her log keeps it: the person-facing text, and
// apart from it the model's note (SentNote), which her popups and cards never show.
func ToolResult(status, text string) map[string]any {
	r := SaysWhatBecame(map[string]any{"status": status, "text": text})
	if i := strings.Index(text, " ("+SentNote+")"); i >= 0 {
		r["text"] = text[:i] + text[i+len(SentNote)+3:]
		r["note"] = SentNote
	}
	return r
}

// WaitingField, WaitingWords: a result that waits on the person (a card asked, a yes awaited) says beside its words
// what is done of it: nothing yet. Its words said "Not done yet", and her voice still said "I have drafted the email.
// Which address…" (case 9, the office harness, 2026-12-18, the which-Erin card). NotDoneWords: one that did not
// happen (refused, failed, an error) says nothing came of it (F7, the harness, 2026-12-19: a mail draft to "it",
// refused, then "I have drafted the email"; a removal refused, then "Okay, it's been removed from your calendar").
const (
	WaitingField = "done"
	WaitingWords = "nothing yet: it waits on the person. Say only what it asks them; never say or imply it is done"
	NotDoneWords = "nothing: this call did not happen. Never say or imply that it did; say what its text says"
)

// SaysWhatBecame: the one place a result's status is told beside its words, for every tool her voice calls (app
// gateTools; ToolResult): waiting on the person, or not done at all. A done result is left as it is. → r.
func SaysWhatBecame(r map[string]any) map[string]any {
	if r == nil {
		return r
	}
	switch o := (metishome.Outcome{Status: fmt.Sprint(r["status"])}); {
	case o.Pending():
		r[WaitingField] = WaitingWords
	case o.Failed():
		r[WaitingField] = NotDoneWords
	}
	return r
}

// commanded: whether the world took a device command since log row FROM (a call that switched something).
func (k *Core) commanded(ctx context.Context, from int64) bool {
	found := false
	_ = k.Log.Read(ctx, from, func(e nlog.Event) error { // the events after from (Read takes seq > from)
		if e.Kind == "command" || e.Kind == "act" { // a slot package's command, a subject package's deed (its orders)
			found = true
		}
		return nil
	}, "world")
	return found
}

// OntologyOf: her ontology's source folder for the catalog at root, as she finds it with no ontology configured
// (ontologyOf); "": none. A bound premises' composition is built and checked against it (app binding.go).
func OntologyOf(root string) string { return ontologyOf(Config{Root: root}) }

// ontologyOf finds the ontology's source folder: the config's own; else the one in the catalog's domains (a bound
// premises' workspace carries its own); else the one beside the catalog's domains (nina-narratives' ontology/,
// the catalog's domains being its devices/). "": none.
func ontologyOf(c Config) string {
	has := func(d string) bool {
		_, err := os.Stat(filepath.Join(d, "ontology.llp"))
		return err == nil
	}
	if c.Ontology != "" {
		return c.Ontology
	}
	domains := filepath.Join(c.Root, "domains")
	if d := filepath.Join(domains, "ontology"); has(d) {
		return d
	}
	if real, err := filepath.EvalSymlinks(domains); err == nil {
		if d := filepath.Join(filepath.Dir(real), "ontology"); has(d) {
			return d
		}
	}
	return ""
}

// deviceKinds: a home tool that switches devices of one kind, and that kind in her home's map (the user,
// 2026-12-14: "home media and lights should enter the context only when such device is discovered from Home
// Assistant"; Pascal's voice called the TV's tool in a home with none). Its card in her charter goes with it (cardsHad).
var deviceKinds = map[string]string{"air": "units", "lights": "lights", "glow": "lights", "media": "tvs"}

// undiscovered: the device kinds of deviceKinds her home's map has none of. A map with no room yet (before any
// discovery, a fresh house: the catalog's empty one) or none at all: nil, every tool kept until there is one.
func (k *Core) undiscovered() map[string]bool {
	path := k.Cfg.Map
	if path == "" {
		path = filepath.Join(k.Cfg.Root, "world", "home.map.json")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	if rooms, _ := m["rooms"].(map[string]any); len(rooms) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, kind := range deviceKinds {
		switch v := m[kind].(type) {
		case map[string]any:
			out[kind] = len(v) == 0
		case []any:
			out[kind] = len(v) == 0
		default:
			out[kind] = true
		}
	}
	return out
}

// sharedOnce: a description several of a tool's arguments share (a package's slots in one group: routines' moment,
// at, every, on, to, from, held, minutes, offset) said once, on the first by name; the others point to it. Measured
// 2026-12-14 (the user: "please check tokens they occupy"): home_routines repeated one 600-character text on eight
// arguments, about 4 800 characters of her home's tools, on every call of both her minds.
func sharedOnce(params map[string]any) map[string]any {
	props, ok := params["properties"].(map[string]any)
	if !ok {
		return params
	}
	names := slices.Sorted(maps.Keys(props))
	first := map[string]string{}
	var p map[string]any
	for _, n := range names {
		arg, ok := props[n].(map[string]any)
		if !ok {
			continue
		}
		d, _ := arg["description"].(string)
		if len(d) < 80 {
			continue
		}
		if f, ok := first[d]; ok {
			if p == nil {
				p = maps.Clone(props)
			}
			a := maps.Clone(arg)
			a["description"] = "see `" + f + "`"
			p[n] = a
			continue
		}
		first[d] = n
	}
	if p == nil {
		return params
	}
	out := maps.Clone(params)
	out["properties"] = p
	return out
}

// HomeTools are the home's cards as a task's tools.
func (k *Core) HomeTools() []tasks.Tool { return k.HomeToolsFrom(FromVoice) }

// HomeToolsFrom: the same, for a caller of another kind (gate.go).
func (k *Core) HomeToolsFrom(from string) []tasks.Tool {
	if k.Home == nil {
		return nil
	}
	var out []tasks.Tool
	none := k.undiscovered()
	for _, t := range k.Home.Tools() {
		name := t.Function.Name
		if name == "home_escalate" && !k.Cfg.Escalate { // the redesign's step 6, off: the voice keeps delegate
			continue
		}
		if kind, ok := deviceKinds[strings.TrimPrefix(name, "home_")]; ok && none[kind] { // no such device here
			continue
		}
		description := t.Function.Description
		params := withIt(sharedOnce(t.Function.Parameters))
		if name == "home_escalate" { // its goal's words carry "it" (goalWithIt); the hand-over takes no thing
			params = sharedOnce(t.Function.Parameters)
		}
		out = append(out, tasks.Tool{Name: name, Description: description, Parameters: params,
			Domain: strings.TrimPrefix(name, "home_"),
			Bound:  true, // her rules are asked, with the force of the turn (below)
			Call: func(ctx context.Context, args map[string]any) (string, string) {
				// "cancel it": what is before them, as her rules say (core/attention.go homeIt)
				args, itAsk := k.homeIt(strings.TrimPrefix(name, "home_"), args)
				if itAsk != "" {
					return "refused", itAsk
				}
				// the force of the turn goes with the request: the agency says what becomes of a deed that was only
				// mentioned (a task's call carries its delegating turn's already, from the gate)
				if s := dialoguegate.SaidOf(ctx); s.Force != "" {
					args = maps.Clone(args)
					args["force"] = s.Force
					if s.Quote != "" { // where a request's reading comes from (dialogue: requested | unquoted)
						args["quote"] = s.Quote
					}
				}
				// for a while: the manner of the request, for the agency (what is owed when the time is up); a length the
				// call carries in a slot of its own (a timer's minutes) is that slot's, never a while
				args = timers.Length(name, args) // a countdown's length given only as a while is its own
				if ownLength(args) {
					args = maps.Clone(args)
					delete(args, "for_minutes")
				}
				if m, ok := forMinutes(args); ok {
					args = maps.Clone(args)
					args["manner"], args["for_minutes"] = "while", m
				} else if args["for_minutes"] != nil || args["manner"] != nil {
					args = maps.Clone(args)
					delete(args, "for_minutes")
					delete(args, "manner") // the manner is never the model's to name
				}
				// a slot whose words call things of the home (its card's {calls: home}): each part one thing, or all
				// one plural calls, else the card's question; on a verb it does not go with, it is dropped
				check, msg := "slot calls", ""
				if a, refusal := k.slotCalls(name, args); refusal != "" {
					msg = refusal
				} else {
					args = a
				}
				if msg != "" {
					dialoguegate.RecordToolVerdict(ctx, check, dialoguegate.Clarify, msg, true)
					k.Log.Append(k.Cfg.Now(), "gate", "verdict", "", "", map[string]any{
						"tool": name, "outcome": dialoguegate.Clarify, "reason": msg, "enforced": true, "check": check,
					}, 1)
					return "refused", msg
				}
				// her own task (a search, a wish's acting task) starts no other task: its steps are her rules' to count,
				// and one started from it would run beside them, uncounted (localhost, 2026-12-11: a noise wish's task
				// called home_escalate as nina and it was done)
				if name == "home_escalate" && (ctx.Value(herOwnTask{}) != nil || ctx.Value(loopSearching{}) != nil) {
					return "refused", "Your own task starts no other: go on with the home's tools, or end with one line, what you found."
				}
				if name == "home_escalate" { // the person's bare words keep their "it" (attention.go goalWithIt)
					if g, _ := args["goal"].(string); g != "" {
						if w := k.goalWithIt(g, dialoguegate.PersonWords(ctx)); w != g {
							args = maps.Clone(args)
							args["goal"] = w
						}
					}
				}
				c, cancel := context.WithTimeout(ctx, k.Cfg.CallTimeout)
				defer cancel()
				role := from
				if ctx.Value(herOwnTask{}) != nil { // a wish's acting task (pursuit.go): each call is her own idea, and
					role = FromHerTask // a deed of it done is the round's gain (gate.go rulesAsking.Done)
				}
				at := k.Log.Last()
				o := k.Call(metishome.WithRole(c, role), name, args)
				var wait time.Duration
				if name == "home_agenda" && k.Agenda != nil { // its refusal is the host's: the rule fires the beat after
					wait = agendaAsks
				}
				o = k.askedAgain(c, strings.TrimPrefix(name, "home_"), at, o, wait)
				return o.Status, o.Text
			}})
	}
	out = append(out, k.homeReadTool()) // a read, answered from her world: no deed (read.go)
	if k.subjectHome {
		out = append(out, k.homeFindTool()) // the home discovered again, at the person's word (rediscover.go)
	}
	return append(out, k.PackageTools(from)...) // installed plugins' own rules' cards (packages.go)
}

// Recall is the episodes' search as a task's tool (what was said and done before).
func (k *Core) Recall() tasks.Tool {
	return tasks.Tool{Name: "recall", Domain: "memory", Bound: true, Description: "Search what was said and played before (what the person said, what you answered, " +
		"the stations that played; kept across restarts): the key words to find (a name, a day, a thing: \"Friday\", " +
		"\"plumber\"), any of them; the most recent first. For the person's taste and the last music, memory.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string", "description": "the key words to look for"}},
			"required": []any{"query"}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			q, _ := args["query"].(string)
			fq := ftsQuery(q)
			if fq == "" {
				return "error", "say the key words to look for (a name, a day, a thing)"
			}
			eps, err := k.Log.Recall(ctx, fq, 12)
			if err != nil {
				k.Log.Diagnostic(k.Cfg.Now(), "core", "recall", err.Error())
				return "error", "I couldn't search my memory this time."
			}
			said := k.lastSaid(ctx) // the question itself (now or asked before) is no answer to it
			var b strings.Builder
			n, seen := 0, map[string]bool{}
			for _, e := range eps {
				if n == 6 {
					break
				}
				text := strings.TrimSpace(e.Text)
				who := e.Whose()
				if said != "" && strings.EqualFold(text, strings.TrimSpace(said)) || seen[who+text] {
					continue // a turn is indexed as typed and as heard: one line
				}
				seen[who+text] = true
				fmt.Fprintf(&b, "%s, %s%s\n", time.Unix(int64(e.At), 0).Format("Mon 2 Jan 15:04"), who, text)
				n++
			}
			if n == 0 {
				return "done", "nothing found"
			}
			return "done", strings.TrimSpace(b.String())
		}}
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, p[2:])
	}
	return p
}

// openCognition: when the composition the catalog links to has the cognition's members (nina-narratives'
// workspaces/live, the redesign's W4), their world host: the conversation's edges (the report verbs, the floor at
// a conversation's start) to the members that take them, their say as her voice's note, the slots' words kept in
// the log and restored from it.
func (k *Core) openCognition(ctx context.Context, c *Config, hosts *map[string]metishome.HostSpec) error {
	specs := compositionSpecialists(filepath.Join(c.Root, "domains", "composition.yaml"))
	has := false
	for _, m := range specs {
		if slices.Contains(cognition.Members, m) {
			has = true
		}
	}
	if !has {
		return nil
	}
	cw, err := cognition.Open(c.Root, specs)
	if err != nil {
		return fmt.Errorf("the cognition: %w", err)
	}
	c.Log.Read(ctx, 0, func(e nlog.Event) error {
		var d struct{ Slot, Words string }
		if json.Unmarshal(e.Data, &d) == nil && d.Slot != "" {
			if e.Kind == "release" {
				d.Words = ""
			}
			cw.Restore(d.Slot, d.Words)
		}
		return nil
	}, "cognition")
	cw.Save = func(kind, slot, words string) {
		c.Log.Append(c.Now(), "cognition", kind, slot, "", map[string]any{"slot": slot, "words": words}, 1)
	}
	cw.Say = func(words string) {
		c.Log.Append(c.Now(), "cognition", "say", "", "", map[string]any{"words": words}, 1)
		// important: the person asked for it (an info note is only context while she is awake); the voice
		// says it on a free floor, after the person's chance to go on (fsttm's NOTE)
		k.View.Say("cognition", "important", fmt.Sprintf("Something the person asked you to keep in mind, to bring up when you next "+
			"talk: %q. Say it now in a few words.", words))
	}
	if *hosts == nil {
		*hosts = map[string]metishome.HostSpec{}
	}
	for _, m := range cw.Hosted() {
		h := cw.Host(m)
		(*hosts)[m] = metishome.HostSpec{New: func() metishome.Host { return h }}
		if !slices.Contains(c.Packages, m) {
			c.Packages = append(slices.Clone(c.Packages), m)
		}
	}
	k.Cognition = cw
	return nil
}

// compositionSpecialists: the specialists a composition.yaml names (nil without one).
func compositionSpecialists(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var comp struct {
		Specialists []string `yaml:"specialists"`
	}
	if yaml.Unmarshal(b, &comp) != nil {
		return nil
	}
	return comp.Specialists
}

// Woke: a conversation opened (the voice's wake): the floor the cognition's attention may spend on what it keeps.
func (k *Core) Woke() {
	if k.Cognition != nil {
		k.Cognition.Floor()
	}
	k.sayKept("a conversation opened") // what was kept for somebody (stock.go)
	k.loopSayKept("a conversation opened")
}

// ReportTool is the report verbs as the voice's tool (the redesign's W4, claudia's P7): what the person hands
// Nina to keep in mind and bring up the next time they talk. Nil without the cognition.
func (k *Core) ReportTool() *tasks.Tool {
	if k.Cognition == nil {
		return nil
	}
	return &tasks.Tool{Name: "keep_in_mind", Domain: "commitments",
		Description: "Things the person asks you to keep in mind and bring up the next time they talk (not at a time: " +
			"for a time, the timers). KEEP: a new thing to remember or to remind them of next time (\"remind me next time to " +
			"call the plumber\"); AGAIN: something you brought up, to bring up again next time (\"not now, remind me again " +
			"next time\"); LATER: something you brought up that the person puts off without asking to be reminded (kept, not " +
			"brought up again by itself); DONE: it is done or no longer needed, forget it. " +
			"Not a fact to remember, of someone or of a thing (\"keep in mind that my sister prefers tea\", where something " +
			"is kept): that is memory's KEEP, whatever the words (remember, keep in mind, note). " +
			"The words as the person said them (for LATER, AGAIN and DONE, enough of them to tell which).",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"verb":  map[string]any{"type": "string", "enum": []any{"KEEP", "LATER", "AGAIN", "DONE"}},
			"words": map[string]any{"type": "string", "description": "what to keep in mind, in the person's words"},
			"for":   map[string]any{"type": "string", "enum": []any{"me", "others"}, "description": "whom it is to be brought up with: me (the person speaking) or others (anybody else, a group)"}},
			"required": []any{"verb", "words"}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			verb, _ := a["verb"].(string)
			words, _ := a["words"].(string)
			keep := strings.EqualFold(strings.TrimSpace(verb), "KEEP")
			if keep && !dialoguegate.Asked(ctx) {
				return "refused", dialoguegate.NotAsked(ctx)
			}
			// what she keeps in mind is brought up with the person who said it, in a later conversation: it reaches
			// nobody else (the interpreter says whom it is for)
			if who, _ := a["for"].(string); keep && strings.EqualFold(strings.TrimSpace(who), "others") {
				return "refused", "I can only keep reminders for you. Which channel should get this, and has the group agreed?"
			}
			if !keep {
				if why := k.keptNotNamed(ctx, words); why != "" {
					return "refused", why
				}
			}
			slot, kept, err := k.Cognition.Report(verb, words)
			k.Log.Append(k.Cfg.Now(), "cognition", "report", slot, "", map[string]any{"verb": verb, "words": words, "slot": slot, "error": errText(err)}, 1)
			if err != nil {
				return "refused", err.Error()
			}
			switch strings.ToUpper(verb) {
			case "KEEP":
				return "done", fmt.Sprintf("Kept in mind: %q; I'll bring it up next time we talk.", kept)
			case "DONE":
				return "done", fmt.Sprintf("Done: %q, forgotten.", kept)
			case "LATER":
				return "done", fmt.Sprintf("Put off: %q, still kept.", kept)
			}
			return "done", fmt.Sprintf("I'll bring up %q again.", kept)
		}}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// talkedWithin: whether the person spoke (a turn of theirs, typed or heard) in the last S seconds.
func (k *Core) talkedWithin(ctx context.Context, s float64) bool {
	since := k.Cfg.Now() - s
	found := false
	_ = k.Log.Read(ctx, max(0, k.Log.Last()-400), func(e nlog.Event) error {
		if e.Kind == "turn" && e.At >= since {
			var d struct {
				Note bool `json:"note"`
			}
			if json.Unmarshal(e.Data, &d) == nil && !d.Note {
				found = true
			}
		}
		return nil
	}, "dialog")
	return found
}

// SurprisedTool is the voice's own surprise (the user, 2026-11-29: "a contradiction heard in words is not a
// surprise to her"): what the person says, or a tool answers, against what she believed (the world's lines in
// her context, her memory). It is a surprise as the rules' and the world's are: logged (stream surprise), dropped
// for the Metis loop to learn from, counted on her screen; she says it herself.
func (k *Core) SurprisedTool() tasks.Tool {
	return tasks.Tool{Name: "surprised", Domain: "surprise",
		Description: "Call it the moment something contradicts what you believed: the person says a device is on and " +
			"your home's lines say off; a tool said done and the person says it did not happen; a person you did not " +
			"expect; a report against a sensor; something they tell you against what you remember. heard: what " +
			"contradicts, in a few words; believed: what you believed. It records the surprise for the home to learn " +
			"from. Then say plainly that it surprises you, and check or ask. Not for a plain new request.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"heard":    map[string]any{"type": "string", "description": "what contradicts your belief, in a few words"},
			"believed": map[string]any{"type": "string", "description": "what you believed"},
			"about":    map[string]any{"type": "string", "description": "the device, room, person or thing of the home it is about"}},
			"required": []any{"heard", "believed", "about"}},
		Call: func(_ context.Context, a map[string]any) (string, string) {
			heard, _ := a["heard"].(string)
			believed, _ := a["believed"].(string)
			about, _ := a["about"].(string)
			if strings.TrimSpace(heard) == "" {
				return "error", "heard: what contradicts your belief"
			}
			if strings.TrimSpace(about) == "" { // about nothing of her home: no surprise of the home's (the user, 2026-12-19:
				// "barge_in, surprises waiting" on her Surprises page, the person's talk about her features)
				return "done", "Not recorded: a surprise is about something in the home (about: the device, room, person or thing). Ask or check instead."
			}
			k.surpriseSaid("conversation", map[string]any{"kind": "heard", "heard": heard, "believed": believed, "key": about,
				"why": fmt.Sprintf("heard %q, believed %q", heard, believed)}, false)
			return "done", fmt.Sprintf("Recorded as a surprise: %s (you believed: %s). Say plainly that it surprises you, and check or ask.", heard, believed)
		}}
}

// lastSaid: the person's last turn, in their words ("": none in the recent log).
func (k *Core) lastSaid(ctx context.Context) string {
	said := ""
	_ = k.Log.Read(ctx, max(0, k.Log.Last()-400), func(e nlog.Event) error {
		if e.Kind == "turn" {
			var d struct {
				Text string `json:"text"`
				Note bool   `json:"note"`
			}
			if json.Unmarshal(e.Data, &d) == nil && !d.Note && d.Text != "" {
				said = d.Text
			}
		}
		return nil
	}, "dialog")
	return said
}

// fewHandles: past this many, a card's handles of a type are not read out to the person.
const fewHandles = 6

// unplacedText: what she does with an argument the card could not place (metishome's Outcome.Unplaced), in words
// she may say. Not given, or not one of the type's values: a question for the person (localhost, 2026-12-11: "it is
// humid in here" called home_comfort QUERY with no room, and she heard only that the request failed). A word the
// card takes with nothing of the card's there (no room for room 'loft'): never "which room?" again, which invites the
// same answer (claudia, adhoc-to-rules step 2), but what there is, from the card's own handles of the type
// (Home.Handles): the only one, offered as the question; a few, named in it ("which mood: calm, cozy, ...?"); none,
// or past a handful, the fact. "": none.
func (k *Core) unplacedText(tool string, args map[string]any, u *dagent.Unplaced) string {
	var there func(typ string) []string
	if k.Home != nil {
		there = func(typ string) []string { return k.Home.Handles(strings.TrimPrefix(tool, "home_"), typ) }
	}
	return unplacedSaid(u, args, there)
}

// unplacedSaid is unplacedText's words, the card's handles of a type given by there (nil: none known).
func unplacedSaid(u *dagent.Unplaced, args map[string]any, there func(typ string) []string) string {
	if u == nil {
		return ""
	}
	slot := strings.ReplaceAll(u.Slot, "_", " ")
	switch u.Why {
	case dagent.NotGiven:
		return "Nothing was done: it needs a " + slot + ". Ask the person which " + slot + " they mean, then call it again with it."
	case dagent.NotAValue:
		return "Nothing was done: " + slot + " " + saidWord(u.Word) + " is not a " + strings.ReplaceAll(u.Type, "_", " ") +
			" here. Ask the person which " + slot + " they mean."
	case dagent.NoneThere:
		word := u.Word
		if tag, ok := args["tag_id"]; ok { // the mapper's word carries the tag's number after it: not the person's
			word = strings.TrimSuffix(word, " "+fmt.Sprint(tag))
		}
		var others []string
		if there != nil {
			others = slices.DeleteFunc(there(u.Type), func(h string) bool { return strings.EqualFold(h, word) })
		}
		switch n := len(others); {
		case n == 1:
			return "Nothing was done: there is no " + slot + " " + saidWord(word) + " for this here; the only one is '" + others[0] +
				"'. Ask the person whether they mean it."
		case n > 1 && n <= fewHandles:
			return "Nothing was done: there is no " + slot + " " + saidWord(word) + " for this here. Ask the person which they " +
				"mean: '" + strings.Join(others, "', '") + "'."
		}
		return "Nothing was done: this home has nothing of this kind for " + slot + " " + saidWord(word) +
			". Say plainly that it is not there; do not ask the person for another " + slot + "."
	}
	return ""
}

// saidWord: the person's word as she quotes it: a number as it is (mode 3), a word in quotes ('loft').
func saidWord(w string) string {
	if _, err := strconv.ParseFloat(w, 64); err == nil {
		return w
	}
	return "'" + w + "'"
}

// slotCalls: a call's slots that call things of the home, as its card declares them (intent.yaml's
// {calls: home, many, verbs, ask}: dagent.Spec.Slots, adhoc-to-rules H3), checked against the home the world found
// (Home.Calls). Each part (comma-separated when many) must call one room or device, or be one plural that calls all
// it names; otherwise the card's question, since the world would leave none of them out. On a verb the slot does not
// go with, it is dropped. The words are passed on as the person said them (the world reads its articles and plurals).
// args: the call's, a copy when a slot changed; refusal: the question.
func (k *Core) slotCalls(tool string, args map[string]any) (map[string]any, string) {
	slots := k.cardSlots(strings.TrimPrefix(tool, "home_"))
	if len(slots) == 0 {
		return args, ""
	}
	var calls func(string) ([]string, bool)
	if p, ok := k.World.Places(); ok {
		calls = p.Calls
	}
	return checkSlotCalls(slots, args, calls)
}

// checkSlotCalls is slotCalls' check, the home's Calls given (nil: no home found, nothing can be checked).
func checkSlotCalls(slots map[string]dagent.SlotCalls, args map[string]any, calls func(string) ([]string, bool)) (map[string]any, string) {
	verb, _ := args["intent"].(string)
	out, copied := args, false
	set := func(k string, v any) {
		if !copied {
			out, copied = maps.Clone(args), true
		}
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	names := slices.Sorted(maps.Keys(slots))
	for _, slot := range names {
		sc := slots[slot]
		v, has := args[slot]
		if !has || v == nil {
			continue
		}
		if !sc.For(strings.ToUpper(strings.TrimSpace(verb))) {
			set(slot, nil)
			continue
		}
		ask := sc.Ask
		if ask == "" {
			ask = "Which " + strings.ReplaceAll(slot, "_", " ") + " do you mean?"
		}
		words, isStr := v.(string)
		if !isStr {
			return args, ask
		}
		parts := []string{words}
		if sc.Many {
			parts = strings.Split(words, ",")
		}
		var kept []string
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if calls == nil {
				return args, ask
			}
			if hs, all := calls(part); len(hs) == 0 || len(hs) > 1 && !all {
				return args, ask
			}
			kept = append(kept, part)
		}
		if joined := strings.Join(kept, ", "); joined != words {
			if joined == "" {
				set(slot, nil)
			} else {
				set(slot, joined)
			}
		}
	}
	return out, ""
}

// cardSlots: package pkg's card's slots that call things of the home (dagent.Spec.Slots), read once.
func (k *Core) cardSlots(pkg string) map[string]dagent.SlotCalls {
	k.slotsMu.Lock()
	defer k.slotsMu.Unlock()
	if s, ok := k.slots[pkg]; ok {
		return s
	}
	var out map[string]dagent.SlotCalls
	if spec, err := dagent.LoadSpec(filepath.Join(k.Cfg.Root, "domains", pkg, "intent.yaml")); err == nil {
		out = spec.Slots
	}
	if k.slots == nil {
		k.slots = map[string]map[string]dagent.SlotCalls{}
	}
	k.slots[pkg] = out
	return out
}

// subjectPackages: whether a package she serves is a subject package (a subject.yaml beside its program: its rules
// name no device, the home is the world's as its providers found it; metishome subject.go).
func subjectPackages(c Config) bool {
	names := c.Packages
	if len(names) == 0 { // a composition: its members are its domains
		es, _ := os.ReadDir(filepath.Join(c.Root, "domains"))
		for _, e := range es {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	for _, n := range names {
		if _, ok, _ := metishome.ReadSubject(filepath.Join(c.Root, "domains", n)); ok {
			return true
		}
	}
	return false
}
