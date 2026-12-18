package routines

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

// rig is the host with a small world and the rules' lifecycle played by hand (routines.llp's run rules: what
// consumes what), so the host is tested alone; the real rules are walked in the catalog (joint.yaml) and with the
// core.
type rig struct {
	t      *testing.T
	h      *Host
	mu     sync.Mutex
	now    float64
	vars   map[string]*sw.Var
	sched  map[string]sw.Sched
	watch  map[string]sw.Watch
	calls  []string
	answer map[string]string // a card's status (default done)
	log    []Event
	state  map[string]string // the rules' slots: "" free | under_way | waiting
	fired  []string          // the rules that fired
	flags  map[string]int    // the host's standing facts, as the rules hold them
}

func (r *rig) Set(e sw.Sched) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sched[e.Slot] = e
	return nil
}
func (r *rig) Cancel(slot string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sched, slot)
	delete(r.watch, slot)
	return nil
}
func (r *rig) Entries() []sw.Sched {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []sw.Sched
	for _, e := range r.sched {
		out = append(out, e)
	}
	return out
}

type rigWatches struct{ r *rig }

func (w rigWatches) Set(e sw.Watch) error {
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	w.r.watch[e.Slot] = e
	return nil
}
func (w rigWatches) Cancel(slot string) error {
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	delete(w.r.watch, slot)
	return nil
}
func (w rigWatches) Entries() []sw.Watch {
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	var out []sw.Watch
	for _, e := range w.r.watch {
		out = append(out, e)
	}
	return out
}

func newRig(t *testing.T, past []Event) *rig {
	r := &rig{t: t, now: 1000, vars: map[string]*sw.Var{}, sched: map[string]sw.Sched{}, watch: map[string]sw.Watch{},
		answer: map[string]string{}, state: map[string]string{}}
	r.vars["hall.presence"] = &sw.Var{Kind: sw.VOdds, Odds: 3}
	r.vars["lamp.power"] = &sw.Var{Kind: sw.VCat, Values: []string{"off", "on"}, Cat: sw.Belief{"on": 0.95, "off": 0.05}}
	r.vars["room.temperature"] = &sw.Var{Kind: sw.VGauss, G: sw.Gauss{Mean: 21, Var: 0.1, Known: true}}
	r.h = New(func() float64 { r.mu.Lock(); defer r.mu.Unlock(); return r.now }, func(e Event) {
		r.mu.Lock()
		r.log = append(r.log, e)
		r.mu.Unlock()
	}, past)
	r.h.Read = func(key string) (sw.Var, bool) {
		r.mu.Lock()
		defer r.mu.Unlock()
		v := r.vars[key]
		if v == nil {
			return sw.Var{}, false
		}
		return *v, true
	}
	r.h.Card = func(card string) bool { return strings.HasPrefix(card, "home_") }
	r.h.Call = func(o Origin, card string, args map[string]any) (string, string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.calls = append(r.calls, fmt.Sprintf("%s#%d %s %v by %s", o.Routine, o.Step, card, args["intent"], o.By))
		if s := r.answer[card]; s != "" {
			return s, "the card's own reason"
		}
		return "done", "ok"
	}
	if err := r.h.Attach(r, rigWatches{r}); err != nil {
		t.Fatal(err)
	}
	return r
}

