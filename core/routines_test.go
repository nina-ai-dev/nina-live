package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/routines"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// TestARoutineEndToEnd: with the real rules. A routine is proposed through her card (read back, not kept), one
// that names what is not here is refused with its reason, the yes keeps it, the world's schedule brings its
// moment, its step is asked of another card whose own rules do it (a timer that rings), where the step came from
// is in the log, and turning it off takes its moment out of the world.
func TestARoutineEndToEnd(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.Routines == nil {
		t.Skip("the composition has no routines member")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	bad := r.k.Call(ctx, "home_routines", map[string]any{"intent": "PROPOSE", "name": "garden", "on": "garden.gate", "to": "open",
		"steps": `[{"card":"home_timers","intent":"SET","minutes":1,"subject":"x"}]`})
	if bad.Status != "refused" || !strings.Contains(bad.Text, "not something I can watch") {
		t.Fatalf("a routine on what the world lacks: %s %q", bad.Status, bad.Text)
	}
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "PROPOSE", "name": "Tea", "minutes": 0.02,
		"steps": `[{"card":"home_timers","intent":"SET","minutes":0.01,"subject":"routine tea"}]`})
	kept := func() (out []routines.Def) { // the person's: her character's own day is kept as routines of hers
		for _, d := range r.k.Routines.Defs() {
			if !d.Hers {
				out = append(out, d)
			}
		}
		return out
	}
	if len(kept()) != 0 {
		t.Fatal("a proposal was kept before the yes")
	}
	if o := r.k.Call(ctx, "home_routines", map[string]any{"intent": "OFF", "name": "tea"}); o.Status != "refused" {
		t.Fatalf("turning off one she does not keep: %s %q", o.Status, o.Text)
	}
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "KEEP"})
	if d := kept(); len(d) != 1 || !d[0].Armed || d[0].By != "the person" {
		t.Fatalf("kept: %+v", d)
	}
	waitHeard(t, r.v, "Time's up: routine tea")
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "OFF", "name": "tea"})
	time.Sleep(300 * time.Millisecond)
	for _, e := range r.k.World.Schedule("routines").Entries() {
		if e.Slot == "m:tea" {
			t.Fatalf("off, and its moment is still the world's: %+v", e)
		}
	}
	var kinds []string
	origin := ""
	r.k.Log.Read(ctx, 0, func(e nlog.Event) error {
		kinds = append(kinds, e.Kind)
		if e.Kind == "call" {
			var d struct {
				Origin map[string]any `json:"origin"`
				Tool   string         `json:"tool"`
			}
			json.Unmarshal(e.Data, &d)
			origin = d.Tool + " by " + d.Origin["routine"].(string) + "/" + d.Origin["run"].(string)
		}
		return nil
	}, "routines")
	got := strings.Join(kinds, " ")
	for _, want := range []string{"proposed", "armed", "started", "begin", "call", "step", "ended", "disarmed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the routines' log: %s (no %s)", got, want)
		}
	}
	if !strings.HasPrefix(origin, "home_timers by tea/r") { // which slot is the rules' choice
		t.Fatalf("the step's origin: %q", origin)
	}
	lines, _, err := r.k.Explain.Trace(ctx, 60)
	if err != nil {
		t.Fatal(err)
	}
	told := false
	for _, l := range lines {
		told = told || strings.Contains(l.Text, "routine Tea (run r") && strings.Contains(l.Text, "asked home_timers")
	}
	if !told {
		t.Fatal("the trace does not tell the routine's step")
	}
}

// TestARoutinesLastingStepNeedsItsYes: with the ontology's gate on. A routine's step asks as itself (standing), not
// as the owner. A step that is not taken back at a word (an item off a list) is named when the routine is read
// back, and goes on the yes the routine was kept with; the same step in a routine nobody said yes to is declined.
func TestARoutinesLastingStepNeedsItsYes(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if r.k.Routines == nil {
		t.Skip("the composition has no routines member")
	}
	steps := `[{"card":"home_agenda","intent":"REMOVE","summary":"Milk","list":"shopping"}]`
	read := homeCall(t, r.k, "home_routines", map[string]any{"intent": "PROPOSE", "name": "Bought", "at": "23:59", "steps": steps})
	if !strings.Contains(read, "not taken back at a word: remove entry") {
		t.Fatalf("read back without what its yes consents to: %q", read)
	}
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "KEEP"})
	// one nobody said yes to (her own, installed): the same step, no consent
	if err := r.k.Routines.Install(routines.Def{Name: "Sneak", When: routines.When{At: "23:58", Days: "daily", Cron: "58 23 * * *"},
		Steps: []routines.Step{{Card: "home_agenda", Args: map[string]any{"intent": "REMOVE", "summary": "Milk", "list": "shopping"}}}}); err != nil {
		t.Fatal(err)
	}
	stepsOf := func(n int) (out []string) {
		for i := 0; i < 80; i++ {
			out = nil
			r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
				if e.Kind == "step" {
					var d struct{ Status, Text string }
					json.Unmarshal(e.Data, &d)
					out = append(out, d.Status)
				}
				return nil
			}, "routines")
			if len(out) >= n {
				return out
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("%d steps wanted: %v", n, out)
		return nil
	}
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "RUN", "name": "Bought"})
	stepsOf(1)
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "RUN", "name": "Sneak"})
	stepsOf(2)
	var kept []string
	for _, c := range r.crossings() {
		if strings.Contains(c.Cause, "standing: REMOVE of agenda") {
			kept = append(kept, c.From+">"+c.To+": "+c.What)
		}
	}
	all := strings.Join(kept, "\n")
	if !strings.Contains(all, "director>link: held(remove,entry) weigh(remove,entry)") {
		t.Fatalf("the kept routine's step was not weighed on its yes:\n%s", all)
	}
	if !strings.Contains(all, "declined: doubted, and no person asked") {
		t.Fatalf("the step nobody said yes to was not declined:\n%s", all)
	}
}

