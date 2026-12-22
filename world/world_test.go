package world

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/taste"
	_ "modernc.org/sqlite"
)

func cfg(code string) Config {
	return Config{Map: "testdata/home.wired.map.json", Params: semhome.DefaultParams, New: homeAt("testdata/home.wired.map.json"), Code: code, Every: 2,
		Members: []Member{{"comfort", "testdata/comfort.domain.yaml"}}}
}

// day is semantic-world's test day (the replay tool's steps) as events.
func day(t *testing.T) []sw.Event {
	f, err := os.Open("testdata/home.replay.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var evs []semhome.Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var s struct {
			T        float64          `json:"t"`
			HA       *semhome.HAState `json:"ha"`
			Command  *struct{ ID, Var, Value string }
			Report   *struct{ Who, ID, Var, Value, Ref string }
			Conclude *struct {
				Member, Fact, Rule string
				On                 bool
			}
			Feed   string `json:"feed"`
			Settle bool   `json:"settle"`
			Note   string `json:"note"`
		}
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatal(err)
		}
		switch {
		case s.HA != nil:
			evs = append(evs, semhome.Event{At: s.T, Kind: "ha_state", HA: s.HA})
		case s.Command != nil:
			evs = append(evs, semhome.Event{At: s.T, Kind: "command", ID: s.Command.ID, Var: s.Command.Var, Value: s.Command.Value})
		case s.Report != nil:
			evs = append(evs, semhome.Event{At: s.T, Kind: "report", Person: s.Report.Who, ID: s.Report.ID, Var: s.Report.Var, Value: s.Report.Value, Ref: s.Report.Ref})
		case s.Conclude != nil:
			evs = append(evs, semhome.Event{At: s.T, Kind: "conclude", Member: s.Conclude.Member, Fact: s.Conclude.Fact, On: s.Conclude.On, Rule: s.Conclude.Rule})
		case s.Feed == "down":
			evs = append(evs, semhome.Event{At: s.T, Kind: "feed_down"})
		}
		if s.Settle || s.Note != "" {
			evs = append(evs, semhome.Event{At: s.T, Kind: "settle"})
		}
	}
	return hevs(evs)
}

func live(t *testing.T, path string) string {
	ctx := context.Background()
	l, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	w, rep, err := Open(ctx, l, cfg("test-1"))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Genesis || rep.Events != 0 {
		t.Fatalf("a fresh log: %+v", rep)
	}
	for _, ev := range day(t) {
		w.Apply(ev)
	}
	if err := w.Checkpoint(1e6); err != nil {
		t.Fatal(err)
	}
	return homeOf(w).Hash()
}

