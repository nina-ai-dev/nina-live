package held

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

type fakeSched struct{ m map[string]sw.Sched }

func (f *fakeSched) Set(e sw.Sched) error     { f.m[e.Slot] = e; return nil }
func (f *fakeSched) Cancel(slot string) error { delete(f.m, slot); return nil }
func (f *fakeSched) Entries() []sw.Sched {
	var out []sw.Sched
	for _, e := range f.m {
		out = append(out, e)
	}
	return out
}

type fakeWatches struct{ m map[string]sw.Watch }

func (f *fakeWatches) Set(e sw.Watch) error     { f.m[e.Slot] = e; return nil }
func (f *fakeWatches) Cancel(slot string) error { delete(f.m, slot); return nil }
func (f *fakeWatches) Entries() []sw.Watch {
	var out []sw.Watch
	for _, e := range f.m {
		out = append(out, e)
	}
	return out
}

// travel's watch: as nina-travel-plugin's ontology.yaml says it.
var travel = Spec{Provider: "travel", Class: "journey", Read: "travel_journeys", Time: "at", Before: []float64{60, 30, 10},
	Again: "held.changes", Until: "held.arrives", Yes: "held.disrupted", Words: "held.disruption", Who: "source",
	Variable: "disrupted", Edge: "ahead(disruption, outside)", Going: "leg"}

const (
	leaves = 1796891220.0 // 2026-12-10T08:27:00Z
	fine   = `{"journeys":[],"held":{"runs":true,"disrupted":false,"arrives":"2026-12-10T09:58:00Z","changes":["2026-12-10T09:30:00Z"]},"source":"Transitous, https://transitous.org/sources/"}`
	bad    = `{"journeys":[],"held":{"runs":true,"disrupted":true,"disruption":"TX 597 from Altstadt Hbf is cancelled","arrives":"2026-12-10T09:58:00Z","changes":[]},"source":"Transitous, https://transitous.org/sources/"}`
)

type rig struct {
	h        *Host
	now      float64
	answer   string
	applied  []semhome.Event
	told     [][]string
	conclude []string
	said     []string
	log      []Event
	s        *fakeSched
	w        *fakeWatches
}

func newRig(t *testing.T, past []Event) *rig {
	r := &rig{now: leaves - 3*3600, answer: fine, s: &fakeSched{m: map[string]sw.Sched{}}, w: &fakeWatches{m: map[string]sw.Watch{}}}
	r.h = New(func() float64 { return r.now }, func(e Event) { r.log = append(r.log, e) }, past)
	r.h.Specs["travel/journey"] = travel
	r.h.Read = func(_ context.Context, provider, tool string, args map[string]any) (json.RawMessage, error) {
		if provider != "travel" || tool != "travel_journeys" || args["trips"] == nil {
			t.Errorf("read %s %s %v", provider, tool, args)
		}
		return json.RawMessage(r.answer), nil
	}
	r.h.Apply = func(e semhome.Event) error { r.applied = append(r.applied, e); return nil }
	r.h.Tell = func(atoms ...string) ([]string, error) { r.told = append(r.told, atoms); return r.conclude, nil }
	r.h.Say = func(level, text string) { r.said = append(r.said, level+": "+text) }
	if err := r.h.Attach(r.s, r.w); err != nil {
		t.Fatal(err)
	}
	return r
}

