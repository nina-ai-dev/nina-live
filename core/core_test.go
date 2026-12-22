package core

// The core's integration tests: the log, the world rebuilt from it, the home composed under its
// director (nina-live/catalog's image), a simulated device, and System 2 on pi's faux provider
// (scripted answers that read what each request carried). No network, no API key used.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-live/agenda"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/held"
	"github.com/nina-ai-dev/nina-live/homedomain"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/routines"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/taste"
	"github.com/nina-ai-dev/nina-live/timers"
	"github.com/nina-ai-dev/nina-live/world"
	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
	"gopkg.in/yaml.v3"
)

type voice struct {
	mu      sync.Mutex
	notes   []string
	context []string
}

func (v *voice) Context(key, line string) {
	v.mu.Lock()
	v.context = append(v.context, line)
	v.mu.Unlock()
}
func (v *voice) Note(level, text string) error {
	v.mu.Lock()
	v.notes = append(v.notes, level+": "+text)
	v.mu.Unlock()
	return nil
}

// device obeys a unit's command after a moment, as the feed would report it.
type device struct{ k **Core }

func (d device) Do(kind, role, op string, value any) bool {
	go func() {
		time.Sleep(150 * time.Millisecond)
		k := *d.k
		if kind != "unit" || k == nil {
			return
		}
		p := map[string]string{"u1": "bedroom_badriom", "u2": "lab"}[role]
		st := map[string]string{"on": "on", "off": "off"}[op]
		if st == "" {
			return
		}
		for _, f := range []string{"supply", "extract"} {
			k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "fan." + p + "_" + f + "_fan", State: st}}))
		}
	}()
	return true
}

// rigAgenda: the agenda host of the next rig (nil: the default, which writes nothing)
var rigEscalate bool

// rigConfig: a test's own settings for the next rig, applied before the core opens (nil: none).
var rigConfig func(*Config)

var rigAgenda *agenda.Host

// rigHolds, rigHoldRead: what the next rig's providers let her hold, and their reads (nil: nothing)
var (
	rigHolds    map[string]held.Spec
	rigHoldRead func(ctx context.Context, provider, tool string, args map[string]any) (json.RawMessage, error)
)

// rigMusic, rigLog: the music host and the log file of the next rig (zero: the defaults)
var (
	rigMusic *music.Host
	rigLog   string
	rigBeat  time.Duration // the next rig's beat (zero: 100 ms)
	rigRoot  string        // a catalog other than ../catalog (the live workspace's: cognition_test.go)
	rigMap   string        // a synthetic map for a fixture with reachable devices
	// rigRoutines: the next rig keeps her character's daily routines (wake 07:00, sleep 22:00). Off by default: they
	// fire on the wall clock, and a run across 07:00 had the wake mood switch the bedroom light inside whichever test
	// ran then (the nightly of 2026-12-22, 06:51 UTC: "light l2 on", its kelvin and brightness)
	rigRoutines bool
)

type rig struct {
	k     *Core
	v     *voice
	faux  *providers.FauxProviderRegistration
	stop  context.CancelFunc
	log   string
	extra []tasks.Tool
	home  *mapProvider // the rig's home provider (subjectrig_test.go), unless the test gave its own
}

func newRig(t *testing.T, mech tasks.Mechanisms, extra ...tasks.Tool) *rig {
	rigenv.Metisc(t)
	root, _ := filepath.Abs("../catalog")
	if rigRoot != "" {
		root = rigRoot
	}
	if _, err := os.Stat(filepath.Join(root, "domains", "build")); err != nil {
		rigenv.Missing(t, "the composition's image is not built (./build.sh)")
	}
	t.Setenv("METIS_HOME_HA", "")
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	os.WriteFile(key, []byte("faux"), 0o600)
	r := &rig{v: &voice{}, log: filepath.Join(dir, "nina.db"), extra: extra}
	if rigLog != "" {
		r.log = rigLog
	}
	r.faux = providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: "faux"})
	t.Cleanup(r.faux.Unregister)
	L, err := nlog.Open(r.log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { L.Close() })
	ctx, stop := context.WithCancel(context.Background())
	r.stop = stop
	t.Cleanup(stop)
	// NINA_TEST_ROUTE=1: every card's intent through the director (the redesign's step 4): the whole suite again
	cfg := Config{Log: L, Root: root, Map: rigMap, Metisc: os.Getenv("METISC"), Composed: true, Device: device{&r.k},
		RouteIntents:   os.Getenv("NINA_TEST_ROUTE") != "",
		Ontology:       rigOntology(),                         // NINA_TEST_ONTOLOGY=FOLDER: the gate on, the whole suite again
		ExplainConeOff: os.Getenv("NINA_TEST_CONE_OFF") != "", // NINA_TEST_CONE_OFF=1: the whole suite with the why-cone off
		Escalate:       rigEscalate,
		WorldBeat:      rigWorldBeat(),
		Code:           "test", CheckpointEvery: 5,
		Tasks: &tasks.Config{ModelValue: r.faux.GetModel(), KeyFile: key, System: "test", Mech: mech, MaxTurns: 8,
			Timeout: 30 * time.Second, Tools: extra}}
	if rigDevice != nil {
		cfg.Device = rigDevice
	}
	if rigAgenda != nil {
		cfg.Agenda = rigAgenda
	}
	if rigHolds != nil {
		cfg.Holds, cfg.HoldRead = rigHolds, rigHoldRead
	}
	if rigMusic != nil {
		cfg.Music = rigMusic
	}
	if rigConfig != nil { // a test's own settings, before her loop runs (set after, they raced with it: go test -race)
		rigConfig(&cfg)
	}
	if cfg.Character == "" && !rigRoutines { // her character without its daily routines: no wall-clock mood in a test
		cfg.Character = characterWithoutRoutines(t, root, dir)
	}
	if cfg.Discovered == nil && cfg.Carrier == nil { // the home a provider found, as a deployed one tells it (subjectrig_test.go)
		mp := cfg.Map
		if mp == "" {
			mp = filepath.Join(root, "world", "home.map.json")
		}
		dev := cfg.Device
		r.home = newMapProvider(mp, func() metishome.Device { return dev }, &r.k)
		cfg.Discovered, cfg.Carrier = homedomain.Discovering(r.home.Discovered), r.home
	}

	k, err := Open(ctx, withHome(cfg))
	if err != nil {
		t.Fatal(err)
	}
	r.k = k
	k.SetVoice(r.v)
	for _, p := range []string{"lab", "bedroom_badriom"} {
		for _, e := range []string{"fan." + p + "_supply_fan", "fan." + p + "_extract_fan", "switch." + p + "_heater", "switch." + p + "_winter"} {
			k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "off"}}))
		}
	}
	if r.home != nil { // its lights as the provider reads them: off
		for _, d := range r.home.found.Devices {
			k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: d.Entity, State: "off"}}))
		}
	}
	go k.Run(ctx, max(rigBeat, 100*time.Millisecond))
	time.Sleep(400 * time.Millisecond)
	return r
}

// characterWithoutRoutines: a copy of the catalog's character.yaml in dir, its routines left out.
func characterWithoutRoutines(t *testing.T, root, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "character.yaml"))
	if err != nil {
		return "" // no character in this catalog: none either way
	}
	var c map[string]any
	if err := yaml.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	delete(c, "routines")
	if b, err = yaml.Marshal(c); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "character.yaml")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func text(m ai.Message) string {
	var cs ai.ContentList
	switch x := m.(type) {
	case ai.UserMessage:
		cs = x.Content
	case *ai.UserMessage:
		cs = x.Content
	default:
		return ""
	}
	var b strings.Builder
	for _, c := range cs {
		if tc, ok := c.(ai.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func count(req ai.TranscriptContext, prefix string) int {
	n := 0
	for _, m := range req.Messages {
		if strings.HasPrefix(text(m), prefix) {
			n++
		}
	}
	return n
}

func joined(req ai.TranscriptContext) string {
	var b strings.Builder
	for _, m := range req.Messages {
		b.WriteString(text(m))
		b.WriteString("\n")
	}
	return b.String()
}

func call(name string, args map[string]any) providers.FauxResponseStep {
	return providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall(name, args)}, ai.StopToolUse))
}

func say(s string) *ai.AssistantMessage {
	return providers.FauxAssistantMessage(ai.ContentList{providers.FauxText(s)}, ai.StopStop)
}

func wait(t *testing.T, tk *tasks.Task) {
	select {
	case <-tk.Done:
	case <-time.After(30 * time.Second):
		t.Fatal("the task did not end")
	}
	if tk.Err != nil {
		t.Fatalf("the task: %v", tk.Err)
	}
}