// beat is one beat of the rules: the host's lines in, the rules that can fire, their events back to the host.
func (r *rig) beat() bool {
	if r.flags == nil {
		r.flags = map[string]int{}
	}
	lines := r.h.Tick(r.flags)
	any := len(lines) > 0
	for _, l := range lines {
		atom := l[1:]
		if !strings.Contains(atom, "(") && atom != "moment" { // a standing fact of the host's
			if l[0] == '+' {
				r.flags[atom] = 1
			} else {
				delete(r.flags, atom)
			}
			continue
		}
		if testing.Verbose() {
			r.t.Log("line", l)
		}
		name, arg, _ := strings.Cut(strings.TrimSuffix(atom, ")"), "(")
		if name == "reported" { // what the host reports of a run: reported(E, R), E the report
			name, arg, _ = strings.Cut(arg, ",")
		}
		fire := func(rule string) {
			r.fired = append(r.fired, rule)
			var args []string
			if arg != "" {
				rule += "[R=" + arg + "]"
				args = []string{arg}
			}
			r.h.OnEvent(rule, args, nil)
		}
		switch name {
		case "moment":
			free := ""
			for _, m := range r.h.Members(0) {
				if r.state[m[1]] == "" {
					free = m[1]
					break
				}
			}
			if free == "" {
				r.t.Fatal("no run is to spare")
			}
			arg = free
			r.state[free] = "under_way"
			fire("start")
		case "unmet":
			r.state[arg] = ""
			fire("test_unmet")
		case "step_ok":
			fire("step")
		case "step_no":
			r.state[arg] = ""
			fire("step_refused")
		case "step_hand":
			fire("step_yielded")
		case "pause":
			r.state[arg] = "waiting"
			fire("wait")
		case "wake":
			if r.state[arg] == "waiting" {
				r.state[arg] = "under_way"
				fire("resume")
			}
		case "finish":
			r.state[arg] = ""
			fire("finish")
		case "stop":
			if r.state[arg] == "waiting" {
				fire("stop_waiting")
			} else if r.state[arg] != "" {
				fire("stop_running")
			}
			r.state[arg] = ""
		case "held":
			r.state[arg] = "waiting"
			fire("restore")
		}
	}
	return any
}

// settle beats until the host has nothing more to say (its runs go on in their own time).
func (r *rig) settle() {
	quiet := 0
	for i := 0; i < 400 && quiet < 6; i++ {
		if r.beat() {
			quiet = 0
		} else {
			quiet++
			time.Sleep(2 * time.Millisecond)
		}
	}
}

func (r *rig) ask(intent string, slots map[string]any) {
	r.t.Helper()
	slots["intent"] = intent
	r.h.Before(slots)
	rule := map[string]string{"PROPOSE": "propose", "KEEP": "arm", "OFF": "disarm", "FORGET": "retire", "CHANGE": "revise"}[intent]
	f := r.h.flags
	if f["unsound"] || f["unknown"] {
		return
	}
	slots["by"], slots["turn"] = "mara", "t7"
	r.h.OnEvent(rule, nil, slots)
	time.Sleep(5 * time.Millisecond) // the moment is set in the world
}

func (r *rig) kinds() (out []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.log {
		k := e.Kind
		if e.Status != "" {
			k += ":" + e.Status
		}
		out = append(out, k)
	}
	return out
}

func (r *rig) entry(slot string) sw.Sched   { r.mu.Lock(); defer r.mu.Unlock(); return r.sched[slot] }
func (r *rig) watched(slot string) sw.Watch { r.mu.Lock(); defer r.mu.Unlock(); return r.watch[slot] }
func (r *rig) put(slot string, e sw.Sched)  { r.mu.Lock(); defer r.mu.Unlock(); r.sched[slot] = e }
func (r *rig) nsched() int                  { r.mu.Lock(); defer r.mu.Unlock(); return len(r.sched) }

const evening = `[{"card":"home_lights","intent":"OFF","room":"hall"},{"wait":10},{"card":"home_music","intent":"STOP"}]`

