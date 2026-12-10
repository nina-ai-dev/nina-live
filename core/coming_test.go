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
	Args: map[string]any{"from": "$today", "days": 1}}

func weekOf(day string) string {
	return `{"meals": [{"date": "` + day + `", "meal": "dinner", "recipe": "Spaghetti al pomodoro"}], "source": "Mealie"}`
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

// A stock short since before is told again when something becomes coming, and her rules conclude what to restock
// (journaled). CONTROLS: the first look makes nothing become coming; staying coming at the next look tells nothing;
// short with nothing coming concludes no idea; coming as a standing reading leaves no note at a question.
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
		if d["edge"] == "short(food)" && strings.Contains(fmt.Sprint(d["concluded"]), "idea(") {
			t.Errorf("CONTROL: short with nothing coming concluded %v", d["concluded"])
		}
	}
	notes := len(r.k.gate.L.Notes)
	f.week(weekOf("2026-12-10"), nil)
	r.look("planned") // became coming while short: told again
	if got := r.told(); !slices.Equal(got, []string{"short(food)", "short(food)"}) {
		t.Fatalf("told again: %v", got)
	}
	rows := r.stockRows()
	again := rows[len(rows)-1]
	if again["again"] != "became coming: cooking" {
		t.Errorf("the edge told again: %v", again)
	}
	got := fmt.Sprint(again["concluded"])
	if !strings.Contains(got, "propose(add,entry)") || !strings.Contains(got, "wanted_for(food,cooking)") { // idea → propose (agency own)
		t.Errorf("her rules concluded %s", got)
	}
	t.Logf("concluded: %s", got)
	r.look("still planned") // CONTROL: stays coming
	if got := r.told(); len(got) != 2 {
		t.Errorf("CONTROL: told again while it stayed coming: %v", got)
	}
	if _, refusal := r.k.JudgeDeed("kitchen", "kitchen_add", "add", "entry"); refusal != "" { // a question, coming held
		t.Fatalf("her rules on an entry: %s", refusal)
	}
	if got := r.k.gate.L.Notes[notes:]; len(got) != 0 {
		t.Errorf("a note at a question while coming (and the edge told again): %v", got)
	}
	for _, kind := range []string{"not-said", "crossing"} {
		for _, d := range r.journal(kind) {
			t.Logf("%s: %v", kind, d)
		}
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