// TestADelegatedSceneIsSteeredWithThePackagesLines: a task asks for the night scene; the director
// routes its wishes to the air, and the scene's dark mode reaches her member devices as an occurrence (no TV since 2026-12-10); their lines are steered into the task
// (it used the planner, and the forwards reached them) and the next request carries them; the
// result is a NOTE.
func TestADelegatedSceneIsSteeredWithThePackagesLines(t *testing.T) {
	r := newRig(t, tasks.All)
	var started atomic.Pointer[tasks.Task] // the task, once Delegate gave it (its model may be asked before)
	steered := func() int {
		tk := started.Load()
		if tk == nil {
			return 0
		}
		n, _ := r.k.Tasks.Steered(tk)
		return n
	}
	var sawSteer string
	r.faux.SetResponses([]providers.FauxResponseStep{
		call("home_scenes", map[string]any{"intent": "NIGHT"}),
		func(req ai.TranscriptContext, _ *ai.SimpleStreamOptions, _ *providers.FauxState, _ *ai.Model) *ai.AssistantMessage {
			// the packages' lines arrive on the next beats: wait until they have, and stopped coming
			for i, last := 0, -1; i < 60 && (steered() < 2 || steered() != last); i++ {
				last = steered()
				time.Sleep(150 * time.Millisecond)
			}
			return providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("home_comfort", map[string]any{"intent": "QUERY", "room": "lab"})}, ai.StopToolUse)
		},
		func(req ai.TranscriptContext, _ *ai.SimpleStreamOptions, _ *providers.FauxState, _ *ai.Model) *ai.AssistantMessage {
			sawSteer = joined(req)
			return say("The home is in night mode: the lights were already off, the ventilation was stopped.")
		},
	})
	ctx := dialoguegate.WithPersonWords(context.Background(), "Set the home to night mode.")
	tk := r.k.Tasks.DelegateContext(ctx, "Set the home to night mode and tell me what each part did.", "important")
	started.Store(tk)
	wait(t, tk)
	for _, p := range []string{"HOME (reported by the home's systems, after your call): devices", "air"} { // the lights: her member devices (HOME-MODEL.md §10 step 7)
		if !strings.Contains(sawSteer, p) {
			t.Fatalf("the request after the steer lacks %q:\n%s", p, sawSteer)
		}
	}
	if n := steered(); n < 2 || tk.Calls != 2 {
		t.Fatalf("steered %d, calls %d", n, tk.Calls)
	}
	time.Sleep(100 * time.Millisecond)
	r.v.mu.Lock()
	defer r.v.mu.Unlock()
	if len(r.v.notes) == 0 || !strings.Contains(r.v.notes[len(r.v.notes)-1], "important: Your task's answer: The home is in night mode") {
		t.Fatalf("the result to the voice: %v", r.v.notes)
	}
}

// TestTheWorldBeforeEachRequestIsReplacedNotPiled: with TransformContext, every request begins
// with the world's lines, once; without it, never.
func TestTheWorldBeforeEachRequestIsReplacedNotPiled(t *testing.T) {
	for _, on := range []bool{true, false} {
		r := newRig(t, tasks.Mechanisms{Transform: on})
		var seen []int
		var first []string
		step := func(next *ai.AssistantMessage) providers.FauxResponseStep {
			return func(req ai.TranscriptContext, _ *ai.SimpleStreamOptions, _ *providers.FauxState, _ *ai.Model) *ai.AssistantMessage {
				seen = append(seen, count(req, "HOME now"))
				if len(req.Messages) > 0 {
					first = append(first, text(req.Messages[0]))
				}
				return next
			}
		}
		r.faux.SetResponses([]providers.FauxResponseStep{
			step(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("home_comfort", map[string]any{"intent": "QUERY", "room": "lab"})}, ai.StopToolUse)),
			step(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("home_comfort", map[string]any{"intent": "QUERY", "room": "bedroom"})}, ai.StopToolUse)),
			step(say("Both units are stopped.")),
		})
		wait(t, r.k.Tasks.Delegate("Which ventilation units are running?", "info"))
		want := 1
		if !on {
			want = 0
		}
		if len(seen) != 3 || seen[0] != want || seen[1] != want || seen[2] != want {
			t.Fatalf("transform %v: HOME now per request %v", on, seen)
		}
		if on && (!strings.HasPrefix(first[0], "HOME now") || !strings.Contains(first[0], "living room ventilation: stopped")) {
			t.Fatalf("the world's lines: %q", first[0])
		}
	}
}

// TestALateOutcomeIsAFollowUp: a call answered pending; its outcome arrives while the model writes
// its answer; the run would end, and FollowUp carries the outcome into one more request.
func TestALateOutcomeIsAFollowUp(t *testing.T) {
	slow := tasks.Tool{Name: "slow_unit", Description: "a unit that answers later", Domain: "air",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
		Call: func(context.Context, map[string]any) (string, string) {
			return "pending", "the rules have not decided yet"
		}}
	for _, on := range []bool{true, false} {
		r := newRig(t, tasks.Mechanisms{FollowUp: on}, slow)
		var tk *tasks.Task
		var last string
		r.faux.SetResponses([]providers.FauxResponseStep{
			call("slow_unit", map[string]any{}),
			func(req ai.TranscriptContext, _ *ai.SimpleStreamOptions, _ *providers.FauxState, _ *ai.Model) *ai.AssistantMessage {
				r.k.Tasks.Reasoning("air", "result", "air done: I start the lab ventilation.") // the outcome, late
				return say("I asked the ventilation to start; it has not confirmed yet.")
			},
			func(req ai.TranscriptContext, _ *ai.SimpleStreamOptions, _ *providers.FauxState, _ *ai.Model) *ai.AssistantMessage {
				last = joined(req)
				return say("The lab ventilation is started.")
			},
		})
		tk = r.k.Tasks.Delegate("Start the lab ventilation.", "info")
		wait(t, tk)
		if on {
			if tk.Followed != 1 || !strings.Contains(last, "air done: I start the lab ventilation.") || tk.Result != "The lab ventilation is started." {
				t.Fatalf("followed %d, result %q, last request:\n%s", tk.Followed, tk.Result, last)
			}
		} else if tk.Followed != 0 || tk.Result != "I asked the ventilation to start; it has not confirmed yet." {
			t.Fatalf("without FollowUp: followed %d, result %q", tk.Followed, tk.Result)
		}
	}
}

// TestTheCoresLogRebuildsItsWorld: what the core did (a task's command through the rules and the
// device, the feed's read-back, the beats) is in the log, and a world rebuilt from it reaches the
// live world's checkpoint.
func TestTheCoresLogRebuildsItsWorld(t *testing.T) {
	r := newRig(t, tasks.All)
	r.faux.SetResponses([]providers.FauxResponseStep{
		call("home_air", map[string]any{"intent": "ON", "device": "lab ventilation"}),
		providers.FauxStatic(say("The lab ventilation is on.")),
		providers.FauxStatic(say("The lab ventilation is on.")), // its confirmation, steered: one more request
	})
	wait(t, r.k.Tasks.Delegate("Start the lab ventilation.", "info"))
	kinds := map[string]int{} // the device obeys, the feed reads it back, a few beats (and settles: the world's clock)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		kinds = map[string]int{}
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error { kinds[e.Stream+"/"+e.Kind]++; return nil })
		if kinds["world/checkpoint"] > 0 && kinds["task/done"] > 0 && kinds["reasoning/result"] > 0 {
			break
		}
	}
	for _, k := range []string{"world/command", "world/ha_state", "world/settle", "world/checkpoint", "task/created", "task/done", "reasoning/result"} {
		if kinds[k] == 0 {
			t.Fatalf("no %s in the log: %v", k, kinds)
		}
	}
	r.stop() // the clean stop: a snapshot, the world events before it pruned
	time.Sleep(200 * time.Millisecond)
	r.k.World.Flush() // a reading after the stop's snapshot is held, not written (world.HoldMost): written now, as it was before
	live := homeOf(r.k.World).Hash()
	after := map[string]int{}
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error { after[e.Stream+"/"+e.Kind]++; return nil })
	if after["world/settle"] != 0 || after["world/snapshot"] != 1 || after["task/done"] != kinds["task/done"] {
		t.Fatalf("after the stop's snapshot: %v", after)
	}
	root, _ := filepath.Abs("../catalog")
	var members []world.Member
	for _, p := range r.k.Cfg.Packages {
		members = append(members, world.Member{Name: p, Manifest: filepath.Join(root, "domains", p, "domain.yaml")})
	}
	W, rep, err := world.Open(context.Background(), r.k.Log, world.Config{Map: filepath.Join(root, "world", "home.map.json"),
		Params: homedomain.Params(), New: homedomain.Of(filepath.Join(root, "world", "home.map.json")), Members: members, Code: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Mismatch) != 0 || rep.Snapshot == 0 || rep.Refused != "" || W.Dom.Hash() != live {
		t.Fatalf("the rebuild: %+v (live %s, rebuilt %s)", rep, live, W.Dom.Hash())
	}
}

