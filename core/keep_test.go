package core

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/nina-ai-dev/nina-live/homedomain"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/world"
)

// keptRig: a rig with her ontology's gate on the log at path, rules.keep on or off.
func keptRig(t *testing.T, path string, on bool) *rig {
	t.Helper()
	withOntology(t, ontologyDir(t))
	rigLog, rigConfig = path, func(c *Config) { c.RulesKeep = on }
	defer func() { rigLog, rigConfig = "", nil }()
	r := newRig(t, tasks.Mechanisms{})
	if r.k.gate == nil {
		t.Skip("no gate")
	}
	return r
}

// tellHer: what her host tells her director of the world (nothing carried out), with the home held.
func tellHer(t *testing.T, r *rig, atoms ...string) {
	t.Helper()
	var err error
	r.k.Home.Hold(func() { _, err = r.k.gate.L.Consider(ontolink.Frame{}, r.k.knownOnly(atoms)...) })
	if err != nil {
		t.Fatal(err)
	}
}

func holdsAtom(r *rig, atom string) bool { return slices.Contains(r.k.Home.DirectorHolds(), atom) }

// keptRow: her start's row of what her director kept (stream ontology, kind kept).
func keptRow(t *testing.T, r *rig) map[string]any {
	t.Helper()
	var row map[string]any
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Stream == "ontology" && e.Kind == "kept" {
			row = map[string]any{}
			json.Unmarshal(e.Data, &row)
		}
		return nil
	})
	return row
}

// stopped: the rig's clean stop (a snapshot, the world stream before it pruned).
func stopped(r *rig) {
	r.stop()
	time.Sleep(400 * time.Millisecond)
}

// What her director keeps outlives a clean restart: cooking going, told before it, is going after it, and nothing is
// asked again (the stop's snapshot carries it). CONTROL: rules.keep off, it starts empty, as before.
func TestHerDirectorsMemoryOutlivesARestart(t *testing.T) {
	for _, on := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "nina.db")
		r := keptRig(t, path, on)
		tellHer(t, r, "noted(begin,cooking)")
		if !holdsAtom(r, "going(cooking)") {
			t.Fatalf("keep %v: told cooking began, her director does not hold it going", on)
		}
		stopped(r)
		again := keptRig(t, path, on)
		if got := holdsAtom(again, "going(cooking)"); got != on {
			t.Errorf("keep %v: going(cooking) after the restart: %v", on, got)
		}
		row := keptRow(t, again)
		if !on {
			if row != nil {
				t.Errorf("CONTROL: keep off, yet a kept row: %v", row)
			}
			continue
		}
		if row == nil || row["asked"] != nil && row["asked"] != float64(0) || row["holds"] == float64(0) {
			t.Errorf("a clean restart: %v (want nothing asked again, something held)", row)
		}
	}
}

// After a crash (no stop, no snapshot of hers) her director's questions since its last kept memory are asked again,
// in order and with their seeds, and it holds what it held: nothing of them is carried out or said. The row says how
// many and how long (the numbers the switch waits on).
func TestAfterACrashHerDirectorsQuestionsAreAskedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	r := keptRig(t, path, true)
	tellHer(t, r, "noted(begin,cooking)")
	tellHer(t, r, "noted(begin,cooking)", "noted(end,cooking)")
	tellHer(t, r, "noted(begin,cooking)")
	want := r.k.keptNow()
	again := keptRig(t, path, true) // the first never stopped: its start's kept, then its questions
	row := keptRow(t, again)
	if n, _ := row["asked"].(float64); n < 3 {
		t.Fatalf("asked again: %v (want the three questions at least)", row)
	}
	if !holdsAtom(again, "going(cooking)") {
		t.Errorf("going(cooking) not rebuilt")
	}
	if got := again.k.keptNow(); got == nil || fmt.Sprint(got.Kept) != fmt.Sprint(want.Kept) {
		t.Errorf("rebuilt %v, held %v", got, want)
	}
	t.Logf("asked again: %v in %v ms", row["asked"], row["ms"])
	for _, s := range again.v.notes {
		if strings.Contains(s, "cooking") {
			t.Errorf("said while asking again: %q", s)
		}
	}
}

