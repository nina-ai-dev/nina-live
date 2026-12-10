package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// the rig's clock: 2026-12-10 noon, her local time
var comingNoon = float64(time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local).Unix())

var weekSpec = ComingSpec{Provider: "kitchen", Class: "cooking", Read: "kitchen_week", List: "meals", Day: "date",
	Title: "title", Args: map[string]any{"from": "$today", "days": 1}}

func weekOf(day string) string {
	return `{"meals": [{"date": "` + day + `", "meal": "dinner", "title": "Spaghetti al pomodoro"}], "source": "Mealie"}`
}

const noMeals = `{"meals": [], "source": "Mealie"}`

// comingRig: a core whose stock and week's plan are read from f, her clock at comingNoon.
func comingRig(t *testing.T) (*rig, *fakeStock) {
	f := &fakeStock{answer: `{"stock": [], "short": []}`, tools: map[string]string{"kitchen_week": noMeals}, toolErr: map[string]error{}}
	rigConfig = func(c *Config) {
		c.HoldRead = f.read
		c.Stocks = func() []StockSpec {
			return []StockSpec{{Provider: "kitchen", Class: "food", Read: "kitchen_stock", Short: "short"}}
		}
		c.Comings = func() []ComingSpec { return []ComingSpec{weekSpec} }
		c.Now = func() float64 { return comingNoon }
	}
	t.Cleanup(func() { rigConfig = nil })
	r := packageRig(t)
	rigConfig = nil
	if len(r.k.planRows) == 0 || len(r.k.stockRows) == 0 {
		t.Skip("this catalog's ontology has no plans: or stocks: rows")
	}
	return r, f
}

func (f *fakeStock) week(answer string, err error) {
	f.mu.Lock()
	f.tools["kitchen_week"], f.toolErr["kitchen_week"] = answer, err
	f.mu.Unlock()
}

func (r *rig) journal(kind string) (out []map[string]any) {
	_ = r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var d map[string]any
		if e.Kind == kind && json.Unmarshal(e.Data, &d) == nil {
			out = append(out, d)
		}
		return nil
	}, "ontology")
	return out
}