func (v *voice) heard(sub string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, s := range append(append([]string{}, v.notes...), v.context...) {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func waitHeard(t *testing.T, v *voice, sub string) {
	for i := 0; i < 60 && !v.heard(sub); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !v.heard(sub) {
		v.mu.Lock()
		defer v.mu.Unlock()
		t.Fatalf("never heard %q: notes %v, context %v", sub, v.notes, v.context)
	}
}

func homeCall(t *testing.T, k *Core, tool string, args map[string]any) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	o := k.Call(ctx, tool, args)
	if o.Status != "done" {
		t.Fatalf("%s %v: %s %s", tool, args, o.Status, o.Text)
	}
	return o.Text
}

// TestATimerRingsAndAReminderWaitsForTheScene: a countdown set at a word rings when its time has
// come, named by what it is for; a reminder for leaving waits until the director routes the away
// scene's wish to the timers.
func TestATimerRingsAndAReminderWaitsForTheScene(t *testing.T) {
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "SET", "minutes": 0.01, "subject": "check the printer"})
	waitHeard(t, r.v, "Time's up: check the printer")
	waitHeard(t, r.v, `urgent: A timer or an alarm the person set has rung: "check the printer"`) // said, whatever she is doing
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "REMIND", "occasion": "leaving", "subject": "take the keys"})
	time.Sleep(500 * time.Millisecond)
	if r.v.heard("Reminder: take the keys") {
		t.Fatal("the reminder rang before the scene")
	}
	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "AWAY"})
	waitHeard(t, r.v, "Reminder: take the keys")
	waitHeard(t, r.v, `urgent: A reminder the person asked for, for when you leave, has come: "take the keys"`)
	// the away wish lasted its beat: a reminder for leaving set now waits for the next time
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "REMIND", "occasion": "leaving", "subject": "the bins"})
	time.Sleep(800 * time.Millisecond)
	if r.v.heard("Reminder: the bins") {
		t.Fatal("a stale away wish rang the new reminder")
	}
	waitHeard(t, r.v, "the bins when you leave")
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "QUERY"})
}

// TestCancelOneByItsNumber: the timers are numbered in her context (their slots'); CANCEL with a number cancels
// that one only, a number no timer has is refused, and CANCEL with no number cancels the only one set (the user,
// 2026-12-03: "cancel the router timer" had cancelled the alarm too: CANCEL was cancel_all).
func TestCancelOneByItsNumber(t *testing.T) {
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "SET", "minutes": 180, "subject": "the alarm"})
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "SET", "minutes": 30, "subject": "the router"})
	numberOf := func(subject string) string {
		re := regexp.MustCompile(`#(\d) ` + subject)
		for i := 0; i < 60; i++ {
			r.v.mu.Lock()
			for j := len(r.v.context) - 1; j >= 0; j-- {
				if m := re.FindStringSubmatch(r.v.context[j]); m != nil {
					r.v.mu.Unlock()
					return m[1]
				}
			}
			r.v.mu.Unlock()
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("no number for %s: %v", subject, r.v.context)
		return ""
	}
	n, _ := strconv.Atoi(numberOf("the router"))
	if out := homeCall(t, r.k, "home_timers", map[string]any{"intent": "CANCEL", "number": float64(n)}); !strings.Contains(out, "the router") {
		t.Fatalf("cancelled: %q", out)
	}
	waitHeard(t, r.v, "timers set: #"+numberOf("the alarm")+" the alarm")
	if r.v.heard("I cancel the timers and the reminders") {
		t.Fatal("all were cancelled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if o := r.k.Call(ctx, "home_timers", map[string]any{"intent": "CANCEL", "number": 6.0}); o.Status != "refused" {
		t.Fatalf("a number no timer has: %s %s", o.Status, o.Text)
	}
	if out := homeCall(t, r.k, "home_timers", map[string]any{"intent": "CANCEL"}); !strings.Contains(out, "the alarm") {
		t.Fatalf("the only one: %q", out)
	}
	waitHeard(t, r.v, "timers: none set")
}

// TestATimerOutlivesARestart: a countdown set before a restart is still set after it (the host
// rebuilt from the log's timers stream, the rules' slot re-asserted), and the query lists it.
func TestATimerOutlivesARestart(t *testing.T) {
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "SET", "minutes": 30, "subject": "the oven"})
	r.stop()
	time.Sleep(300 * time.Millisecond)
	root, _ := filepath.Abs("../catalog")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	k, err := Open(ctx, withHome(Config{Log: r.k.Log, Root: root, Metisc: os.Getenv("METISC"), Composed: true, Device: device{&r.k}, Code: "test"}))
	if err != nil {
		t.Fatal(err)
	}
	v := &voice{}
	k.SetVoice(v)
	go k.Run(ctx, 100*time.Millisecond)
	waitHeard(t, v, "the oven (in 30 min) carries on after a restart")
	waitHeard(t, v, "the oven at")
	if set := k.Timers.Set(); len(set) != 1 || !strings.Contains(set[0], "the oven") {
		t.Fatalf("after the restart: %v", set)
	}
	homeCall(t, k, "home_timers", map[string]any{"intent": "CANCEL"})
	waitHeard(t, v, "I cancel the oven")
	waitHeard(t, v, "timers: none set")
}