// TestARoutineFromWordsToItsRun: read back, kept at the yes (its moment in the world's schedule), its moment
// comes, its steps are asked of their cards with where they come from, it waits in the world and goes on.
func TestARoutineFromWordsToItsRun(t *testing.T) {
	r := newRig(t, nil)
	r.ask("PROPOSE", map[string]any{"name": "Evening lights", "at": "22:00", "every": "weekdays", "steps": evening})
	if _, ok := r.h.Draft(); !ok || len(r.h.Defs()) != 0 || r.nsched() != 0 {
		t.Fatalf("a proposal is read back, not kept: %v", r.kinds())
	}
	r.ask("KEEP", map[string]any{})
	d := r.h.Defs()
	if len(d) != 1 || !d[0].Armed || d[0].By != "mara" || d[0].Turn != "t7" || r.entry("m:evening_lights").Cron != "0 22 * * 1-5" {
		t.Fatalf("kept: %+v, the schedule %+v", d, r.Entries())
	}
	r.h.Due("m:evening_lights")
	r.settle()
	if want := []string{"evening_lights#0 home_lights OFF by mara"}; !reflect.DeepEqual(r.calls, want) {
		t.Fatalf("calls %v, want %v", r.calls, want)
	}
	if e := r.entry("w:r1"); e.At != 1600 || r.state["r1"] != "waiting" {
		t.Fatalf("the wait is the world's: %+v, the slot %q", r.sched, r.state["r1"])
	}
	r.h.Due("m:evening_lights") // its moment again while its run waits: let go
	r.settle()
	r.mu.Lock()
	r.now = 1600
	r.mu.Unlock()
	r.h.Due("w:r1")
	r.settle()
	if len(r.calls) != 2 || r.calls[1] != "evening_lights#2 home_music STOP by mara" || r.state["r1"] != "" {
		t.Fatalf("calls %v, the slot %q", r.calls, r.state["r1"])
	}
	want := []string{"proposed", "armed", "started", "begin", "step:done", "wait", "ignored", "resumed", "begin", "step:done", "ended:finished"}
	if got := r.kinds(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the log %v, want %v", got, want)
	}
	if s := r.h.Summary(); !strings.Contains(s, "“Evening lights”: at 22:00, weekdays") || !strings.Contains(s, "(on)") {
		t.Fatalf("her context: %s", s)
	}
}

// TestWhatARoutineNamesMustBeHere: a variable the world lacks, a reading it never has, a card she has not, no
// moment, nothing to do: none becomes a routine, each with its reason.
func TestWhatARoutineNamesMustBeHere(t *testing.T) {
	r := newRig(t, nil)
	step := `[{"card":"home_lights","intent":"ON"}]`
	for _, c := range []struct {
		slots map[string]any
		why   string
	}{
		{map[string]any{"name": "a", "on": "garden.gate", "to": "open", "steps": step}, "not something I can watch"},
		{map[string]any{"name": "a", "on": "lamp.power", "to": "dim", "steps": step}, "never \"dim\""},
		{map[string]any{"name": "a", "on": "room.temperature", "to": "warm", "steps": step}, "is a quantity"},
		{map[string]any{"name": "a", "on": "lamp.power", "to": "above 3", "steps": step}, "not a quantity"},
		{map[string]any{"name": "a", "at": "07:00", "steps": `[{"card":"vacuum","intent":"GO"}]`}, "no card vacuum"},
		{map[string]any{"name": "a", "steps": step}, "no moment"},
		{map[string]any{"name": "a", "at": "07:00"}, "nothing to do"},
		{map[string]any{"name": "a", "at": "07:00", "steps": `[{"card":"home_lights"},{"wait":5}]`}, "ends on a wait"},
		{map[string]any{"name": "a", "at": "07:00", "steps": `[{"card":"home_routines","intent":"RUN"}]`}, "does not make or run routines"},
		{map[string]any{"name": "a", "at": "07:00", "if": "hall.presence=maybe", "steps": step}, "yes or no"},
	} {
		r.ask("PROPOSE", c.slots)
		if why := r.h.Why(); !strings.Contains(why, c.why) || !r.h.flags["unsound"] {
			t.Errorf("%v: %q, want … %s …", c.slots, why, c.why)
		}
	}
	if _, ok := r.h.Draft(); ok {
		t.Fatal("an unsound proposal was read back")
	}
	r.ask("OFF", map[string]any{"name": "nothing"})
	if !r.h.flags["unknown"] {
		t.Fatal("a routine she does not keep was known")
	}
}