// TestTheWorldIsRebuiltFromTheLog: a day through Apply, the process gone, a new one rebuilds the
// same world from the log and every checkpoint holds.
func TestTheWorldIsRebuiltFromTheLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	want := live(t, path)
	l, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	w, rep, err := Open(context.Background(), l, cfg("test-1"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Events < 20 || rep.Checked < 3 || len(rep.Mismatch) != 0 || rep.Genesis {
		t.Fatalf("the rebuild: %+v", rep)
	}
	if got := homeOf(w).Hash(); got != want {
		t.Fatalf("the rebuilt world %s, the live one %s", got, want)
	}
	// another code's checkpoints are not held against this one
	l2, _ := nlog.Open(path)
	defer l2.Close()
	_, rep2, err := Open(context.Background(), l2, cfg("test-2"))
	if err != nil || rep2.Checked != 0 || !rep2.Genesis {
		t.Fatalf("another code: %+v %v", rep2, err)
	}
}

// TestAnEditedLogIsCaught: an event changed in the file after the fact makes the replay miss
// the checkpoints that follow.
func TestAnEditedLogIsCaught(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	live(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`UPDATE events SET data = replace(data, '"state":"off"', '"state":"on"') WHERE seq = (SELECT MIN(seq) FROM events WHERE kind = 'ha_state' AND data LIKE '%fan.lab_supply_fan%')`)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("edited %d rows", n)
	}
	db.Close()
	l, _ := nlog.Open(path)
	defer l.Close()
	_, rep, err := Open(context.Background(), l, cfg("test-1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Mismatch) == 0 {
		t.Fatalf("the edit went unseen: %+v", rep)
	}
}

// TestRecall: an episode indexed is found again.
func TestRecall(t *testing.T) {
	l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ev, err := l.Append(1, "dialog", "heard", "", "", map[string]string{"text": "boost the lab ventilation"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Episode(ev, "boost the lab ventilation"); err != nil {
		t.Fatal(err)
	}
	got, err := l.Recall(context.Background(), "ventilation", 5)
	if err != nil || len(got) != 1 || got[0].Seq != ev.Seq {
		t.Fatalf("recall: %+v %v", got, err)
	}
}

// TestAnotherGenesisIsNotChecked: the same events under other manifests (a member's beliefs
// changed) give another world; its old checkpoints are not held against it.
func TestAnotherGenesisIsNotChecked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	live(t, path)
	l, _ := nlog.Open(path)
	defer l.Close()
	c := cfg("test-1")
	c.Members = nil // comfort no longer reads the world's ports
	_, rep, err := Open(context.Background(), l, c)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Checked != 0 || len(rep.Mismatch) != 0 || !rep.Genesis {
		t.Fatalf("another genesis: %+v", rep)
	}
}

// TestTheWorldStartsFromItsSnapshot: with snapshots, the world stream keeps only what follows the
// latest one, the rebuild restores it and reaches the live world, and the other streams are whole.
func TestTheWorldStartsFromItsSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	ctx := context.Background()
	l, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg("test-1")
	c.SnapshotEvery = 3
	w, _, err := Open(ctx, l, c)
	if err != nil {
		t.Fatal(err)
	}
	evs := day(t)
	for i, ev := range evs {
		w.Apply(ev)
		if i%5 == 0 {
			l.Append(ev.At, "dialog", "heard", "", "", map[string]string{"text": "a word"}, 1)
		}
	}
	want := homeOf(w).Hash()
	if _, err := w.Snapshot(1e6); err != nil {
		t.Fatal(err)
	}
	l.Close()

	l, _ = nlog.Open(path)
	defer l.Close()
	world, dialog := 0, 0
	l.Read(ctx, 0, func(e nlog.Event) error {
		if e.Stream == Stream {
			world++
		} else if e.Stream == "dialog" {
			dialog++
		}
		return nil
	})
	if world > 3 || dialog != (len(evs)+4)/5 {
		t.Fatalf("after the snapshot: %d world events (want the genesis and the snapshot), %d dialog", world, dialog)
	}
	w2, rep, err := Open(ctx, l, c)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Snapshot == 0 || rep.Refused != "" || homeOf(w2).Hash() != want {
		t.Fatalf("the restore: %+v (live %s, restored %s)", rep, want, homeOf(w2).Hash())
	}
	// another map: the snapshot is refused, the world starts empty
	c2 := c
	c2.Members = nil
	_, rep2, err := Open(ctx, l, c2)
	if err != nil || rep2.Refused == "" {
		t.Fatalf("other members: %+v %v", rep2, err)
	}
}

// TestTheTasteOutlivesAMemberChange: another member refuses the snapshot, and the taste is kept.
func TestTheTasteOutlivesAMemberChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	ctx := context.Background()
	l, _ := nlog.Open(path)
	c := cfg("test-1")
	w, _, err := Open(ctx, l, c)
	if err != nil {
		t.Fatal(err)
	}
	w.Apply(hev(semhome.Event{At: 1, Kind: "item", Item: &sw.Item{ID: "vinyl", Kind: "station", Tags: []string{"jazz"}}}))
	w.Apply(hev(semhome.Event{At: 2, Kind: "prefer", ID: "vinyl", Pref: &sw.Context{Part: "evening"}, Delta: 1}))
	want := homeOf(w).W.Taste.HashText()
	w.Snapshot(3)
	c.Members = nil
	w2, rep, err := Open(ctx, l, c)
	if err != nil || rep.Refused == "" || homeOf(w2).W.Taste.HashText() != want {
		t.Fatalf("other members: %+v %v; taste kept %v", rep, err, homeOf(w2).W.Taste.HashText() == want)
	}
}