// TestTheTimesAreTheWorlds: a timer that comes back is the world's periodic entry, rung at each of
// its firings until cancelled; the character's routines are daily entries of the world's schedule,
// and a routine's firing turns the home to its mood (W5).
func TestTheTimesAreTheWorlds(t *testing.T) {
	rigRoutines = true
	r := newRig(t, tasks.All)
	rigRoutines = false
	sched := func(owner, slot string) (sw.Sched, bool) {
		homeOf(r.k.World).W.Lock()
		defer homeOf(r.k.World).W.Unlock()
		return homeOf(r.k.World).W.Sched.Get(owner, slot)
	}
	for m, c := range map[string]string{"sleep": "0 22 * * *", "wake": "0 7 * * *"} {
		owner, slot := routineOwner, m
		if r.k.Routines != nil { // her day's plan is two routines of hers: their moments are the routines' entries
			owner, slot = routines.Owner, "m:"+m
		}
		if e, ok := sched(owner, slot); !ok || e.Cron != c {
			t.Fatalf("the %s routine: %+v %v", m, e, ok)
		}
	}
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "REPEAT", "minutes": 0.01, "subject": "stretch"})
	waitHeard(t, r.v, "Time's up: stretch (every")
	var slot string
	for i := 0; i < 50 && slot == ""; i++ {
		homeOf(r.k.World).W.Lock()
		for _, e := range homeOf(r.k.World).W.Sched.Of(timers.Owner) {
			if e.Subject == "stretch" && e.Fired >= 2 {
				slot = e.Slot
			}
		}
		homeOf(r.k.World).W.Unlock()
		time.Sleep(100 * time.Millisecond)
	}
	if slot == "" {
		t.Fatal("the entry that comes back did not fire twice")
	}
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "CANCEL_ALL"})
	waitHeard(t, r.v, "which came back")
	time.Sleep(300 * time.Millisecond)
	if _, ok := sched(timers.Owner, slot); ok {
		t.Fatal("cancelled, still in the world's schedule")
	}
	fired, stream, kind := sw.Sched{Owner: routineOwner, Slot: "wake"}, "routine", "wake"
	if r.k.Routines != nil { // the step is asked of the scenes' card, as any routine's
		fired, stream, kind = sw.Sched{Owner: routines.Owner, Slot: "m:wake"}, "routines", "step"
	}
	r.k.due(fired)
	for i := 0; ; i++ {
		n := 0
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == kind {
				n++
			}
			return nil
		}, stream)
		if n > 0 {
			break
		}
		if i > 50 {
			t.Fatal("the wake routine's firing turned nothing")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestNinaWritesHerOwnCalendarAndYourTasks: an event goes on Nina's calendar with its time from the
// payload, a to-do on the person's task list, each marked as hers; an event for "my own calendar" goes on hers
// too; a write Home Assistant refuses is said.
func TestNinaWritesHerOwnCalendarAndYourTasks(t *testing.T) {
	var mu sync.Mutex
	var calls []map[string]any
	fail := false
	rigAgenda = &agenda.Host{Entities: testHandles, Backend: haAgenda{Call: func(_ context.Context, domain, service string, data map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return fmt.Errorf("HTTP 500")
		}
		d := map[string]any{"service": domain + "." + service}
		for k, v := range data {
			d[k] = v
		}
		calls = append(calls, d)
		return nil
	}}}
	defer func() { rigAgenda = nil }()
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_agenda", map[string]any{"intent": "EVENT", "summary": "Dentist", "due": "2026-11-25T10:00:00", "minutes": 60}) // the time in due (pero's voice)
	homeCall(t, r.k, "home_agenda", map[string]any{"intent": "TODO", "summary": "Buy batteries", "due": "2026-11-27"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// every event goes on her calendar, also "my own calendar" (the maintainer, 2026-12-13: "redirect all events to her
	// calendar, as the Agenda card is only her calendar"; google-services 0.18.3)
	for _, cal := range []string{"my own calendar", "my calendar"} {
		if o := r.k.Home.Call(ctx, "home_agenda", map[string]any{"intent": "EVENT", "summary": "Gym", "start": "2026-11-26T18:00", "calendar": cal}); o.Status != "done" {
			t.Fatalf("%s: %s %s", cal, o.Status, o.Text)
		}
	}
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	var ev, td map[string]any
	gym := 0
	for _, c := range calls {
		switch {
		case c["summary"] == "Dentist":
			ev = c
		case c["item"] == "Buy batteries":
			td = c
		case c["summary"] == "Gym" && c["entity_id"] == "calendar.nina":
			gym++
		}
	}
	if len(calls) != 4 || ev == nil || td == nil || gym != 2 {
		mu.Unlock()
		t.Fatalf("calls: %v", calls)
	}
	mu.Unlock()
	if ev["service"] != "calendar.create_event" || ev["entity_id"] != "calendar.nina" || ev["start_date_time"] != "2026-11-25 10:00:00" ||
		ev["end_date_time"] != "2026-11-25 11:00:00" || ev["description"] != agenda.Mark {
		t.Fatalf("the event: %v", ev)
	}
	if td["service"] != "todo.add_item" || td["entity_id"] != "todo.my_tasks" || td["item"] != "Buy batteries" || td["due_date"] != "2026-11-27" {
		t.Fatalf("the to-do: %v", td)
	}
	mu.Lock()
	fail = true
	mu.Unlock()
	// the failure is her answer itself, not a note after a done (nina-controller, 2026-12-13)
	if o := r.k.Call(ctx, "home_agenda", map[string]any{"intent": "TODO", "summary": "Call the bank"}); o.Status != "failed" ||
		o.Text != "It did not reach your tasks, so it is not done." {
		t.Fatalf("a write Home Assistant refused: %s %q", o.Status, o.Text)
	}
}

// herCal: a calendar that takes her own events off (agenda.EventRemover), as Google's does: it removes, leaves the
// person's own, or fails as Google's declined prompt did.
type herCal struct {
	mu      sync.Mutex
	answer  string // "": removed; theirs; or an error's text
	removed []string
}

func (c *herCal) CreateEvent(context.Context, string, string, string, string, string) error {
	return nil
}
func (c *herCal) AddItem(context.Context, string, string, string, string) error { return nil }
func (c *herCal) RemoveItem(context.Context, string, string) error              { return nil }
func (c *herCal) Items(context.Context, string) ([]string, error)               { return nil, agenda.ErrNoItems }
func (c *herCal) RemoveHerEvent(_ context.Context, _, words, _, _, _ string) (agenda.Removal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch c.answer {
	case "":
		c.removed = append(c.removed, words)
		return agenda.Removal{Event: words + " (2026-12-13 16:00)"}, nil
	case string(agenda.LeftTheirs):
		return agenda.Removal{Left: agenda.LeftTheirs, Event: words}, nil
	}
	return agenda.Removal{}, errors.New(c.answer)
}

// TestTheAgendaSaysWhatTheCalendarAnswered: her answer to a removal from her calendar is what the calendar did, not
// done before it answered (Pascal, 2026-12-13: "I take it off my calendar" while Google had declined it, and the
// failure came later as a note her voice filtered). Taken off: said so, by the event's name; the person's own: left,
// and why; the calendar failing: not done, and said so.
func TestTheAgendaSaysWhatTheCalendarAnswered(t *testing.T) {
	cal := &herCal{}
	rigAgenda = &agenda.Host{Entities: testHandles, Backend: cal}
	defer func() { rigAgenda = nil }()
	r := newRig(t, tasks.All)
	ask := func(answer string) metishome.Outcome {
		cal.mu.Lock()
		cal.answer = answer
		cal.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return r.k.Call(ctx, "home_agenda", map[string]any{"intent": "REMOVE", "summary": "Nina delete check", "calendar": "nina"})
	}
	if o := ask(""); o.Status != "done" || o.Text != `I took "Nina delete check (2026-12-13 16:00)" off my calendar.` {
		t.Fatalf("taken off: %s %q", o.Status, o.Text)
	}
	if o := ask(string(agenda.LeftTheirs)); o.Status != "refused" || !strings.Contains(o.Text, "is yours, not one I put there: I left it") {
		t.Fatalf("the person's own: %s %q", o.Status, o.Text)
	}
	if o := ask("delete_event: Action canceled. The user declined the confirmation request."); o.Status != "failed" ||
		o.Text != "It did not reach my calendar, so it is not done." {
		t.Fatalf("the calendar failing: %s %q", o.Status, o.Text)
	}
	// the rules that tell what the host left or failed give the act's outcome, as the call's answer did: a row of
	// her reasoning that whatever tells what she did reads as not done, never as a state she noticed (revisor's
	// narration-heldout.md: write_failed was told as [noticed]). CONTROL: with the rules' outcome () again, no status.
	ruled := func(rule string) (status string) {
		deadline := time.Now().Add(5 * time.Second)
		for status == "" && time.Now().Before(deadline) {
			r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
				var d struct{ Rule, Status string }
				json.Unmarshal(e.Data, &d)
				if strings.HasPrefix(d.Rule, rule+"[") && d.Status != "" {
					status = d.Status
				}
				return nil
			}, "reasoning")
			if status == "" {
				time.Sleep(50 * time.Millisecond)
			}
		}
		return status
	}
	if got := ruled("write_failed"); got != "failed" {
		t.Errorf("the rule that tells the failed write: status %q, want failed", got)
	}
	if got := ruled("left_theirs"); got != "refused" {
		t.Errorf("the rule that tells what the host left: status %q, want refused", got)
	}
	cal.mu.Lock()
	defer cal.mu.Unlock()
	if len(cal.removed) != 1 {
		t.Errorf("removed: %v", cal.removed)
	}
}

// TestTheMusicLearnsThePerson: the music's rules on a fake player and a fake station directory.
// A station kept on leaves a taste token for this time of day; "something" then plays the
// favourite; "something" again explores a genre never kept at this hour; the person's own words,
// once kept, find their station again by fuzzy match; the music is not turned down while anyone holds the
// floor (the dialogue's Hush stops it, music/hush.go); good night fades it; after a restart the taste is still there.
func TestTheMusicLearnsThePerson(t *testing.T) {
	var mu sync.Mutex
	var played []string
	var vols []float64
	fake := &music.Host{KeepAfter: 700 * time.Millisecond, SkipWithin: 300 * time.Millisecond,
		Backend: haMusic{Call: func(_ context.Context, domain, service string, data map[string]any) error {
			mu.Lock()
			defer mu.Unlock()
			switch service {
			case "play_media":
				played = append(played, data["media_content_id"].(string))
			case "volume_set":
				vols = append(vols, data["volume_level"].(float64))
			}
			return nil
		}},
		Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
			if tag == "" {
				tag = "words-" + strings.ReplaceAll(words, " ", "-")
			}
			return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
		}}
	rigMusic, rigLog = fake, filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigMusic, rigLog = nil, "" }()
	lastPlayed := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(played) == 0 {
			return ""
		}
		return played[len(played)-1]
	}
	lastVol := func() float64 {
		mu.Lock()
		defer mu.Unlock()
		if len(vols) == 0 {
			return -1
		}
		return vols[len(vols)-1]
	}
	waitFor := func(what string, ok func() bool) {
		for i := 0; i < 60 && !ok(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !ok() {
			t.Fatalf("never: %s (played %v, volumes %v)", what, played, vols)
		}
	}

	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "jazz", "words": "some jazz"})
	waitFor("jazz playing", func() bool { return lastPlayed() == "http://radio/jazz" })
	waitHeard(t, r.v, "You kept jazz (jazz FM) on: I'll remember you like it")
	time.Sleep(300 * time.Millisecond) // the next beat: the favourite asserted
	learned := 0
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "prefer" {
			learned++
		}
		return nil
	}, "world")
	if learned != 1 {
		t.Fatalf("the world's evidence: %d prefer events", learned)
	}
	homeCall(t, r.k, "home_music", map[string]any{"intent": "STOP"})
	t.Logf("something: %s", homeCall(t, r.k, "home_music", map[string]any{"intent": "SOMETHING"}))
	waitHeard(t, r.v, "Something you like now: jazz (jazz FM)")
	time.Sleep(400 * time.Millisecond)
	homeCall(t, r.k, "home_music", map[string]any{"intent": "SOMETHING"})
	waitHeard(t, r.v, "Something new:")

	// the person's own words: kept once, theirs from then on
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "something for reading", "words": "something calm for reading"})
	waitFor("the words' station", func() bool { return lastPlayed() == "http://radio/words-something-calm-for-reading" })
	waitHeard(t, r.v, `You kept "something calm for reading"`)
	time.Sleep(300 * time.Millisecond)
	homeCall(t, r.k, "home_music", map[string]any{"intent": "STOP"})
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "the reading one", "words": "calm reading music"})
	waitFor("the same station by fuzzy words", func() bool { return lastPlayed() == "http://radio/words-something-calm-for-reading" })

	// the floor (no duck any more), and good night
	before := lastVol()
	r.k.Floor("USER")
	time.Sleep(600 * time.Millisecond)
	if v := lastVol(); v != before {
		t.Fatalf("the music turned to %v under a voice (was %v)", v, before)
	}
	r.k.Floor("FREEu")
	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "NIGHT"})
	waitFor("a whisper", func() bool { return lastVol() == 0.08 })
	waitHeard(t, r.v, "Good night: the music fades to a whisper")

	// a restart: the taste is the log's
	r.stop()
	time.Sleep(300 * time.Millisecond)
	r.k.Log.Close()
	r2 := newRig(t, tasks.All)
	homeCall(t, r2.k, "home_music", map[string]any{"intent": "SOMETHING"})
	waitHeard(t, r2.v, "Something you like now:")
}