// A journey held (nina-narratives ontology/fields/travel.yaml watch:): read at once and written as its provider's
// statement; watched no to yes; read again 60, 30 and 10 minutes before it leaves and at its change; its firing told
// to her rules as ahead(disruption,outside) with coming(journey) (going(leg) once it left), said once when they
// conclude threatened, naming whose word it is; over after it arrives, and everything of it dropped. CONTROLS: her
// rules concluding nothing, nothing said; a class the provider does not let her hold, a time that does not read.
func TestAJourneyHeldIsReadWatchedToldAndDropped(t *testing.T) {
	r := newRig(t, nil)
	args := map[string]any{"from_id": "a", "to_id": "b", "at": "2026-12-10T08:27:00Z", "trips": []any{"t1", "t2"}}
	out, err := r.h.Hold(context.Background(), "travel", "journey", "the 8:27 to Neustadt", args)
	if err != nil || !strings.Contains(out, "Transitous reports nothing against it now") || !strings.Contains(out, "60, 30, 10 minutes") {
		t.Fatalf("held: %q %v", out, err)
	}
	id := r.h.Things()[0].ID
	if !strings.HasPrefix(id, "journey_") || strings.Contains(id, ".") {
		t.Fatalf("its id: %s", id)
	}
	if e := r.applied[0]; e.Kind != "state" || e.ID != id || e.Var != "disrupted" || e.Value != "no" || !strings.HasPrefix(e.Member, "Transitous") {
		t.Fatalf("its statement: %+v", e)
	}
	if w := r.w.m[id]; w.Key != id+".disrupted" || w.From != "no" || w.To != "yes" {
		t.Fatalf("its watch: %+v", w)
	}
	if e := r.s.m[id]; e.At != leaves-3600 || e.Subject != "the 8:27 to Neustadt" {
		t.Fatalf("read again an hour before: %+v", e)
	}
	if again, _ := r.h.Hold(context.Background(), "travel", "journey", "", args); !strings.Contains(again, "already held") {
		t.Errorf("held twice: %s", again)
	}
	// an hour before: disrupted
	r.now, r.answer = leaves-3600, bad
	r.h.due(id)
	if e := r.applied[len(r.applied)-1]; e.Value != "yes" || e.Ref != "TX 597 from Altstadt Hbf is cancelled" {
		t.Fatalf("disrupted: %+v", e)
	}
	if e := r.s.m[id]; e.At != leaves-1800 {
		t.Fatalf("next, half an hour before: %+v", e)
	}
	// the watch fired: her rules told; CONTROL first: they conclude nothing, nothing said
	r.h.changed(sw.Changed{Watch: sw.Watch{Owner: Owner, Slot: id}, Was: "no", Is: "yes"})
	if len(r.said) != 0 || strings.Join(r.told[0], " ") != "ahead(disruption,outside) coming(journey)" {
		t.Fatalf("CONTROL: told %v, said %v", r.told, r.said)
	}
	// CONTROL (A13): a threat her agency does not say now (no say_now) is not said: no prefix of a conclusion decides
	r.conclude = []string{"coming(journey)", "threatened(journey,disruption)"}
	r.h.Replan = func(string, string) string { t.Error("CONTROL: replanned what was not said"); return "" }
	r.h.changed(sw.Changed{Watch: sw.Watch{Owner: Owner, Slot: id}, Was: "no", Is: "yes"})
	if len(r.said) != 0 {
		t.Fatalf("CONTROL: said with no say_now: %v", r.said)
	}
	// as her rules now conclude
	r.conclude = []string{"coming(journey)", "threatened(journey,disruption)", "say_now(journey)"}
	var replanned []string // her planner is asked what to do about it, and its answer is part of what she is told
	r.h.Replan = func(class, by string) string { replanned = append(replanned, class+" "+by); return " A WAY." }
	r.h.changed(sw.Changed{Watch: sw.Watch{Owner: Owner, Slot: id}, Was: "no", Is: "yes"})
	if len(r.said) != 1 || !strings.HasPrefix(r.said[0], "important: Transitous says of the 8:27 to Neustadt: TX 597 from Altstadt Hbf is cancelled.") ||
		!strings.Contains(r.said[0], "(Transitous's)") || !strings.Contains(r.said[0], "reserve, buy or let go of nothing yourself") ||
		!strings.HasSuffix(r.said[0], " A WAY.") {
		t.Fatalf("said: %v", r.said)
	}
	if len(replanned) != 1 || replanned[0] != "journey disruption" {
		t.Fatalf("replanned (CONTROL: not on the firing her rules did not call threatened): %v", replanned)
	}
	r.h.Replan = nil
	// while it goes: going(leg)
	r.now = leaves + 60
	r.h.changed(sw.Changed{Watch: sw.Watch{Owner: Owner, Slot: id}, Was: "no", Is: "yes"})
	if got := strings.Join(r.told[len(r.told)-1], " "); got != "ahead(disruption,outside) going(leg)" {
		t.Fatalf("under way: %s", got)
	}
	// a restart: rebuilt from the log; the world's schedule and watches made to agree
	r2 := newRig(t, r.log)
	if th := r2.h.Things(); len(th) != 1 || th[0].Is != "yes" || th[0].Until != 1796896680 {
		t.Fatalf("rebuilt: %+v", th)
	}
	if _, ok := r2.s.m[id]; !ok {
		t.Fatal("its schedule not set again")
	}
	if _, ok := r2.w.m[id]; !ok {
		t.Fatal("its watch not set again")
	}
	stale := &fakeSched{m: map[string]sw.Sched{"journey_gone": {Slot: "journey_gone"}}}
	if err := r2.h.Attach(stale, &fakeWatches{m: map[string]sw.Watch{"journey_gone": {}}}); err != nil || len(stale.m) != 1 || stale.m["journey_gone"].Slot != "" {
		t.Fatalf("CONTROL: a stale entry stays: %v %v", stale.m, err)
	}
	// it arrived: over, everything dropped
	r.now = 1796896680 + 1
	r.h.due(id)
	if len(r.h.Things()) != 0 || len(r.s.m) != 0 || len(r.w.m) != 0 {
		t.Fatalf("not dropped: %v %v %v", r.h.Things(), r.s.m, r.w.m)
	}
	if e := r.applied[len(r.applied)-1]; e.Kind != "forget" || e.ID != id {
		t.Fatalf("its statement not forgotten: %+v", e)
	}
	if r.log[len(r.log)-1].Kind != "over" {
		t.Fatalf("logged: %+v", r.log[len(r.log)-1])
	}
	// CONTROLS: refused
	for _, c := range []struct {
		class string
		args  map[string]any
	}{{"parcel", args}, {"journey", map[string]any{"at": "tomorrow at 8"}}, {"journey", map[string]any{"at": "2026-12-09T00:00:00Z"}}} {
		if _, err := r.h.Hold(context.Background(), "travel", c.class, "", c.args); err == nil {
			t.Errorf("CONTROL: held %s %v", c.class, c.args)
		}
	}
}