// TestTheTestReadsTheBelief: at its moment the routine's condition is read from the world; what does not hold, or
// is not sure, stops it there, with the reading as its reason.
func TestTheTestReadsTheBelief(t *testing.T) {
	r := newRig(t, nil)
	r.ask("PROPOSE", map[string]any{"name": "Cool down", "on": "room.temperature", "to": "above 24",
		"if": "hall.presence=yes; lamp.power=on", "steps": `[{"card":"home_air","intent":"ON"}]`})
	r.ask("KEEP", map[string]any{})
	if w := r.watched("m:cool_down"); w.Key != "room.temperature" || w.Thresh != "above" || w.Level != 24 {
		t.Fatalf("its moment is a watch")
	}
	fire := func() { r.h.Changed(sw.Changed{Watch: r.watched("m:cool_down"), Was: "out", Is: "in"}); r.settle() }
	fire()
	if len(r.calls) != 1 {
		t.Fatalf("the test held and it did not run: %v", r.kinds())
	}
	r.mu.Lock()
	r.vars["hall.presence"].Odds = -3
	r.mu.Unlock()
	fire()
	r.mu.Lock()
	r.vars["hall.presence"].Unsure = true
	r.mu.Unlock()
	fire()
	if len(r.calls) != 1 {
		t.Fatalf("it ran with its test unmet: %v", r.calls)
	}
	var whys []string
	for _, e := range r.log {
		if e.Kind == "unmet" {
			whys = append(whys, e.Why)
		}
	}
	if want := []string{"hall.presence is no, not yes", "hall.presence is not sure now"}; !reflect.DeepEqual(whys, want) {
		t.Fatalf("why not: %v, want %v", whys, want)
	}
}

// TestARefusedStepEndsItsRun: a card's refusal is told and the run ends there, its other steps not done (the user's
// decision, 2026-12-18: on Pascal a routine's ON was refused, and its run went on to its wait, then its OFF). CONTROL
// (TestAPersonsHandIsNoRefusal): a step on what a person set by hand a moment ago is left alone, and the run goes on.
func TestARefusedStepEndsItsRun(t *testing.T) {
	r := newRig(t, nil)
	r.answer["home_air"] = "refused"
	r.ask("PROPOSE", map[string]any{"name": "Air", "minutes": 60,
		"steps": `[{"card":"home_air","intent":"ON"},{"wait":60},{"card":"home_air","intent":"OFF"}]`})
	r.ask("KEEP", map[string]any{})
	r.h.Due("m:air")
	r.settle()
	want := []string{"proposed", "armed", "started", "begin", "step:refused", "ended:stopped"}
	if got := r.kinds(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the log %v, want %v", got, want)
	}
	if len(r.calls) != 1 {
		t.Fatalf("calls after the refusal: %v", r.calls)
	}
	for _, e := range r.log {
		if e.Kind == "ended" && !strings.HasPrefix(e.Why, "its step was refused") {
			t.Errorf("ended, why: %q", e.Why)
		}
	}
	if len(r.h.Members(0)) == 0 || r.state["r1"] != "" {
		t.Errorf("its slot not free: %v", r.state)
	}
}

func TestAPersonsHandIsNoRefusal(t *testing.T) {
	r := newRig(t, nil)
	r.h.Touches = func(card string, _ map[string]any) []string {
		if card == "home_music" {
			return []string{"lamp.power"}
		}
		return nil
	}
	r.mu.Lock()
	r.vars["lamp.power"].Src, r.vars["lamp.power"].At = sw.Source{Kind: "person", Who: "mara"}, 900
	r.mu.Unlock()
	r.ask("PROPOSE", map[string]any{"name": "Night", "minutes": 60,
		"steps": `[{"card":"home_lights","intent":"OFF"},{"card":"home_music","intent":"STOP"},{"card":"home_air","intent":"OFF"}]`})
	r.ask("KEEP", map[string]any{})
	if r.entry("m:night").Every != 3600 {
		t.Fatalf("a period: %+v", r.Entries())
	}
	r.h.Due("m:night")
	r.settle()
	want := []string{"proposed", "armed", "started", "begin", "step:done", "step:yielded", "begin", "step:done", "ended:finished"}
	if got := r.kinds(); !reflect.DeepEqual(got, want) {
		t.Fatalf("CONTROL: the log %v, want %v", got, want)
	}
	if len(r.calls) != 2 { // the yielded step asked no card
		t.Fatalf("calls %v", r.calls)
	}
}

