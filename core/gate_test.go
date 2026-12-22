package core

import (
	"context"
	"encoding/json"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/habits"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

var rigOntologyDir *string // a test's own; nil: the environment's

func rigOntology() string {
	if rigOntologyDir != nil {
		return *rigOntologyDir
	}
	if d := os.Getenv("NINA_TEST_ONTOLOGY"); d != "" {
		return d
	}
	// a rig whose catalog is a copy has no ontology beside it: the one beside the real catalog's domains
	if d, err := filepath.EvalSymlinks("../catalog/domains"); err == nil {
		if o := filepath.Join(filepath.Dir(d), "ontology"); fileExists(filepath.Join(o, "ontology.llp")) {
			return o
		}
	}
	return ""
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// ontologyDir is the ontology beside the catalog's domains (nina-narratives), or the test is skipped.
func ontologyDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks("../catalog/domains")
	if err == nil {
		d = filepath.Join(filepath.Dir(d), "ontology")
		_, err = os.Stat(filepath.Join(d, "ontology.llp"))
	}
	if err != nil {
		rigenv.Missing(t, "no ontology beside the catalog's domains")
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

// What the gate turns back and what its director is asked are in the log (the gate is always on).
func TestTheGatesOwnRowsAreLogged(t *testing.T) {
	dir := ontologyDir(t)
	for _, on := range []bool{true} {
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
	if k, err := Open(context.Background(), withHome(cfg)); err == nil || k != nil || !strings.Contains(err.Error(), "the gate") {
		t.Errorf("started %v: %v", k != nil, err)
	}
}

// "Again", through the whole home: what it finds is asked of the director as a request of its own.
func TestAgainIsAskedAboutAsWhatItRepeats(t *testing.T) {
	withOntology(t, ontologyDir(t))
	rigMusic = &music.Host{Backend: haMusic{Call: func(context.Context, string, string, map[string]any) error { return nil }},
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

// A question is no habit: a card's read (its own bridge: own, effects state) is not kept among the person's requests,
// so "again" after one repeats what was asked before it, also when an older log has it. CONTROL: the request before it is
// kept; a draft (routines PROPOSE, toward KEEP) and a verb nobody declared are no reads.
func TestAReadIsNoHabit(t *testing.T) {
	withOntology(t, ontologyDir(t))
	rigMusic = &music.Host{Backend: haMusic{Call: func(context.Context, string, string, map[string]any) error { return nil }}, Search: func(_ context.Context, tag, _ string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}}
	defer func() { rigMusic = nil }()
	r := newRig(t, tasks.Mechanisms{})
	ctx := context.Background()
	for _, c := range []struct {
		tool, verb string
		want       bool
	}{
		{"home_timers", "QUERY", true}, {"home_comfort", "QUERY", true}, {"home_air", "QUERY", true}, {"home_routines", "LIST", true},
		{"home_routines", "PROPOSE", false}, {"home_music", "PLAY", false}, {"home_air", "ON", false}, {"home_timers", "DANCE", false}, {"home_none", "QUERY", false},
	} {
		if got := r.k.NoDeed(c.tool, map[string]any{"intent": c.verb}); got != c.want {
			t.Errorf("%s %s only reads: %v", c.tool, c.verb, got)
		}
	}
	calls := func() (out []string) {
		_ = r.k.Log.Read(ctx, 0, func(e nlog.Event) error { out = append(out, e.Kind); return nil }, "call")
		return out
	}
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "jazz", "words": "jazz"})
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "QUERY"})
	if got := calls(); !slices.Equal(got, []string{"music"}) {
		t.Errorf("kept among the requests: %v, want the music alone", got)
	}
	r.k.Habits.Add(habits.Call{Tool: "home_timers", Args: map[string]any{"intent": "QUERY"}, At: r.k.Cfg.Now()}) // as an older log has it
	homeCall(t, r.k, "home_habits", map[string]any{"intent": "AGAIN"})
	waitHeard(t, r.v, "As before: music: play jazz")
	again := func() (out []string) {
		_ = r.k.Log.Read(ctx, 0, func(e nlog.Event) error {
			if e.Kind == "replayed" || e.Key == "replayed" {
				out = append(out, e.Kind+" "+e.Key)
			}
			return nil
		}, "habits")
		return out
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && len(again()) == 0; time.Sleep(50 * time.Millisecond) {
	}
	if got := again(); len(got) != 1 || !strings.Contains(got[0], "home_music") {
		t.Errorf("repeated: %v, want the music", got)
	}
}