// A first reading that is already yes, after a hold whose read failed, is a firing (the watch began there). The
// person lets a journey go: dropped. CONTROL: a spec that is not whole is refused.
func TestAFirstYesFiresAndAReleaseDrops(t *testing.T) {
	r := newRig(t, nil)
	r.h.Read = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return json.RawMessage(`{"error": "down"}`), nil
	}
	args := map[string]any{"at": "2026-12-10T08:27:00Z", "trips": "t1"}
	out, err := r.h.Hold(context.Background(), "travel", "journey", "", args)
	if err != nil || !strings.Contains(out, "did not answer") {
		t.Fatalf("held: %q %v", out, err)
	}
	id := r.h.Things()[0].ID
	r.h.Read = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return json.RawMessage(bad), nil
	}
	r.conclude = []string{"threatened(journey,disruption)", "say_now(journey)"}
	r.now = leaves - 3600
	r.h.due(id)
	if len(r.said) != 1 || !strings.Contains(r.said[0], "says of the journey held: TX 597") {
		t.Fatalf("said: %v", r.said)
	}
	if err := r.h.Release(id); err != nil || len(r.h.Things()) != 0 || len(r.s.m) != 0 || r.log[len(r.log)-1].Kind != "release" {
		t.Fatalf("released: %v", err)
	}
	if err := r.h.Release(id); err == nil {
		t.Error("CONTROL: released twice")
	}
	s := travel
	s.Yes, s.Edge = "", "ahead(disruption"
	if err := s.Check(); err == nil || !strings.Contains(err.Error(), "no yes_when") {
		t.Errorf("CONTROL: a spec not whole: %v", err)
	}
	if err := travel.Check(); err != nil {
		t.Errorf("travel's: %v", err)
	}
}