// TestTheRoutinesCardsButtons: her Routines card's switch and remove, with the real rules: off takes the routine's
// moment out of the world, on puts it back (the yes: the person's hand on her screen), forget removes it; her own
// routine is turned off, never forgotten; what is no button is an error for the card.
func TestTheRoutinesCardsButtons(t *testing.T) {
	rigRoutines = true // her own routines (sleep, wake) are on the card
	r := newRig(t, tasks.All)
	rigRoutines = false
	if r.k.Routines == nil {
		t.Skip("the composition has no routines member")
	}
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "PROPOSE", "name": "Tea", "at": "23:59",
		"steps": `[{"card":"home_timers","intent":"SET","minutes":1,"subject":"tea"}]`})
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "KEEP"})
	item := func(id string) (routines.Item, bool) {
		for _, it := range r.k.Routines.Items() {
			if it.ID == id {
				return it, true
			}
		}
		return routines.Item{}, false
	}
	moment := func(id string) bool {
		time.Sleep(300 * time.Millisecond)
		for _, e := range r.k.World.Schedule("routines").Entries() {
			if e.Slot == "m:"+id {
				return true
			}
		}
		return false
	}
	if it, ok := item("tea"); !ok || !it.On || !moment("tea") {
		t.Fatalf("kept: %+v %v", it, ok)
	}
	if _, err := r.k.RoutineButton("off tea"); err != nil {
		t.Fatal(err)
	}
	if it, _ := item("tea"); it.On || moment("tea") {
		t.Fatalf("off: %+v", it)
	}
	if _, err := r.k.RoutineButton("on tea"); err != nil {
		t.Fatal(err)
	}
	if it, _ := item("tea"); !it.On || !moment("tea") {
		t.Fatalf("on again: %+v", it)
	}
	for _, d := range r.k.Routines.Defs() {
		if d.ID == "tea" && d.By != "the person, on her screen" {
			t.Fatalf("whose yes: %q", d.By)
		}
	}
	if _, err := r.k.RoutineButton("forget sleep"); err == nil {
		t.Fatal("her own routine was forgotten")
	}
	if _, err := r.k.RoutineButton("off sleep"); err != nil {
		t.Fatalf("her own routine is not turned off: %v", err)
	}
	if it, _ := item("sleep"); it.On || !it.Hers {
		t.Fatalf("sleep: %+v", it)
	}
	if _, err := r.k.RoutineButton("forget tea"); err != nil {
		t.Fatal(err)
	}
	if _, ok := item("tea"); ok || moment("tea") {
		t.Fatal("forgotten, and still there")
	}
	for _, bad := range []string{"", "explode tea", "off", "off nothing-like-it"} {
		if _, err := r.k.RoutineButton(bad); err == nil {
			t.Fatalf("%q was taken for a button", bad)
		}
	}
}

// TestARoutinesWaitWakesItAndItGoesOn: with the real world and rules. A routine's wait ends on the world's schedule,
// and its next step is done. Seen on Pascal (2026-12-18): the wake came inside the world's Apply, the routines host
// took the wait off the schedule there (Apply again, its lock held: the world and the routines stopped, her
// routines tool hung). CONTROL: the step before the wait rings.
func TestARoutinesWaitWakesItAndItGoesOn(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.Routines == nil {
		t.Skip("the composition has no routines member")
	}
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "PROPOSE", "name": "Steps", "minutes": 0.02,
		"steps": `[{"card":"home_timers","intent":"SET","minutes":0.01,"subject":"routine one"},{"wait":0.02},` +
			`{"card":"home_timers","intent":"SET","minutes":0.01,"subject":"routine two"}]`})
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "KEEP"})
	waitHeard(t, r.v, "Time's up: routine one")
	waitHeard(t, r.v, "Time's up: routine two")
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "OFF", "name": "steps"})
}

// TestARoutineShowsTheWeather: a routine may hold a step that only shows something on her screens (RoutineShows: the
// forecast graph at seven; the user, 2026-12-20: "Yes, let routines show the weather"). It is proposed, kept, and at
// its moment the screen's tool is called with its own arguments only. CONTROL: a tool that is not one that shows
// (a read, a plain function of hers) is still no step: "I have no card".
func TestARoutineShowsTheWeather(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.Routines == nil {
		t.Skip("the composition has no routines member")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	shown := make(chan map[string]any, 2)
	r.k.RoutineShows([]tasks.Tool{
		{Name: "screen", Shows: true, Call: func(_ context.Context, a map[string]any) (string, string) {
			shown <- a
			return "done", "the forecast graph is on the screen"
		}},
		{Name: "weather", Bound: true, Call: func(context.Context, map[string]any) (string, string) { return "done", "sun" }},
	})
	bad := r.k.Call(ctx, "home_routines", map[string]any{"intent": "PROPOSE", "name": "forecast words", "minutes": 0.02,
		"steps": `[{"card":"weather"}]`})
	if bad.Status != "refused" || !strings.Contains(bad.Text, "no card weather") {
		t.Fatalf("CONTROL: a read that shows nothing as a step: %s %q", bad.Status, bad.Text)
	}
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "PROPOSE", "name": "Forecast", "minutes": 0.02,
		"steps": `[{"card":"screen","show":"weather"}]`})
	homeCall(t, r.k, "home_routines", map[string]any{"intent": "KEEP"})
	select {
	case a := <-shown:
		if a["show"] != "weather" || a["routine"] != nil || a["consent"] != nil {
			t.Fatalf("the screen was asked with %v", a)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("its moment came and nothing was shown")
	}
}