// TestAgainAndTheUsual: "again" repeats the most recent request, the person's words narrowing it
// to a domain; "the usual" is the most frequent at this time of day; a calendar entry is never
// repeated; with no history, the rules say so.
func TestAgainAndTheUsual(t *testing.T) {
	var mu sync.Mutex
	var played []string
	rigMusic = &music.Host{Backend: haMusic{Call: func(_ context.Context, domain, service string, data map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		if service == "play_media" {
			played = append(played, data["media_content_id"].(string))
		}
		return nil
	}}, Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}}
	rigAgenda = &agenda.Host{Entities: testHandles, Backend: haAgenda{Call: func(context.Context, string, string, map[string]any) error { return nil }}}
	defer func() { rigMusic, rigAgenda = nil, nil }()
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_habits", map[string]any{"intent": "USUAL"})
	waitHeard(t, r.v, "I don't know what you mean yet")
	for _, g := range []string{"classical", "jazz", "jazz", "rock"} { // jazz the most often, rock the last
		homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": g, "words": g})
		time.Sleep(200 * time.Millisecond)
	}
	homeCall(t, r.k, "home_agenda", map[string]any{"intent": "TODO", "summary": "Call the bank"})
	homeCall(t, r.k, "home_music", map[string]any{"intent": "STOP"})
	lastPlayed := func() string {
		mu.Lock()
		defer mu.Unlock()
		return played[len(played)-1]
	}
	// "the usual": the most frequent at this hour
	homeCall(t, r.k, "home_habits", map[string]any{"intent": "USUAL", "words": "music"})
	waitHeard(t, r.v, "As before: music: play jazz")
	for i := 0; i < 30 && lastPlayed() != "http://radio/jazz"; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if lastPlayed() != "http://radio/jazz" {
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error { t.Logf("%s %s %s", e.Stream, e.Kind, e.Data); return nil }, "habits")
		t.Fatalf("the usual played %s", lastPlayed())
	}
	// "again", narrowed by the words
	homeCall(t, r.k, "home_habits", map[string]any{"intent": "AGAIN", "words": "rock"})
	waitHeard(t, r.v, "As before: music: play rock")
	// a calendar entry is never repeated
	homeCall(t, r.k, "home_habits", map[string]any{"intent": "AGAIN", "words": "the bank"})
	waitHeard(t, r.v, "I won't repeat that")
}

// TestTheHomesCharacterChoosesFirst: with stations known and nothing said yet, "something" plays
// what the home's character leans to at this time of day (catalog/character.yaml: news in the
// morning, lofi in the afternoon, jazz in the evening, ambient at night).
func TestTheHomesCharacterChoosesFirst(t *testing.T) {
	var mu sync.Mutex
	var played []string
	rigMusic = &music.Host{Backend: haMusic{Call: func(_ context.Context, domain, service string, data map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		if service == "play_media" {
			played = append(played, data["media_content_id"].(string))
		}
		return nil
	}}}
	defer func() { rigMusic = nil }()
	r := newRig(t, tasks.All)
	for _, g := range []string{"news", "lofi", "jazz", "ambient", "rock"} {
		r.k.Taste.Register(sw.Item{ID: "station:" + g, Kind: "station", Name: g + " FM", Ref: "http://radio/" + g, Tags: []string{g}})
	}
	want := map[string]string{"morning": "news", "afternoon": "lofi", "evening": "jazz", "night": "ambient"}[taste.Part(time.Now())]
	time.Sleep(300 * time.Millisecond) // a beat: the favourite asserted
	c, ok := r.k.Taste.Select("station", nil, sw.Context{Part: taste.Part(time.Now())}, nil)
	t.Logf("the taste selects %+v %v; priors %d", c, ok, len(homeOf(r.k.World).W.Taste.Priors))
	t.Logf("something: %s", homeCall(t, r.k, "home_music", map[string]any{"intent": "SOMETHING"}))
	waitHeard(t, r.v, "Something you like now: "+want)
	for i := 0; i < 30; i++ {
		mu.Lock()
		n := len(played)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(played) == 0 || played[0] != "http://radio/"+want {
		t.Fatalf("the character's choice: %v, want %s", played, want)
	}
}

// TestAMoodReachesTheMusic: one mood from the scenes (the planner), carried by the director to the music, which picks
// its expression by the mood's tags (the character) and the taste: calm music; sleep, the music whispers. (With the
// bedroom light, Home Assistant's glow: nina-ha-plugin glow/'s rig test.)
func TestAMoodReachesTheMusic(t *testing.T) {
	var mu sync.Mutex
	var played []string
	var vols []float64
	rigMusic = &music.Host{Backend: haMusic{Call: func(_ context.Context, domain, service string, data map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		switch service {
		case "play_media":
			played = append(played, data["media_content_id"].(string))
		case "volume_set":
			vols = append(vols, data["volume_level"].(float64))
		}
		return nil
	}}, Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}}
	defer func() { rigMusic = nil }()
	r := newRig(t, tasks.All)
	r.k.Taste.Register(sw.Item{ID: "station:drone", Kind: "station", Name: "Drone Zone", Ref: "http://radio/drone", Tags: []string{"ambient", "calm"}})
	r.k.Taste.Register(sw.Item{ID: "station:pop", Kind: "station", Name: "Hits", Ref: "http://radio/pop", Tags: []string{"pop"}})
	time.Sleep(300 * time.Millisecond) // a beat: the moods' picks asserted
	snap := func() ([]string, []float64) {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, played...), append([]float64{}, vols...)
	}
	waitFor := func(what string, ok func() bool) {
		for i := 0; i < 50 && !ok(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !ok() {
			p, v := snap()
			t.Fatalf("never: %s (played %v, volumes %v)", what, p, v)
		}
	}
	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "MOOD", "mood": "calm"})
	waitFor("calm music", func() bool { p, _ := snap(); return len(p) > 0 && p[len(p)-1] == "http://radio/drone" })
	waitHeard(t, r.v, "For a calm mood:")

	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "MOOD", "mood": "sleep"})
	waitFor("the music whispering", func() bool { _, v := snap(); return len(v) > 0 && v[len(v)-1] == 0.12 })
	waitHeard(t, r.v, "The mood turns sleep")
}

