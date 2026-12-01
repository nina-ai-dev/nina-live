package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-agent/go/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

var rigOntologyDir *string // a test's own; nil: the environment's

func rigOntology() string {
	if rigOntologyDir != nil {
		return *rigOntologyDir
	}
	return os.Getenv("NINA_TEST_ONTOLOGY")
}

// ontologyDir is the ontology beside the catalog's domains (nina-narratives), or the test is skipped.
func ontologyDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks("../catalog/domains")
	if err == nil {
		d = filepath.Join(filepath.Dir(d), "ontology")
		_, err = os.Stat(filepath.Join(d, "ontology.llp"))
	}
	if err != nil {
		t.Skip("no ontology beside the catalog's domains")
	}
	return d
}

func withOntology(t *testing.T, dir string) {
	old := rigOntologyDir
	rigOntologyDir = &dir
	t.Cleanup(func() { rigOntologyDir = old })
}

type gateRow struct{ From, To, What, Cause string }

func (r *rig) crossings() (out []gateRow) {
	_ = r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var g gateRow
		if e.Kind == "crossing" && json.Unmarshal(e.Data, &g) == nil {
			out = append(out, g)
		}
		return nil
	}, "ontology")
	return out
}

// ontologyRows counts the rows of the ontology's stream, by kind.
func (r *rig) ontologyRows() map[string]int {
	n := map[string]int{}
	_ = r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error { n[e.Kind]++; return nil }, "ontology")
	return n
}

// What the gate turns back and what its director is asked are in the log with the gate on, and only then.
func TestTheGatesOwnRowsAreLoggedOnlyWithIt(t *testing.T) {
	dir := ontologyDir(t)
	for _, on := range []bool{false, true} {
		o := ""
		if on {
			o = dir
		}
		withOntology(t, o)
		r := newRig(t, tasks.Mechanisms{})
		calls := func() (n int) {
			_ = r.k.Log.Read(context.Background(), 0, func(nlog.Event) error { n++; return nil }, "call")
			return n
		}
		before, habits := r.ontologyRows(), calls()
		for _, kind := range []string{"gate", "tick-held"} {
			r.k.tick(kind, map[string]any{"what": "refused", "id": "x"})
		}
		r.k.Call(context.Background(), "home_scenes", map[string]any{"intent": "NIGHT"})
		time.Sleep(300 * time.Millisecond)
		after := r.ontologyRows()
		for _, kind := range []string{"gate", "tick-held", "tick-question"} {
			if got := after[kind] > before[kind]; got != on {
				t.Errorf("gate on %v: a %s row logged %v", on, kind, got)
			}
		}
		if !on && len(after) != 0 {
			t.Errorf("off, and the stream has %v", after)
		}
		if n := calls() - habits; n > 1 {
			t.Errorf("gate on %v: %d new habit rows for one request", on, n)
		}
		r.stop()
	}
}

// The same requests, with the gate off and on, end the same: it lets them through, and the rules decide as before.
func TestTheGateOnChangesNoOutcome(t *testing.T) {
	dir := ontologyDir(t)
	run := func(ontology string) (out []string, asked int) {
		withOntology(t, ontology)
		r := newRig(t, tasks.Mechanisms{})
		defer r.stop()
		for _, c := range []struct {
			tool string
			args map[string]any
		}{
			{"home_timers", map[string]any{"intent": "SET", "minutes": 30.0, "subject": "the SECRET oven"}},
			{"home_timers", map[string]any{"intent": "QUERY"}},
			{"home_music", map[string]any{"intent": "LOUDER"}},
			{"home_scenes", map[string]any{"intent": "NIGHT"}},
			{"home_scenes", map[string]any{"intent": "NIGHT"}},
			{"home_lights", map[string]any{"intent": "ON", "device": "living room lamp"}},
			{"home_air", map[string]any{"intent": "ON", "device": "ventilation"}},
			{"home_comfort", map[string]any{"intent": "QUERY", "room": "the moon"}},
		} {
			o := r.k.Call(context.Background(), c.tool, c.args)
			out = append(out, c.tool+" "+o.Status+" "+o.Text)
		}
		time.Sleep(300 * time.Millisecond)
		rows := r.crossings()
		for _, g := range rows {
			if g.To == "director" && strings.HasPrefix(g.What, "asked(") {
				asked++
			}
			if b, _ := json.Marshal(g); strings.Contains(string(b), "SECRET") {
				t.Errorf("a person's words are in the gate's log: %s", b)
			}
		}
		if ontology == "" && len(rows) != 0 {
			t.Errorf("off, and %d rows in the log", len(rows))
		}
		return out, asked
	}
	off, n0 := run("")
	on, n1 := run(dir)
	if strings.Join(off, "\n") != strings.Join(on, "\n") {
		t.Errorf("off:\n%s\non:\n%s", strings.Join(off, "\n"), strings.Join(on, "\n"))
	}
	if n0 != 0 || n1 != 6 { // all but the two questions, which are no deeds
		t.Errorf("asked of the director: %d off, %d on, want 0 and 6", n0, n1)
	}
	if !strings.Contains(strings.Join(off, " "), "done") || !strings.Contains(strings.Join(off, " "), "refused") {
		t.Errorf("CONTROL: want some done and some refused: %q", off)
	}
}