// TestWatchable: the world's variables by the names a routine uses, each with its readings; devices first, then
// places, then the rest, an entry whole, and a cut leaves whole entries out and counts them. Never an alphabetical cut
// (revisor's Pascal check, 2026-12-18: her map's units fell past the 80 cut). CONTROL: at the same size, a cut by name
// would have left a device out (so the order is what keeps it).
func TestWatchable(t *testing.T) {
	l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	w, _, err := Open(context.Background(), l, cfg("test-1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range day(t) {
		w.Apply(ev)
	}
	got, left := w.Watchable(0)
	if len(got) == 0 || left != 0 {
		t.Fatalf("no variable of the world can be named (%d left)", left)
	}
	rank := map[sw.Kind]int{sw.KDevice: 0, sw.KPlace: 1}
	of := map[string]int{} // each variable's key: its entry's rank (an id may hold a dot)
	for id, e := range homeOf(w).W.Entries {
		for name := range e.Vars {
			r, ok := rank[e.Kind]
			if !ok {
				r = 2
			}
			of[id+"."+name] = r
		}
	}
	kind := func(k string) int { return of[k[:strings.LastIndex(k, " (")]] }
	devices, last := 0, 0
	for _, k := range got {
		if !strings.Contains(k, ".") || !strings.HasSuffix(k, ")") {
			t.Fatalf("not a key with its readings: %q", k)
		}
		if r := kind(k); r < last {
			t.Fatalf("%q after a later kind: %v", k, got)
		} else {
			last = r
		}
		if kind(k) == 0 {
			devices++
		}
	}
	if devices == 0 || devices == len(got) {
		t.Fatalf("the day has %d devices' variables of %d: no test", devices, len(got))
	}
	cut, left := w.Watchable(devices)
	if len(cut) != devices || left != len(got)-devices || kind(cut[len(cut)-1]) != 0 {
		t.Fatalf("cut at the devices: %d kept, %d left, of %d: %v", len(cut), left, len(got), cut)
	}
	byName := append([]string(nil), got...)
	sort.Strings(byName)
	lost := false
	for _, k := range byName[devices:] {
		lost = lost || kind(k) == 0
	}
	if !lost {
		t.Errorf("CONTROL: a cut by name at %d would have kept every device: the order is not tested", devices)
	}
}

// TestSettlesAndReadingsAreWrittenTogether: a settle or a reading is held, and written in one transaction with the
// next other event of the world (in their order), at a checkpoint, or when the oldest is HoldMost old; a process gone
// before a write rebuilds the world from what was written, every checkpoint holding. CONTROL: with HoldMost negative
// each is written as it comes.
func TestSettlesAndReadingsAreWrittenTogether(t *testing.T) {
	ctx := context.Background()
	count := func(l *nlog.Log) (kinds []string) {
		l.Read(ctx, 0, func(e nlog.Event) error {
			if e.Kind != "genesis" && e.Kind != "snapshot" { // the start writes one
				kinds = append(kinds, e.Kind)
			}
			return nil
		}, Stream)
		return kinds
	}
	path := filepath.Join(t.TempDir(), "nina.db")
	l, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg("test-1")
	c.Every, c.HoldMost = 100, 30
	w, _, err := Open(ctx, l, c)
	if err != nil {
		t.Fatal(err)
	}
	ha := func(at float64, state string) sw.Event {
		return hev(semhome.Event{At: at, Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.kitchen", State: state}})
	}
	w.Apply(ha(1, "on"))
	w.Apply(hev(semhome.Event{At: 2, Kind: "settle"}))
	w.Apply(hev(semhome.Event{At: 3, Kind: "settle"}))
	if k := count(l); len(k) != 0 {
		t.Fatalf("held: %v written", k)
	}
	w.Apply(hev(semhome.Event{At: 4, Kind: "conclude", Member: "comfort", Fact: "f", Rule: "r", On: true}))
	if k := strings.Join(count(l), " "); k != "ha_state settle settle conclude" {
		t.Fatalf("a decision writes what was held first, in order: %s", k)
	}
	for at := 5.0; at < 34; at++ { // the oldest held 30 s old: written
		w.Apply(hev(semhome.Event{At: at, Kind: "settle"}))
	}
	if n := len(count(l)); n != 4 {
		t.Fatalf("held under 30 s: %d written", n)
	}
	w.Apply(hev(semhome.Event{At: 35, Kind: "settle"}))
	if n := len(count(l)); n != 4+30 {
		t.Fatalf("at 30 s: %d written, want %d", n, 4+30)
	}
	w.Apply(ha(36, "off"))
	w.Apply(hev(semhome.Event{At: 37, Kind: "settle"}))
	want := homeOf(w).Hash()
	l.Close() // gone, two held never written

	l2, _ := nlog.Open(path)
	defer l2.Close()
	w2, rep, err := Open(ctx, l2, c)
	if err != nil || len(rep.Mismatch) != 0 {
		t.Fatalf("the rebuild: %+v %v", rep, err)
	}
	if homeOf(w2).Hash() == want {
		t.Fatal("the two never written reached the rebuild")
	}
	w2.Apply(ha(36, "off"))
	w2.Apply(hev(semhome.Event{At: 37, Kind: "settle"}))
	if homeOf(w2).Hash() != want {
		t.Fatal("the rebuilt world, given them again, is not the live one")
	}
	if err := w2.Checkpoint(38); err != nil {
		t.Fatal(err)
	}
	if k := count(l2); k[len(k)-1] != "checkpoint" || k[len(k)-2] != "settle" {
		t.Fatalf("a checkpoint writes the held first: %v", k[len(k)-3:])
	}

	// CONTROL: nothing held
	l3, _ := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	defer l3.Close()
	c.HoldMost = -1
	w3, _, _ := Open(ctx, l3, c)
	w3.Apply(hev(semhome.Event{At: 1, Kind: "settle"}))
	if k := count(l3); len(k) != 1 {
		t.Fatalf("CONTROL: %v", k)
	}
}

// TestASnapshotNeverAppliesTheHeldTwice: a snapshot taken with settles held writes them before it, so the prune
// leaves none after it to apply again.
func TestASnapshotNeverAppliesTheHeldTwice(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nina.db")
	l, _ := nlog.Open(path)
	c := cfg("test-1")
	c.Every = 100
	w, _, err := Open(ctx, l, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range day(t) {
		w.Apply(ev)
	}
	if _, err := w.Snapshot(1e6); err != nil {
		t.Fatal(err)
	}
	want := homeOf(w).Hash()
	l.Close()
	l2, _ := nlog.Open(path)
	defer l2.Close()
	w2, rep, err := Open(ctx, l2, c)
	if err != nil || len(rep.Mismatch) != 0 {
		t.Fatalf("%+v %v", rep, err)
	}
	if got := homeOf(w2).Hash(); got != want {
		t.Fatalf("rebuilt from the snapshot: %s, live %s", got, want)
	}
}

// The taste's revision (taste.World over this world): the same while no taste event is applied, another after one.
func TestTheTasteRevisionMovesWithTasteEventsOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nina.db")
	l, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := Open(ctx, l, cfg("test-1"))
	if err != nil {
		t.Fatal(err)
	}
	tw := &taste.World{W: w.Dom.World(), Apply: w.Apply, Rev: w.TasteRev, Now: func() float64 { return 1000 }}
	r0, ok := tw.Revision()
	if !ok {
		t.Fatal("an open world's taste tells no revision")
	}
	for _, ev := range day(t) { // readings, commands, settles: no taste
		w.Apply(ev)
	}
	if r, _ := tw.Revision(); r != r0 {
		t.Fatal("a day of readings changed the taste's revision")
	}
	tw.Register(sw.Item{ID: "s1", Kind: "station", Tags: []string{"jazz"}})
	r1, _ := tw.Revision()
	if r1 == r0 {
		t.Fatal("a station registered: the same revision")
	}
	tw.Prefer("s1", sw.Context{Part: "evening"}, 1)
	if r, _ := tw.Revision(); r == r1 {
		t.Fatal("evidence given: the same revision")
	}
	l.Close()
}