// A kept memory of another image (or another declaration) is not restored: her director starts empty, as without it,
// and her start says why. CONTROL: the restart above restores it.
func TestAKeptMemoryOfAnotherImageIsNotRestored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	r := keptRig(t, path, true)
	tellHer(t, r, "noted(begin,cooking)")
	stopped(r)
	r.k.Log.Append(r.k.Cfg.Now(), world.Stream, "kept", "", "", world.DirectorPart{Kept: map[string]int{"going(cooking)": 1}, Key: "0123456789ab/asker"}, 1)
	again := keptRig(t, path, true)
	if holdsAtom(again, "going(cooking)") {
		t.Errorf("another image's memory was restored")
	}
	if row := keptRow(t, again); row == nil || !strings.Contains(fmt.Sprint(row["refused"]), "another's") {
		t.Errorf("not said why: %v", row)
	}
}

// What a package had going ended with her restart, and she says so; with her director's memory back, her director
// hears it ended too, by its class, so what it holds agrees with what she says. CONTROL: a record without its class
// (an older one) tells it nothing, and it still holds it going.
func TestWhatEndedWithHerRestartIsOverForHerDirectorToo(t *testing.T) {
	for _, class := range []string{"cooking", ""} {
		path := filepath.Join(t.TempDir(), "nina.db")
		r := keptRig(t, path, true)
		tellHer(t, r, "noted(begin,cooking)")
		r.k.Log.Append(r.k.Cfg.Now(), "packages", "going", "", "", map[string]goingRecord{"p3": {Plugin: "griddle", About: "pancakes", Class: class}}, 1)
		stopped(r)
		again := keptRig(t, path, true)
		if !holdsAtom(again, "going(cooking)") {
			t.Fatalf("class %q: not restored", class)
		}
		if err := again.k.LoadPackage(PluginPackage{Pkg: griddlePackage(t, "griddle")}); err != nil {
			t.Fatal(err)
		}
		rows := again.packageRows("ended-at-restart")
		if len(rows) != 1 || fmt.Sprint(rows[0]["said"]) != "[the pancakes (griddle)]" {
			t.Fatalf("class %q: not said: %+v", class, rows)
		}
		if got := holdsAtom(again, "going(cooking)"); got != (class == "") {
			t.Errorf("class %q: going(cooking) after she said it ended: %v (%+v)", class, got, rows[0])
		}
	}
}

// The world: a question a reading asked is held with the readings and written with them; one of a person's is
// written at once. CONTROL: with nothing held (HoldMost negative) the reading's is written at once too.
func TestAReadingsQuestionIsWrittenWithTheReadings(t *testing.T) {
	if !fromReading([]string{"became(humidity,here,high)", "pursuing(humidity)"}) || fromReading([]string{"noted(begin,cooking)"}) {
		t.Fatal("what a reading's question is")
	}
	for _, hold := range []float64{0, -1} {
		L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer L.Close()
		root, _ := filepath.Abs("../catalog")
		W, _, err := world.Open(context.Background(), L, world.Config{Map: filepath.Join(root, "world", "home.map.json"), Params: homedomain.Params(), New: homedomain.Of(filepath.Join(root, "world", "home.map.json")), Code: "test", HoldMost: hold})
		if err != nil {
			t.Fatal(err)
		}
		count := func() (n int) {
			L.Read(context.Background(), 0, func(e nlog.Event) error {
				if e.Kind == "asked" {
					n++
				}
				return nil
			})
			return
		}
		W.Asked(world.Asked{At: 1, Atoms: []string{"became(humidity,here,high)"}, Seed: 3}, true, nil)
		if n := count(); (hold >= 0) != (n == 0) {
			t.Errorf("hold %v: the reading's question written at once: %d", hold, n)
		}
		W.Asked(world.Asked{At: 2, Atoms: []string{"noted(begin,cooking)"}, Seed: 5}, false, nil)
		if n := count(); n != 2 {
			t.Errorf("hold %v: a person's question, and what was held before it: %d written", hold, n)
		}
	}
}