// Each way in says where its request came from.
func TestTheGateKnowsWhereEachRequestCameFrom(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.Mechanisms{})
	ctx := context.Background()
	for _, from := range []string{FromVoice, FromTask} {
		for _, tl := range r.k.HomeToolsFrom(from) {
			if tl.Name == "home_timers" {
				tl.Call(ctx, map[string]any{"intent": "SET", "minutes": 30.0})
			}
		}
	}
	r.k.routine("calm")
	r.k.Home.Call(metishome.WithRole(ctx, FromPanel), "home_music", map[string]any{"intent": "LOUDER"})
	r.k.Habits.Replay(ctx, "home_music", map[string]any{"intent": "QUIETER"})
	want := map[string]bool{FromVoice: false, FromTask: false, FromRoutine: false, FromPanel: false, FromReplay: false}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		all := true
		for from := range want {
			for _, g := range r.crossings() {
				want[from] = want[from] || strings.Contains(g.What, `came from "`+from+`", asked as "owner"`)
			}
			all = all && want[from]
		}
		if all {
			return
		}
	}
	t.Errorf("seen: %v", want)
}

// With the gate asked for and not made, she does not start.
func TestSheDoesNotStartWithoutTheGateSheIsToHave(t *testing.T) {
	ontologyDir(t)
	r := newRig(t, tasks.Mechanisms{}) // CONTROL: the same home starts
	r.stop()
	cfg := r.k.Cfg
	L, err := nlog.Open(filepath.Join(t.TempDir(), "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	cfg.Log, cfg.Ontology, cfg.Tasks = L, t.TempDir(), nil
	if k, err := Open(context.Background(), cfg); err == nil || k != nil || !strings.Contains(err.Error(), "the gate") {
		t.Errorf("started %v: %v", k != nil, err)
	}
}

// "Again", through the whole home: what it finds is asked of the director as a request of its own.
func TestAgainIsAskedAboutAsWhatItRepeats(t *testing.T) {
	withOntology(t, ontologyDir(t))
	rigMusic = &music.Host{Backend: music.HA{Call: func(context.Context, string, string, map[string]any) error { return nil }},
		Search: func(_ context.Context, tag, _ string) ([]music.Station, error) {
			return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
		}}
	defer func() { rigMusic = nil }()
	r := newRig(t, tasks.Mechanisms{})
	ctx := context.Background()
	if o := r.k.Call(ctx, "home_music", map[string]any{"intent": "PLAY", "genre": "jazz", "words": "jazz"}); o.Status != "done" {
		t.Fatalf("CONTROL: play: %+v", o)
	}
	asked := func() (n int) {
		for _, g := range r.crossings() {
			if strings.HasPrefix(g.What, "asked(") {
				n++
			}
		}
		return n
	}
	n := asked()
	if o := r.k.Call(ctx, "home_habits", map[string]any{"intent": "AGAIN"}); o.Status != "done" {
		t.Fatalf("again: %+v", o)
	}
	from := false
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !(from && asked() > n); time.Sleep(50 * time.Millisecond) {
		for _, g := range r.crossings() {
			from = from || strings.Contains(g.What, `music PLAY came from "`+FromReplay+`"`)
		}
	}
	if !from || asked() != n+1 {
		t.Errorf("the repeated request: its origin logged %v, %d asked of the director, want 1", from, asked()-n)
	}
}