// Held inside its last window (ten minutes before a direct train, no later change): read once more halfway to its
// time, and at its time, where it was never read again (nina-controller's live gate, 2026-12-10); a disruption there
// is told. CONTROLS: held hours ahead, its befores and then its time, no halfway read; held after its time, neither;
// rebuilt from a log that kept no hold time, its time still read and no halfway one.
func TestAThingHeldInsideItsLastWindowIsReadAgainBeforeAndAtItsTime(t *testing.T) {
	r := newRig(t, nil)
	r.now = leaves - 600 + 1 // just inside the last window
	r.answer = `{"journeys":[],"held":{"runs":true,"disrupted":false,"arrives":"2026-12-10T09:58:00Z","changes":[]},"source":"Transitous"}`
	args := map[string]any{"at": "2026-12-10T08:27:00Z", "trips": "t1"}
	if _, err := r.h.Hold(context.Background(), "travel", "journey", "", args); err != nil {
		t.Fatal(err)
	}
	id := r.h.Things()[0].ID
	half := r.now + (leaves-r.now)/2
	if e := r.s.m[id]; e.At != half {
		t.Fatalf("read again halfway: %v, want %v", e.At, half)
	}
	r.now = half
	r.h.due(id)
	if e := r.s.m[id]; e.At != leaves {
		t.Fatalf("then at its time: %v", e.At)
	}
	r.now, r.answer, r.conclude = leaves, bad, []string{"threatened(leg,disruption)", "say_now(leg)"} // under way: going(leg)
	r.h.due(id)
	if e := r.applied[len(r.applied)-1]; e.Value != "yes" || e.Ref != "TX 597 from Altstadt Hbf is cancelled" {
		t.Fatalf("its disruption at its time not read: %+v", e)
	}
	r.h.changed(sw.Changed{Watch: sw.Watch{Owner: Owner, Slot: id}, Was: "no", Is: "yes"}) // the world's watch
	if len(r.said) != 1 || !strings.Contains(r.said[0], "TX 597 from Altstadt Hbf is cancelled") {
		t.Fatalf("its disruption at its time not told: %v", r.said)
	}
	if e := r.s.m[id]; e.At != 1796896680 {
		t.Fatalf("then its end, nothing more before: %v", e.At)
	}

	// CONTROL: held hours ahead: 60, 30, 10 minutes before, at its time, at its change, its end; no halfway read
	r = newRig(t, nil)
	if _, err := r.h.Hold(context.Background(), "travel", "journey", "", map[string]any{"at": "2026-12-10T08:27:00Z", "trips": "t2"}); err != nil {
		t.Fatal(err)
	}
	th := r.h.Things()[0]
	var got []float64
	for now := r.now; ; {
		x := th.next(now)
		got = append(got, x-leaves)
		if x >= th.Until {
			break
		}
		now = x
	}
	if want := []float64{-3600, -1800, -600, 0, 3780, 5460}; !equal(got, want) {
		t.Fatalf("its reads (from its time): %v, want %v", got, want)
	}

	// CONTROL: held after its time (it left a minute ago): no read before or at it, only its change and its end
	th.Held = leaves + 60
	if x := th.next(th.Held); x != leaves+3780 {
		t.Fatalf("held after its time: %v", x-leaves)
	}
	// CONTROL: no hold time (an older log): no halfway read; its time is still read
	th.Held = 0
	if x := th.next(leaves - 300); x != leaves {
		t.Fatalf("no hold time: %v", x-leaves)
	}
}

// What she got wrong in the live gate (2026-12-10), answered: its read tool named as its provider is the same thing,
// held; a provider that is none says what can be held and that the provider is the plugin's name; its time missing,
// or not a time, says which argument and in what form. CONTROL: a class nobody lets her hold is still refused.
func TestHoldsErrorsSayWhatToGive(t *testing.T) {
	r := newRig(t, nil)
	if out, err := r.h.Hold(context.Background(), "travel_journeys", "journey", "", map[string]any{"at": "2026-12-10T08:27:00Z", "trips": "t1"}); err != nil || !strings.HasPrefix(out, "Held (journey_") {
		t.Fatalf("its read tool for its provider: %q %v", out, err)
	}
	for _, c := range []struct {
		provider, class string
		args            map[string]any
		want            []string
	}{
		{"trains", "journey", nil, []string{`provider "trains"`, "the plugin's name, not its tool's", `thing "journey", provider "travel" (its read: travel_journeys)`}},
		{"travel", "parcel", nil, []string{`thing "parcel": nothing to hold`}},
		{"travel", "journey", map[string]any{"from": "Altstadt Hbf", "to": "Neustadt"}, []string{"args.at is missing", "travel_journeys's answer", "2026-12-10T08:00:00+01:00"}},
		{"travel", "journey", map[string]any{"at": "00:08"}, []string{`args.at "00:08" is not a time`, "with its date and offset"}},
	} {
		_, err := r.h.Hold(context.Background(), c.provider, c.class, "", c.args)
		if err == nil {
			t.Errorf("CONTROL: held %s %s %v", c.provider, c.class, c.args)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s %s: %q lacks %q", c.provider, c.class, err, w)
			}
		}
	}
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