// TestAnAPIErrorIsHerStrain: her task model's 503s are a strain (busy), linked to her in the
// world and told through the quantized port: one line per new confidence level (a hint, likely,
// sure), none for a fourth error at the same level; an error that is a bug says nothing; a success
// moves it again.
func TestAnAPIErrorIsHerStrain(t *testing.T) {
	r := newRig(t, tasks.All)
	lines := func() []string {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		var out []string
		for _, c := range r.v.context {
			if strings.Contains(c, "Nina's task model") {
				out = append(out, c)
			}
		}
		return out
	}
	r.k.Strain("mind", errors.New("Function call is missing a thought_signature")) // a bug: no strain
	busy := errors.New("Error 503, Message: This model is currently experiencing high demand.")
	for i := 0; i < 6 && !r.v.heard("Nina's task model: busy: the service is in high demand (sure"); i++ {
		r.k.Strain("mind", busy)
		time.Sleep(250 * time.Millisecond) // a beat: the world settles, the port reads it
	}
	waitHeard(t, r.v, "Nina's task model: busy: the service is in high demand (sure")
	n := len(lines())
	if n < 3 {
		t.Fatalf("the strain did not rise level by level: %q", lines())
	}
	r.k.Strain("mind", busy)
	time.Sleep(400 * time.Millisecond)
	if got := lines(); len(got) != n {
		t.Fatalf("an error at the same level was told again: %q", got)
	}
	r.k.Strain("mind", nil)
	time.Sleep(400 * time.Millisecond)
	if len(lines()) == n {
		t.Fatalf("a success after the strain was not told: %q", lines())
	}
}

// TestNinaTakesItemsOffLists: REMOVE finds the list's own item by its name as said and removes it;
// the shopping list is a list of its own; nothing comes off the person's own calendar.
func TestNinaTakesItemsOffLists(t *testing.T) {
	var mu sync.Mutex
	var calls []map[string]any
	rigAgenda = &agenda.Host{Entities: testHandles, Backend: listed{haAgenda{
		Call: func(_ context.Context, domain, service string, data map[string]any) error {
			mu.Lock()
			defer mu.Unlock()
			d := map[string]any{"service": domain + "." + service}
			for k, v := range data {
				d[k] = v
			}
			calls = append(calls, d)
			return nil
		}}, func(_ context.Context, entity string) ([]string, error) {
		return map[string][]string{"todo.my_tasks": {"Call the plumber", "Buy batteries"}, "todo.shopping_list": {"Milk"}}[entity], nil
	}}}
	defer func() { rigAgenda = nil }()
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_agenda", map[string]any{"intent": "TODO", "summary": "Milk", "calendar": "shopping"}) // the voice put the list there (pero)
	time.Sleep(100 * time.Millisecond)
	homeCall(t, r.k, "home_agenda", map[string]any{"intent": "REMOVE", "summary": "call the plumber"})
	time.Sleep(100 * time.Millisecond)
	homeCall(t, r.k, "home_agenda", map[string]any{"intent": "REMOVE", "summary": "milk", "list": "shopping list"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// "my own calendar" is hers (0.18.3): never refused as the person's (her own events off hers:
	// TestNinaTakesOnlyHerOwnEventsOffACalendar)
	if o := r.k.Home.Call(ctx, "home_agenda", map[string]any{"intent": "REMOVE", "summary": "Dentist", "list": "my own calendar"}); strings.Contains(o.Text, "That calendar is yours") {
		t.Fatalf("off my own calendar: %s %s", o.Status, o.Text)
	}

	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 3 {
		t.Fatalf("calls: %v", calls)
	}
	if c := calls[0]; c["service"] != "todo.add_item" || c["entity_id"] != "todo.shopping_list" || c["item"] != "Milk" {
		t.Fatalf("to the shopping list: %v", c)
	}
	if c := calls[1]; c["service"] != "todo.remove_item" || c["entity_id"] != "todo.my_tasks" || c["item"] != "Call the plumber" {
		t.Fatalf("off my tasks: %v", c)
	}
	if c := calls[2]; c["service"] != "todo.remove_item" || c["entity_id"] != "todo.shopping_list" || c["item"] != "Milk" {
		t.Fatalf("off the shopping list: %v", c)
	}
}

// TestNinaTakesOnlyHerOwnEventsOffACalendar: REMOVE on her calendar (the agenda's remove_cal, aligned with her task's
// google_calendar_remove; nina-controller, 2026-12-12) asks the backend to take off the one event with the words, her
// mark given to tell hers; what the backend left is said, and why. "My own calendar" is hers (0.18.3: the person's
// event on it is left by the backend, as any of theirs). CONTROL: a backend that cannot take events off fails, and that is said.
func TestNinaTakesOnlyHerOwnEventsOffACalendar(t *testing.T) {
	cal := &herCalendar{}
	rigAgenda = &agenda.Host{Entities: testHandles, Backend: cal}
	defer func() { rigAgenda = nil }()
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// what the calendar did is her answer itself (nina-controller, 2026-12-13): taken off, or left and why
	said := func(summary, due, status, words string) {
		t.Helper()
		args := map[string]any{"intent": "REMOVE", "summary": summary, "calendar": "nina"}
		if due != "" {
			args["due"] = due
		}
		if o := r.k.Call(ctx, "home_agenda", args); o.Status != status || !strings.Contains(o.Text, words) {
			t.Fatalf("%s: %s %q, want %s %q", summary, o.Status, o.Text, status, words)
		}
	}
	said("Water the plants", "", "done", `I took "Water the plants (2026-12-08 09:00)" off my calendar.`)
	said("dentist", "", "refused", "That event on my calendar is yours, not one I put there")
	said("team lunch", "", "refused", "has people invited: cancelling it is yours")
	said("water", "2026-12-09", "done", `I took "Water the garden (2026-12-09 09:00)" off my calendar.`)
	said("yoga", "", "refused", "I did not find one event by that name on my calendar")
	// a repeating event, as the person said (nina-controller, 2026-12-13): asked when not said; one; all. CONTROL: a
	// calendar she may only read is said so
	said("swim", "", "refused", "That event on my calendar repeats. Just this one, or all of them?")
	scoped := func(due, scope, words string) {
		t.Helper()
		args := map[string]any{"intent": "REMOVE", "summary": "swim", "calendar": "nina", "scope": scope}
		if due != "" {
			args["due"] = due
		}
		if o := r.k.Call(ctx, "home_agenda", args); o.Status != "done" || !strings.Contains(o.Text, words) {
			t.Fatalf("swim %s: %s %q, want %q", scope, o.Status, o.Text, words)
		}
	}
	scoped("2026-12-15", "one", `I took "Swim (2026-12-15 07:00)" off my calendar, just that one: the others stay.`)
	scoped("", "all", `I took every "Swim (2026-12-08 07:00); Swim (2026-12-15 07:00)" off my calendar.`)
	said("standup", "", "refused", "That calendar is read-only for me, so I can't take it off.")
	// "my own calendar" is hers (0.18.3): the person's own event on it is left, and said so
	said2 := r.k.Home.Call(ctx, "home_agenda", map[string]any{"intent": "REMOVE", "summary": "dentist", "calendar": "my own calendar"})
	if strings.Contains(said2.Text, "That calendar is yours") {
		t.Fatalf("my own calendar refused as the person's: %s %s", said2.Status, said2.Text)
	}
	time.Sleep(300 * time.Millisecond)
	cal.mu.Lock()
	got := strings.Join(cal.asked, "|")
	cal.mu.Unlock()
	if want := "calendar.nina Water the plants  (set by Nina)|calendar.nina dentist  (set by Nina)|calendar.nina team lunch  (set by Nina)|" +
		"calendar.nina water 2026-12-09 (set by Nina)|calendar.nina yoga  (set by Nina)|calendar.nina swim  (set by Nina)|" +
		"calendar.nina swim 2026-12-15 (set by Nina)|calendar.nina swim  (set by Nina)|calendar.nina standup  (set by Nina)|" +
		"calendar.nina dentist  (set by Nina)"; got != want { // the last: "my own calendar", hers (0.18.3)
		t.Fatalf("asked:\n got %q\nwant %q", got, want)
	}
}

// TestACalendarThatTakesNothingOffSaysSo: a backend without agenda.EventRemover (Home Assistant's) takes no event
// off; the removal fails and that is said.
func TestACalendarThatTakesNothingOffSaysSo(t *testing.T) {
	rigAgenda = &agenda.Host{Entities: testHandles, Backend: haAgenda{Call: func(context.Context, string, string, map[string]any) error { return nil }}}
	defer func() { rigAgenda = nil }()
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if o := r.k.Call(ctx, "home_agenda", map[string]any{"intent": "REMOVE", "summary": "Water the plants", "calendar": "nina"}); o.Status != "failed" ||
		o.Text != "It did not reach my calendar, so it is not done." {
		t.Fatalf("a calendar that takes nothing off: %s %q", o.Status, o.Text)
	}
}

// herCalendar is a calendar backend that takes her own events off (agenda.EventRemover): plants is hers, dentist the
// person's, team lunch has guests, water is two events unless a day is given, swim repeats (taken off as the scope
// says, else left), standup is on a calendar she may only read.
type herCalendar struct {
	haAgenda
	mu    sync.Mutex
	asked []string
}

func (c *herCalendar) RemoveHerEvent(_ context.Context, id, words, day, scope, mark string) (agenda.Removal, error) {
	c.mu.Lock()
	c.asked = append(c.asked, id+" "+words+" "+day+" "+mark)
	c.mu.Unlock()
	switch w := strings.ToLower(words); {
	case w == "swim" && scope == agenda.ScopeAll:
		return agenda.Removal{Event: "Swim (2026-12-08 07:00); Swim (2026-12-15 07:00)", Scope: agenda.ScopeAll}, nil
	case w == "swim" && scope == agenda.ScopeOne && day != "":
		return agenda.Removal{Event: "Swim (2026-12-15 07:00)", Scope: agenda.ScopeOne}, nil
	case w == "swim":
		return agenda.Removal{Left: agenda.LeftRepeating, Event: "Swim (2026-12-08 07:00); Swim (2026-12-15 07:00)"}, nil
	case w == "standup":
		return agenda.Removal{Left: agenda.LeftReadonly}, nil
	case strings.Contains(w, "plants"):
		return agenda.Removal{Event: "Water the plants (2026-12-08 09:00)"}, nil
	case w == "dentist":
		return agenda.Removal{Left: agenda.LeftTheirs, Event: "Dentist (2026-12-07 10:00)"}, nil
	case w == "team lunch":
		return agenda.Removal{Left: agenda.LeftShared, Event: "Team lunch (2026-12-10 12:00)"}, nil
	case w == "water" && day != "":
		return agenda.Removal{Event: "Water the garden (2026-12-09 09:00)"}, nil
	}
	return agenda.Removal{Left: agenda.LeftUnclear}, nil
}

// listed is a Home Assistant agenda whose lists' items are given (the test's).
type listed struct {
	haAgenda
	items func(context.Context, string) ([]string, error)
}

func (l listed) Items(ctx context.Context, id string) ([]string, error) { return l.items(ctx, id) }

// TestTheDirectorSeesEveryCall (NINA_TEST_ROUTE=1, the redesign's step 4): a card's call reaches the card
// through the director, its relay in the log (stream tick), none bypassing it.
func TestTheDirectorSeesEveryCall(t *testing.T) {
	if os.Getenv("NINA_TEST_ROUTE") == "" {
		t.Skip("NINA_TEST_ROUTE=1: the intents through the director")
	}
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "NIGHT"})
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "SET", "minutes": 5.0})
	var relayed, bypassed []string
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var f map[string]any
		json.Unmarshal(e.Data, &f)
		switch {
		case e.Kind == "tick-relay" && f["what"] == "intent":
			relayed = append(relayed, f["domain"].(string))
		case e.Kind == "tick-intent-bypass":
			bypassed = append(bypassed, f["domain"].(string))
		}
		return nil
	}, "tick")
	if strings.Join(relayed, " ") != "scenes timers" || len(bypassed) != 0 {
		t.Fatalf("relayed %v, bypassed %v", relayed, bypassed)
	}
}