// TestOffStopsItsRunAndARestartCarriesOn: a routine turned off while its run waits stops the run; a restart
// rebuilds the routines and a waiting run from the log, and a step under way at the stop is not done twice.
func TestOffStopsItsRunAndARestartCarriesOn(t *testing.T) {
	r := newRig(t, nil)
	r.ask("PROPOSE", map[string]any{"name": "Evening lights", "at": "22:00", "steps": evening})
	r.ask("KEEP", map[string]any{})
	r.h.Due("m:evening_lights")
	r.settle()
	past := append([]Event(nil), r.log...)

	r.ask("OFF", map[string]any{"name": "evening lights"})
	r.settle()
	if r.state["r1"] != "" || r.nsched() != 0 || r.h.Defs()[0].Armed {
		t.Fatalf("off: the slot %q, the schedule %+v", r.state["r1"], r.Entries())
	}

	b := newRig(t, past) // she was restarted while the run waited
	b.put("w:r1", sw.Sched{Slot: "w:r1", At: 1600})
	b.settle()
	if b.state["r1"] != "waiting" || b.entry("m:evening_lights").Cron == "" {
		t.Fatalf("after a restart: the slot %q, the schedule %+v", b.state["r1"], b.Entries())
	}
	b.h.Due("w:r1")
	b.settle()
	if len(b.calls) != 1 || !strings.Contains(b.calls[0], "home_music") || b.state["r1"] != "" {
		t.Fatalf("it went on: %v, the slot %q", b.calls, b.state["r1"])
	}

	c := newRig(t, append(past[:3:3], Event{Kind: "begin", Run: "r1", N: 0, Card: "home_lights"})) // stopped during the first step
	c.settle()
	if len(c.calls) != 0 || c.state["r1"] != "waiting" {
		t.Fatalf("an interrupted step was done again, or the run did not wait: %v %q", c.calls, c.state["r1"])
	}
	if k := c.kinds(); !reflect.DeepEqual(k, []string{"step:interrupted", "resumed", "wait"}) {
		t.Fatalf("the log after the restart: %v", k)
	}
}

// TestHerOwnRoutines: her character's day is kept as routines of hers: installed once, not the person's to forget.
func TestHerOwnRoutines(t *testing.T) {
	r := newRig(t, nil)
	d := Def{Name: "sleep", When: When{At: "22:00", Days: "daily", Cron: "0 22 * * *"}, Steps: []Step{{Card: "home_scenes", Args: map[string]any{"intent": "MOOD", "mood": "sleep"}}}}
	if err := r.h.Install(d); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Install(d); err != nil || len(r.log) != 1 {
		t.Fatalf("installed again: %v %v", err, r.kinds())
	}
	r.ask("FORGET", map[string]any{"name": "sleep"})
	if !r.h.flags["unknown"] || len(r.h.Defs()) != 1 {
		t.Fatal("her own routine was the person's to forget")
	}
	r.h.Due("m:sleep")
	r.settle()
	if len(r.calls) != 1 || !strings.Contains(r.calls[0], "home_scenes MOOD by nina") {
		t.Fatalf("calls %v", r.calls)
	}
}