// told: the edges told at the looks (the stock's journal), in order.
func (r *rig) told() (out []string) {
	for _, d := range r.stockRows() {
		if e, _ := d["edge"].(string); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// What is planned for today is coming: a reading her director has with each question, and her planner. CONTROLS:
// planned tomorrow, nothing planned, a read that fails, an answer with no list: not coming; the tool's arguments are
// the spec's, her local day filled in; plans are read before the stock.
func TestWhatIsPlannedTodayIsComing(t *testing.T) {
	r, f := comingRig(t)
	f.week(weekOf("2026-12-10"), nil)
	r.look("start")
	if got := r.k.comingAtoms(); !slices.Equal(got, []string{"coming(cooking)"}) {
		t.Fatalf("planned today: %v", got)
	}
	if got := r.k.planWorld(); !slices.Contains(got, "coming(cooking)") {
		t.Fatalf("her planner's world: %v", got)
	}
	if got := r.k.gate.L.World(nil); !slices.Contains(got, "coming(cooking)") {
		t.Fatalf("her director's readings at a question: %v", got)
	}
	f.mu.Lock()
	calls, args := slices.Clone(f.calls), slices.Clone(f.args)
	f.mu.Unlock()
	if !slices.Equal(calls, []string{"kitchen kitchen_week", "kitchen kitchen_stock"}) {
		t.Errorf("one look reads the plans first: %v", calls)
	}
	if fmt.Sprint(args[0]) != "map[days:1 from:2026-12-10]" || len(args[1]) != 0 {
		t.Errorf("the arguments: %v", args)
	}
	rows := r.journal("coming")
	if d := rows[len(rows)-1]; fmt.Sprint(d["planned"]) != "[Spaghetti al pomodoro]" || d["day"] != "2026-12-10" {
		t.Errorf("journaled: %v", d)
	}
	for name, c := range map[string]struct {
		answer string
		err    error
	}{
		"planned tomorrow":         {weekOf("2026-12-11"), nil},
		"nothing planned":          {noMeals, nil},
		"the read fails":           {"", errors.New("Mealie: 503")},
		"no list":                  {`{"plans": []}`, nil},
		"planned at noon tomorrow": {weekOf("2026-12-11T12:00:00"), nil},
	} {
		f.week(weekOf("2026-12-10"), nil)
		r.look("again")
		if len(r.k.comingAtoms()) != 1 {
			t.Fatalf("%s: not coming before", name)
		}
		f.week(c.answer, c.err)
		r.look(name)
		if got := r.k.comingAtoms(); len(got) != 0 {
			t.Errorf("CONTROL %s: %v", name, got)
		}
		if got := r.k.gate.L.World(nil); slices.Contains(got, "coming(cooking)") {
			t.Errorf("CONTROL %s: her director has it: %v", name, got)
		}
		if c.err != nil || name == "no list" {
			rows := r.journal("coming")
			if e, _ := rows[len(rows)-1]["error"].(string); e == "" {
				t.Errorf("CONTROL %s: no error journaled: %v", name, rows[len(rows)-1])
			}
		}
	}
	f.week(`{"meals": [{"date": "2026-12-10T19:00:00", "title": "Pizza night"}]}`, nil) // a time on the day
	r.look("a time")
	if got := r.k.comingAtoms(); len(got) != 1 {
		t.Errorf("planned at a time today: %v", got)
	}
}

// pantryNotes: her notes of what runs low for what is coming, as her voice got them.
func (r *rig) pantryNotes() (out []string) {
	r.v.mu.Lock()
	defer r.v.mu.Unlock()
	for _, n := range r.v.notes {
		if strings.Contains(n, "The pantry runs low") {
			out = append(out, n)
		}
	}
	return out
}

// ofHers: the crossings of her own deeds (a proposal carried out), and the ones her host says instead.
func (r *rig) ofHers() (carried, says []string) {
	for _, d := range r.journal("crossing") {
		what, _ := d["what"].(string)
		switch {
		case strings.HasPrefix(what, "her own"):
			carried = append(carried, fmt.Sprint(d["to"], ": ", what))
		case strings.HasPrefix(what, "not carried out"):
			says = append(says, what)
		}
	}
	return carried, says
}

// shortThenPlanned: the pantry there at her start, short (nothing coming), then a meal planned today.
func shortThenPlanned(r *rig, f *fakeStock) {
	f.set(`{"short": []}`, nil)
	r.look("start")
	f.set(shortSauce, nil)
	r.look("ran low")
	f.week(weekOf("2026-12-10"), nil)
	r.look("planned")
}

// A stock short since before is told again when something becomes coming: her director proposes an entry, which her
// host says (one note: what runs low, what is planned, an offer) and does not carry out. CONTROLS: short with nothing
// coming concludes no proposal and says nothing; staying coming at the next look tells and says nothing again;
// nothing is added by her (no crossing of her own); coming as a standing reading leaves no note at a question.
func TestAStockShortIsToldAgainWhenSomethingBecomesComing(t *testing.T) {
	r, f := comingRig(t)
	f.set(`{"short": []}`, nil)
	r.look("start")
	f.set(shortSauce, nil)
	r.look("ran low") // short(food) told, nothing coming
	if got := r.told(); !slices.Equal(got, []string{"short(food)"}) {
		t.Fatalf("edges: %v", got)
	}
	for _, d := range r.stockRows() {
		if d["edge"] == "short(food)" && strings.Contains(fmt.Sprint(d["concluded"]), "propose(") {
			t.Errorf("CONTROL: short with nothing coming concluded %v", d["concluded"])
		}
	}
	if got := r.pantryNotes(); len(got) != 0 {
		t.Errorf("CONTROL: short alone said %v", got)
	}
	notes := len(r.k.gate.L.Notes)
	f.week(weekOf("2026-12-10"), nil)
	r.look("planned") // became coming while short: told again
	if got := r.told(); !slices.Equal(got, []string{"short(food)", "short(food)"}) {
		t.Fatalf("told again: %v", got)
	}
	rows := r.stockRows()
	again := rows[len(rows)-1]
	if again["again"] != "became coming: cooking" || again["note"] != "said" {
		t.Errorf("the edge told again: %v", again)
	}
	got := fmt.Sprint(again["concluded"])
	if !strings.Contains(got, "propose(add,entry)") || !strings.Contains(got, "wanted_for(food,cooking)") {
		t.Errorf("her rules concluded %s", got)
	}
	t.Logf("concluded: %s", got)
	said := r.pantryNotes()
	if len(said) != 1 || !strings.HasPrefix(said[0], "info: ") || !strings.Contains(said[0], "Tomato sauce") ||
		!strings.Contains(said[0], "Spaghetti al pomodoro") || !strings.Contains(said[0], "Add nothing unless they say yes") ||
		!strings.Contains(said[0], "If they say yes, give it to a task to add it to the kitchen plugin's own list (its tools; Grocy), not to another list.") {
		t.Fatalf("her note: %v", said)
	}
	t.Logf("note: %s", said[0])
	carried, says := r.ofHers()
	if len(carried) != 0 || !slices.Contains(says, "not carried out: its host says it: propose(add,entry)") {
		t.Errorf("CONTROL nothing added by her: carried %v, her host's %v", carried, says)
	}
	r.look("still planned") // CONTROL: stays coming
	if got := r.told(); len(got) != 2 {
		t.Errorf("CONTROL: told again while it stayed coming: %v", got)
	}
	if got := r.pantryNotes(); len(got) != 1 {
		t.Errorf("CONTROL: a second note while it stayed coming: %v", got)
	}
	if _, refusal := r.k.JudgeDeed("kitchen", "kitchen_add", "add", "entry"); refusal != "" { // a question, coming held
		t.Fatalf("her rules on an entry: %s", refusal)
	}
	if got := r.k.gate.L.Notes[notes:]; len(got) != 0 {
		t.Errorf("a note at a question while coming (and the edge told again): %v", got)
	}
}

// Nobody there (her presence known, and nobody): the note is kept, and said when somebody comes in; quiet asked
// (do-not-disturb): kept, and said when a conversation opens with quiet no longer asked. CONTROL: kept is not said
// twice.
func TestHerNoteWaitsForSomebodyAndForQuietToEnd(t *testing.T) {
	r, f := comingRig(t)
	r.k.Presence(Presence{Present: true, Distance: 3})
	r.k.Presence(Presence{})
	shortThenPlanned(r, f)
	rows := r.stockRows()
	if n := rows[len(rows)-1]["note"]; n != "kept" || len(r.pantryNotes()) != 0 {
		t.Fatalf("nobody there: %v, said %v", n, r.pantryNotes())
	}
	r.k.Presence(Presence{Present: true, Distance: 3})
	if got := r.pantryNotes(); len(got) != 1 {
		t.Fatalf("somebody came in: %v", got)
	}
	r.k.Woke()
	if got := r.pantryNotes(); len(got) != 1 {
		t.Errorf("CONTROL: said again: %v", got)
	}

	r, f = comingRig(t)
	if err := r.k.DND(true, "settings"); err != nil {
		t.Fatal(err)
	}
	shortThenPlanned(r, f)
	rows = r.stockRows()
	if n := rows[len(rows)-1]["note"]; n != "kept: quiet" || len(r.pantryNotes()) != 0 {
		t.Fatalf("do-not-disturb: %v, said %v", n, r.pantryNotes())
	}
	r.k.Woke() // CONTROL: a conversation while quiet is still asked
	if got := r.pantryNotes(); len(got) != 0 {
		t.Errorf("CONTROL: said while quiet: %v", got)
	}
	if err := r.k.DND(false, "settings"); err != nil {
		t.Fatal(err)
	}
	r.k.Woke()
	if got := r.pantryNotes(); len(got) != 1 {
		t.Errorf("quiet over, a conversation: %v", got)
	}
}

// The first look makes nothing become coming: a pantry short and a meal planned at her start tell nothing.
func TestTheFirstLookMakesNothingBecomeComing(t *testing.T) {
	r, f := comingRig(t)
	f.set(shortSauce, nil)
	f.week(weekOf("2026-12-10"), nil)
	r.look("start")
	if got := r.told(); len(got) != 0 {
		t.Errorf("the first look told %v", got)
	}
	if got := r.k.comingAtoms(); len(got) != 1 {
		t.Errorf("coming at the first look: %v", got)
	}
}

// An act of hers on a plan is a moment to look; her host's arguments are hers only ($today).
func TestAnActOnAPlanLooksAgain(t *testing.T) {
	r, f := comingRig(t)
	r.look("start")
	if !r.k.within("plan", stockAfterPlan) {
		t.Fatal("within")
	}
	f.mu.Lock()
	before := len(f.calls)
	f.mu.Unlock()
	r.k.stockAfter("plan", "set")
	r.settleStock()
	if f.mu.Lock(); len(f.calls) == before {
		t.Error("an act on a plan: not looked at again")
	}
	f.mu.Unlock()
	if _, err := r.k.comingArgs(ComingSpec{Args: map[string]any{"from": "$tomorrow"}}); err == nil {
		t.Error("CONTROL: $tomorrow filled in")
	}
}

// Her note says whose list a yes goes to: each provider that says it runs low, by its plugin's name and the service
// its answer read. CONTROLS: an answer with no source names the plugin alone; the source's own words in brackets
// are left out; two providers are both named, once each.
func TestHerNoteSaysWhoseListAYesGoesTo(t *testing.T) {
	if got := stockWhose("kitchen", json.RawMessage(`{"short": [], "source": "Grocy (the person's own)"}`)); got != "the kitchen plugin's own list (its tools; Grocy)" {
		t.Errorf("with a source: %q", got)
	}
	if got := stockWhose("pantry", json.RawMessage(`{"short": []}`)); got != "the pantry plugin's own list (its tools)" {
		t.Errorf("CONTROL no source: %q", got)
	}
	two := stockNote([]string{"Milk"}, nil, []string{"the b plugin's own list (its tools)", "the a plugin's own list (its tools)", "the b plugin's own list (its tools)"})
	if !strings.Contains(two, "add it to the a plugin's own list (its tools) or the b plugin's own list (its tools), not to another list.") ||
		!strings.Contains(two, "a meal is planned for today") {
		t.Errorf("CONTROL two providers: %s", two)
	}
}