// TestAGoalGoesThroughTheRules (the redesign's step 6): with Escalate, a goal is the escalate card's: the
// rules start a task when the load is free, and the voice's delegate is gone.
func TestAGoalGoesThroughTheRules(t *testing.T) {
	rigEscalate = true
	defer func() { rigEscalate = false }()
	r := newRig(t, tasks.All)
	names := map[string]bool{}
	for _, tl := range r.k.HomeTools() {
		names[tl.Name] = true
	}
	if !names["home_escalate"] {
		t.Fatalf("no escalate card: %v", names)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if o := r.k.Call(ctx, "home_escalate", map[string]any{"intent": "ESCALATE", "goal": "check the fans"}); o.Status != "done" {
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Stream == "tick" || e.Stream == "reasoning" || e.Stream == "surprise" {
				t.Logf("%s %s %s", e.Stream, e.Kind, e.Data)
			}
			return nil
		})
		t.Fatalf("the goal: %+v", o)
	}
	created := 0
	for i := 0; i < 50 && created == 0; i++ {
		time.Sleep(100 * time.Millisecond)
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "created" {
				created++
			}
			return nil
		}, "task")
	}
	if created != 1 {
		t.Fatalf("tasks created: %d", created)
	}
}

// TestNoEscalateCardWhenItIsOff: without Escalate the voice keeps delegate and sees no escalate card.
func TestNoEscalateCardWhenItIsOff(t *testing.T) {
	r := newRig(t, tasks.All)
	for _, tl := range r.k.HomeTools() {
		if tl.Name == "home_escalate" {
			t.Fatal("the escalate card with Escalate off")
		}
	}
}

// rigWorldBeat: NINA_TEST_WORLD_BEAT (a duration) runs the suite with the semantic world on its own clock
// (the redesign's step 3).
func rigWorldBeat() time.Duration {
	d, _ := time.ParseDuration(os.Getenv("NINA_TEST_WORLD_BEAT"))
	return d
}

// Her explainer reads a domain's rules as the runtime has them from its image (each move's %% meaning), not from
// the sources: a plugin shipped precompiled is explained as one built here.
func TestTheExplainerReadsTheImage(t *testing.T) {
	r := newRig(t, tasks.Mechanisms{})
	if r.k.Explain == nil {
		t.Skip("no explainer in this rig")
	}
	s := r.k.Explain.Script("devices") // her member for the home's devices (HOME-MODEL.md §10 step 7)
	if !strings.Contains(s, "Script of devices") || !strings.Contains(s, "It is already so.") {
		t.Fatalf("the image's script: %.400s", s)
	}
}

// TestHerMemoryComesBeforeEachRequest: with Recall, a task's goal finds what was said and kept before (the log's
// episodes), put before each request once, never piled; the turn that asked for the task (seconds old) is not its
// memory; without Recall, nothing (the memory subject s-556bc2b6, step 1).
func TestHerMemoryComesBeforeEachRequest(t *testing.T) {
	for _, on := range []bool{true, false} {
		r := newRig(t, tasks.Mechanisms{Recall: on})
		now := float64(time.Now().Unix())
		for _, e := range []struct {
			at         float64
			kind, text string
		}{
			{now - 3*86400, "fact", "the person asked me to remember: the plumber comes on Fridays"},
			{now - 86400, "heard", "can the plumber also look at the kitchen tap"},
			{now - 3600, "typed", "invite kit.ora@exampel.org to the plumber visit"}, // a misheard address: never recalled
			{now - 2, "heard", "when is the plumber coming"},                         // the turn itself
		} {
			ev, err := r.k.Log.Append(e.at, "dialog", e.kind, "", "", map[string]any{"text": e.text}, 1)
			if err != nil {
				t.Fatal(err)
			}
			if e.kind == "fact" {
				ev.Stream, ev.Kind = "memory", "fact"
			}
			r.k.Log.Episode(ev, e.text)
		}
		var seen []int
		var first string
		step := func(next *ai.AssistantMessage) providers.FauxResponseStep {
			return func(req ai.TranscriptContext, _ *ai.SimpleStreamOptions, _ *providers.FauxState, _ *ai.Model) *ai.AssistantMessage {
				seen = append(seen, count(req, "EARLIER (from her memory"))
				if first == "" && len(req.Messages) > 0 {
					first = text(req.Messages[0])
				}
				return next
			}
		}
		r.faux.SetResponses([]providers.FauxResponseStep{
			step(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("home_comfort", map[string]any{"intent": "QUERY", "room": "lab"})}, ai.StopToolUse)),
			step(say("On Friday.")),
		})
		wait(t, r.k.Tasks.Delegate("When is the plumber coming?", "info"))
		want := 0
		if on {
			want = 1
		}
		if len(seen) != 2 || seen[0] != want || seen[1] != want {
			t.Fatalf("recall %v: EARLIER per request %v", on, seen)
		}
		if on && (!strings.Contains(first, "I was asked to keep · the person asked me to remember: the plumber comes on Fridays") ||
			!strings.Contains(first, "the person said · can the plumber also look at the kitchen tap") ||
			strings.Contains(first, "when is the plumber coming") ||
			!strings.Contains(first, "the person wrote · invite <an address> to the plumber visit") || strings.Contains(first, "@")) {
			t.Fatalf("her memory: %q", first)
		}
	}
}