// TestHerRoutineTurnedOffStaysOff: a routine of hers the person turned off is off after her next start too (she
// installs her character's day at every start: it armed the routine again each time, and the switch on her Routines
// card came back on). A day that changed meanwhile is kept as the new one, still off; the person's own on arms it.
func TestHerRoutineTurnedOffStaysOff(t *testing.T) {
	step := []Step{{Card: "home_scenes", Args: map[string]any{"intent": "MOOD", "mood": "sleep"}}}
	d := Def{Name: "sleep", When: When{At: "22:00", Days: "daily", Cron: "0 22 * * *"}, Steps: step}
	r := newRig(t, nil)
	if err := r.h.Install(d); err != nil || r.entry("m:sleep").Cron != "0 22 * * *" {
		t.Fatalf("installed: %v %+v", err, r.entry("m:sleep"))
	}
	r.ask("OFF", map[string]any{"name": "sleep"})
	if its := r.h.Items(); len(its) != 1 || its[0].On || r.entry("m:sleep").Cron != "" {
		t.Fatalf("not off after the person's off: %+v %+v", its, r.entry("m:sleep"))
	}
	if err := r.h.Install(d); err != nil { // the same start's second install
		t.Fatal(err)
	}
	if k := r.kinds(); !reflect.DeepEqual(k, []string{"armed", "disarmed"}) || r.h.Items()[0].On {
		t.Fatalf("installing it again turned it on: %v", k)
	}
	b := newRig(t, r.log) // her next start: her routines from her log, her day installed again
	if err := b.h.Install(d); err != nil {
		t.Fatal(err)
	}
	if its := b.h.Items(); len(its) != 1 || its[0].On || len(b.log) != 0 || b.entry("m:sleep").Cron != "" {
		t.Fatalf("her next start turned it on again: %+v, logged %v, its moment %+v", its, b.kinds(), b.entry("m:sleep"))
	}
	later := Def{Name: "sleep", When: When{At: "23:00", Days: "daily", Cron: "0 23 * * *"}, Steps: step}
	if err := b.h.Install(later); err != nil { // her character's day changed while it was off
		t.Fatal(err)
	}
	if its := b.h.Items(); len(its) != 1 || its[0].On || its[0].When != "at 23:00, daily" || b.entry("m:sleep").Cron != "" {
		t.Fatalf("the changed day, off: %+v, its moment %+v", its, b.entry("m:sleep"))
	}
	c := newRig(t, append(append([]Event{}, r.log...), b.log...)) // and so it is read from her log
	if its := c.h.Items(); len(its) != 1 || its[0].On || its[0].When != "at 23:00, daily" {
		t.Fatalf("read from her log: %+v", its)
	}
	c.ask("KEEP", map[string]any{"name": "sleep"}) // the person's on
	if its := c.h.Items(); !its[0].On || c.entry("m:sleep").Cron != "0 23 * * *" {
		t.Fatalf("the person's on: %+v, its moment %+v", its, c.entry("m:sleep"))
	}
	if err := c.h.Install(Def{Name: "sleep", When: d.When, Steps: step}); err != nil { // on, and her day changes: on, at its new time
		t.Fatal(err)
	}
	if its := c.h.Items(); !its[0].On || c.entry("m:sleep").Cron != "0 22 * * *" {
		t.Fatalf("on and changed: %+v, its moment %+v", its, c.entry("m:sleep"))
	}
}

// TestItemsForHerScreens: the routines as her Routines card lists them: the person's first, each with its moment and
// what it does in plain words, on or off.
func TestItemsForHerScreens(t *testing.T) {
	h := New(func() float64 { return 1000 }, nil, nil)
	if err := h.Install(Def{Name: "sleep", When: When{At: "22:00", Days: "daily", Cron: "0 22 * * *"},
		Steps: []Step{{Card: "home_scenes", Args: map[string]any{"intent": "MOOD", "mood": "sleep"}}}}); err != nil {
		t.Fatal(err)
	}
	h.apply(Event{Kind: "armed", ID: "tea", Def: &Def{ID: "tea", Name: "Tea", When: When{Key: "kitchen.kettle", To: "on"},
		Steps: []Step{{Card: "home_timers", Args: map[string]any{"intent": "SET", "minutes": 4.0, "subject": "the tea"}}, {Wait: 60},
			{Card: "home_music", Args: map[string]any{"intent": "STOP"}}}}})
	h.apply(Event{Kind: "disarmed", ID: "tea"})
	its := h.Items()
	if len(its) != 2 || its[0].Name != "Tea" || its[0].On || its[0].Hers || !its[1].Hers || !its[1].On {
		t.Fatalf("items: %+v", its)
	}
	if its[0].When != "when kitchen.kettle becomes on" || its[0].Text != "timers: set 4 the tea, then wait for a minute, then music: stop" {
		t.Fatalf("the person's: %q / %q", its[0].When, its[0].Text)
	}
	if its[1].When != "at 22:00, daily" || its[1].Text != "scenes: mood sleep" {
		t.Fatalf("hers: %q / %q", its[1].When, its[1].Text)
	}
}