// A replay that fails at a start does not keep her from starting (nina-controller, 2026-12-14): her director is built
// again and starts empty, as for a refused key; the failure is a diagnostic and her start's row says "started anew",
// why, and the questions dropped; the kept part is written anew from there (a restart after it restores that). Two
// ways it fails: a memory that is not put back, and a question that fails when asked again. CONTROL: the same log
// with no failing step restores and asks again, as after a crash.
func TestAReplayThatFailsStartsHerDirectorAnew(t *testing.T) {
	for _, how := range []string{"control", "memory", "question", "row", "asked row", "atom"} {
		path := filepath.Join(t.TempDir(), "nina.db")
		r := keptRig(t, path, true)
		key := r.k.keptNow().Key
		if how == "memory" { // her key, and an atom that is no memory of her director's
			r.k.Log.Append(r.k.Cfg.Now(), world.Stream, "kept", "", "", world.DirectorPart{Kept: map[string]int{"noted(begin,cooking)": 1}, Key: key}, 1)
		}
		if how == "row" { // a kept row that is no director part (claudia's case 10, json)
			r.k.Log.Append(r.k.Cfg.Now(), world.Stream, "kept", "", "", map[string]any{"kept": "not a memory", "key": key}, 1)
		}
		if how == "atom" { // a kept atom that does not parse (claudia's case 10, atom)
			r.k.Log.Append(r.k.Cfg.Now(), world.Stream, "kept", "", "", world.DirectorPart{Kept: map[string]int{"going(cooking": 1}, Key: key}, 1)
		}
		r.k.Log.Append(r.k.Cfg.Now(), world.Stream, "asked", "", "", world.Asked{At: 1, Atoms: []string{"noted(begin,cooking)"}, Seed: 3}, 1)
		if how == "asked row" { // a question whose row does not parse: what was asked after the kept part is not known
			r.k.Log.Append(r.k.Cfg.Now(), world.Stream, "asked", "", "", map[string]any{"atoms": "not a question"}, 1)
		}
		if how == "question" { // a question her rules refuse (an atom that is not her host's to put in)
			r.k.Log.Append(r.k.Cfg.Now(), world.Stream, "asked", "", "", world.Asked{At: 2, Atoms: []string{"nonsense(x)"}, Seed: 5}, 1)
		}
		again := keptRig(t, path, true) // the first never stopped: a crash; this one starts
		row := keptRow(t, again)
		diag := false
		again.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			diag = diag || e.Stream == nlog.DiagnosticStream && strings.Contains(string(e.Data), "started anew")
			return nil
		})
		if how == "control" {
			if !holdsAtom(again, "going(cooking)") || row["outcome"] != nil || diag {
				t.Errorf("CONTROL: going(cooking) %v, row %v, diagnostic %v", holdsAtom(again, "going(cooking)"), row, diag)
			}
			continue
		}
		if holdsAtom(again, "going(cooking)") {
			t.Errorf("%s: her director was not started anew: it holds going(cooking)", how)
		}
		if row["outcome"] != "started anew" || row["why"] == nil || row["dropped"] == nil {
			t.Errorf("%s: her start's row does not say it: %v", how, row)
		}
		if !diag {
			t.Errorf("%s: no diagnostic", how)
		}
		t.Logf("%s: %v (dropped %v)", how, row["why"], row["dropped"])
		tellHer(t, again, "noted(begin,cooking)") // her director answers, and what it keeps is written anew
		if !holdsAtom(again, "going(cooking)") {
			t.Fatalf("%s: started anew, her director does not answer", how)
		}
		stopped(again)
		third := keptRig(t, path, true)
		if !holdsAtom(third, "going(cooking)") {
			t.Errorf("%s: the part written anew was not restored at the next start", how)
		}
		if row := keptRow(t, third); row["outcome"] != nil {
			t.Errorf("%s: the next start started anew again: %v", how, row)
		}
	}
}