// What the card could not place (metishome's Outcome.Unplaced) is a question for the person when a word is missing
// or is none of the type's values (localhost, 2026-12-11). A word the card takes with nothing of the card's there is
// never "which room?" again (claudia, adhoc-to-rules step 2): the only other one the card has is offered, a few are
// named, none or past a handful is the fact. A number is said as a number, and the tag's number the mapper's word
// carries is not said (claudia's H5 nits). CONTROL: an error that is no Unplaced stays unsaid.
func TestWhatTheCardCouldNotPlaceIsAskedOrSaid(t *testing.T) {
	loft := &dagent.Unplaced{Why: dagent.NoneThere, Slot: "room", Type: "room", Word: "loft"}
	handles := func(hs ...string) func(string) []string { return func(string) []string { return hs } }
	many := handles("a", "b", "c", "d", "e", "f", "g")
	for _, c := range []struct {
		u         *dagent.Unplaced
		args      map[string]any
		there     func(string) []string
		want, not string
	}{
		{&dagent.Unplaced{Why: dagent.NotGiven, Slot: "room"}, nil, nil, "Ask the person which room they mean", ""},
		{&dagent.Unplaced{Why: dagent.NotGiven, Slot: "light_group"}, nil, nil, "which light group", ""},
		{&dagent.Unplaced{Why: dagent.NotAValue, Slot: "room", Type: "room", Word: "loft"}, nil, nil, "room 'loft' is not a room here. Ask", ""},
		{&dagent.Unplaced{Why: dagent.NotAValue, Slot: "mode", Type: "mode", Word: "3"}, nil, nil, "mode 3 is not a mode here", "'3'"},
		{loft, nil, nil, "nothing of this kind for room 'loft'. Say plainly that it is not there", "Ask the person which"},
		{loft, nil, handles("bedroom"), "the only one is 'bedroom'. Ask the person whether they mean it", "nothing of this kind"},
		{loft, nil, handles("loft", "bedroom"), "the only one is 'bedroom'", ""},
		{loft, nil, handles("bedroom", "hall"), "Ask the person which they mean: 'bedroom', 'hall'", ""},
		{loft, nil, many, "nothing of this kind for room 'loft'", "'a'"},
		{&dagent.Unplaced{Why: dagent.NoneThere, Slot: "device", Type: "light", Word: "porch light 12"}, map[string]any{"tag_id": 12.0}, nil,
			"for device 'porch light'.", "12"},
		{nil, nil, nil, "", ""},
		{dagent.ParseUnplaced("mapper: no row for verb 'OFF'"), nil, nil, "", ""},
		{dagent.ParseUnplaced("mapper: open /var/lib/x: permission deny"), nil, nil, "", ""},
	} {
		got := unplacedSaid(c.u, c.args, c.there)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%+v: %q, want %q", c.u, got, c.want)
		}
	}
	if s, ok := neededSlot(metishome.Outcome{Status: "refused", Unplaced: &dagent.Unplaced{Why: dagent.NotGiven, Slot: "light_group"}}); !ok || s != "light group" {
		t.Errorf("the loop's neededSlot: %q %v", s, ok)
	}
	if _, ok := neededSlot(metishome.Outcome{Status: "refused", Text: "Nothing was done: it needs a room."}); ok {
		t.Error("CONTROL: neededSlot reads words again")
	}
}

// A card without a standing handle (the scenes' moods), asked for one the home has none of: the call is refused with
// a question naming the moods the card has (Home.Handles), not ended as "it failed". CONTROL: a mood the home has is
// not refused so.
func TestANameTheCardHasNothingForIsSaid(t *testing.T) {
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o := r.k.Call(ctx, "home_scenes", map[string]any{"intent": "MOOD", "mood": "disco inferno"})
	if o.Status != "refused" || !strings.Contains(o.Text, "there is no mood 'disco inferno' for this here. Ask the person which they mean: 'calm', 'cozy'") ||
		o.Unplaced == nil || o.Unplaced.Why != dagent.NoneThere || o.Unplaced.Word != "disco inferno" {
		t.Fatalf("a mood the home has none of: %+v", o)
	}
	if o := r.k.Call(ctx, "home_scenes", map[string]any{"intent": "MOOD", "mood": "calm"}); o.Status == "error" ||
		strings.Contains(o.Text, "nothing of this kind") {
		t.Errorf("CONTROL: a mood the home has: %+v", o)
	}
}

// TestACardOfOneIntentTakesIt: the escalate card's only intent is taken when the voice leaves it out (Pascal,
// 2026-12-13: "stop following the BBC News feed" came with a goal and no intent, and failed as "the call needs an
// intent"). CONTROL: a card of several intents (the agenda's) is never guessed for.
func TestACardOfOneIntentTakesIt(t *testing.T) {
	rigEscalate = true
	defer func() { rigEscalate = false }()
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if o := r.k.Call(ctx, "home_escalate", map[string]any{"goal": "stop following the test feed"}); o.Status != "done" {
		t.Fatalf("a goal with no intent: %+v", o)
	}
	if o := r.k.Call(ctx, "home_agenda", map[string]any{"summary": "Milk"}); o.Status != "error" || !strings.Contains(o.Text, "") {
		t.Fatalf("CONTROL: the agenda with no intent: %+v", o)
	}
	if got := r.k.soleIntent("home_agenda", map[string]any{"summary": "Milk"}); got["intent"] != nil {
		t.Fatalf("CONTROL: an intent guessed for the agenda: %v", got)
	}
}

// TestARuleThatAsksLetsHerCallAgain: a card's refusal made by a rule that asks the person for a slot (the card's
// intent.yaml asks:) reaches her voice with leave to call again with what the person already said, naming the slot;
// which rule made it is read from her log, never from the sentence (nina-controller, 2026-12-13). Reworded, or in
// another language, the answer is told the same. CONTROL: a rule that asks nothing, a rule that asks but an answer
// that is not a refusal, and a question in the words with no asking rule behind it are left as they are.
func TestARuleThatAsksLetsHerCallAgain(t *testing.T) {
	cal := &herCalendar{}
	rigAgenda = &agenda.Host{Entities: testHandles, Backend: cal}
	defer func() { rigAgenda = nil }()
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var card tasks.Tool
	for _, tl := range r.k.HomeToolsFrom(FromVoice) {
		if tl.Name == "home_agenda" {
			card = tl
		}
	}
	if card.Call == nil {
		t.Fatal("no home_agenda among her cards")
	}
	// through her card: the host's answer for a repeating event, and the rule left_repeating that fired for it
	st, text := card.Call(ctx, map[string]any{"intent": "REMOVE", "summary": "swim", "calendar": "nina"})
	if want := "That event on my calendar repeats. Just this one, or all of them? (" + CallAgainWith("scope") + ")"; st != "refused" || text != want {
		t.Fatalf("the voice's card: %s %q\nwant %q", st, text, want)
	}
	if st, text = card.Call(ctx, map[string]any{"intent": "REMOVE", "summary": "dentist", "calendar": "nina"}); strings.Contains(text, "call again") {
		t.Fatalf("a refusal of a rule that asks nothing: %s %q", st, text)
	}
	// the rule, not the words: each answer as if the rule named had just fired
	fired := func(rule string, o metishome.Outcome) string {
		at := r.k.Log.Last()
		if _, err := r.k.Log.Append(r.k.Cfg.Now(), "reasoning", "event", "", "", map[string]any{"rule": rule, "text": o.Text}, 1); err != nil {
			t.Fatal(err)
		}
		return r.k.askedAgain(ctx, "agenda", at, o, 0).Text
	}
	for _, c := range []struct {
		rule, status, text, slot string
	}{
		{"left_repeating[C=nina_cal]", "refused", "Der Termin wiederholt sich.", "scope"},
		{"left_unclear[C=nina_cal]", "refused", "Nothing by that name.", "due"},
		{"left_theirs[C=nina_cal]", "refused", "That one is yours. Which one did you mean? Tell me.", ""},
		{"left_repeating[C=nina_cal]", "done", "I took it off.", ""},
		{"event[C=nina_cal]", "refused", "Just this one, or all of them?", ""},
	} {
		want := c.text
		if c.slot != "" {
			want += " (" + CallAgainWith(c.slot) + ")"
		}
		if got := fired(c.rule, metishome.Outcome{Status: c.status, Text: c.text}); got != want {
			t.Errorf("%s %s %q: %q, want %q", c.rule, c.status, c.text, got, want)
		}
	}
}

// TestTheFirstEventOfACallIsRead: what a call did is read from the log after the row it began at, its very first
// event included (Read takes seq > from; from+1 skipped it: a device command logged first was not seen). CONTROL: with
// no command after the row, none is seen.
func TestTheFirstEventOfACallIsRead(t *testing.T) {
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	at := r.k.Log.Last()
	if r.k.commanded(ctx, at) {
		t.Fatal("a command seen with none logged")
	}
	if _, err := r.k.Log.Append(r.k.Cfg.Now(), "world", "command", "", "", map[string]any{"device": "l1"}, 1); err != nil {
		t.Fatal(err)
	}
	if !r.k.commanded(ctx, at) {
		t.Fatal("the call's first event, a command, was not read")
	}
}