// askedWritten: the questions to her director written to her log (rules.keep).
func askedWritten(t *testing.T, r *rig) int {
	t.Helper()
	n := 0
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Stream == world.Stream && e.Kind == "asked" {
			n++
		}
		return nil
	})
	return n
}

// stepsForEver: a director whose every answer asks for another step (a rule that would, a bug).
type stepsForEver struct{ n *int }

func (d stepsForEver) Question(atoms ...string) ([]string, error) {
	*d.n++
	return []string{stepWanted}, nil
}

// Her host gives next steps at once while her rules ask for them, each written as a question, and at most stepCap
// after one question: a director that asks for ever is cut there, and the cut is logged; her host never sees the
// request. CONTROL: a director that asks for none is asked once.
func TestHerHostsStepsAreCapped(t *testing.T) {
	r := keptRig(t, filepath.Join(t.TempDir(), "nina.db"), true)
	before := askedWritten(t, r)
	var n int
	d := keptDirector{k: r.k, inner: stepsForEver{&n}}
	var out []string
	var err error
	r.k.Home.Hold(func() { out, _, err = d.QuestionFired("noted(begin,cooking)") })
	if err != nil {
		t.Fatal(err)
	}
	if n != 1+stepCap || askedWritten(t, r)-before != 1+stepCap {
		t.Errorf("asked %d, written %d, want %d", n, askedWritten(t, r)-before, 1+stepCap)
	}
	if slices.Contains(out, stepWanted) {
		t.Errorf("her host was handed the request: %v", out)
	}
	capped := false
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		capped = capped || e.Stream == "ontology" && e.Kind == "steps_capped"
		return nil
	})
	if !capped {
		t.Errorf("the cap was not logged")
	}
	n = 0
	plain := keptDirector{k: r.k, inner: r.k.gate.L.D.(keptDirector).inner}
	r.k.Home.Hold(func() { _, _, err = plain.QuestionFired("noted(begin,cooking)") })
	if err != nil {
		t.Fatal(err)
	}
	if got := askedWritten(t, r) - before - 1 - stepCap; got != 1 {
		t.Errorf("CONTROL: a question that asks for no step was written %d times", got)
	}
}

// Her director's declaration (domains/director/keeps.yaml) is used only with rules.keep: a file on disk is not by
// itself a switch (metishome Options.Keeps; nina-controller, rules-run-on step 3). With the switch on, a wish's
// pursuing(..) is held after its question (its cause known: it stays open); CONTROL: off, the same file and the same question keep none of it.
func TestHerDirectorsDeclarationNeedsTheSwitch(t *testing.T) {
	src, err := filepath.Abs("../catalog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "domains", "build")); err != nil {
		rigenv.Missing(t, "the composition's image is not built (./build.sh)")
	}
	root := filepath.Join(t.TempDir(), "catalog")
	if out, err := exec.Command("cp", "-rL", src, root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, "domains", "director", "keeps.yaml"), []byte("keeps: [pursuing, going]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := rigRoot
	rigRoot = root
	defer func() { rigRoot = old }()
	for _, on := range []bool{true, false} {
		r := keptRig(t, filepath.Join(t.TempDir(), "nina.db"), on)
		tellHer(t, r, "level_is(humidity,here,high)", "at(cooking,here)", "wish(humidity)")
		if held := holdsAtom(r, "pursuing(wish,humidity,fair)"); held != on {
			t.Errorf("rules.keep %v: pursuing(wish,humidity,fair) held after its question: %v", on, held)
		}
		stopped(r)
	}
}
