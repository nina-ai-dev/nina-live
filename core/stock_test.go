package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// fakeStock: a provider's read tool, its answer set by the test (an error: it fails).
type fakeStock struct {
	mu     sync.Mutex
	answer string
	err    error
	calls  []string
}

func (f *fakeStock) read(_ context.Context, provider, tool string, _ map[string]any) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, provider+" "+tool)
	if f.err != nil {
		return nil, f.err
	}
	return json.RawMessage(f.answer), nil
}

func (f *fakeStock) set(answer string, err error) {
	f.mu.Lock()
	f.answer, f.err = answer, err
	f.mu.Unlock()
}

func (r *rig) stockRows() (out []map[string]any) {
	_ = r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var d map[string]any
		if e.Kind == "stock" && json.Unmarshal(e.Data, &d) == nil {
			out = append(out, d)
		}
		return nil
	}, "ontology")
	return out
}

func stockRig(t *testing.T, specs ...StockSpec) (*rig, *fakeStock) {
	r := packageRig(t)
	if len(r.k.stockRows) == 0 {
		t.Skip("this catalog's ontology has no stocks: rows")
	}
	f := &fakeStock{answer: `{"stock": [], "short": []}`}
	if len(specs) == 0 {
		specs = []StockSpec{{Provider: "kitchen", Class: "food", Read: "kitchen_stock", Short: "short"}}
	}
	r.k.Cfg.HoldRead = f.read
	r.k.Cfg.Stocks = func() []StockSpec { return specs }
	return r, f
}

const shortSauce = `{"stock": [{"product": "Spaghetti", "amount": 2}], "short": [{"product": "Tomato sauce", "missing": 1}], "source": "Grocy"}`

// A supply's stock is a reading for her director and her planner, and its change an edge told once. CONTROLS: the
// first look tells nothing; a look with no change tells nothing; a provider that fails is no reading and no edge, and
// the next answer is compared with the last one known; the names are her log's, never an atom.
func TestASupplysStockIsAReadingAndItsChangeAnEdge(t *testing.T) {
	r, f := stockRig(t)
	edges := func() (out []string) {
		for _, d := range r.stockRows() {
			if e, _ := d["edge"].(string); e != "" {
				out = append(out, e)
			}
		}
		return out
	}
	r.k.lookStock("start") // there
	if got := r.k.stockAtoms(); !slices.Equal(got, []string{"have(food)"}) {
		t.Fatalf("there: %v", got)
	}
	f.set(shortSauce, nil)
	r.k.lookStock("start") // CONTROL: the first look was there; this is a change
	if got := edges(); !slices.Equal(got, []string{"short(food)"}) {
		t.Fatalf("edges: %v", got)
	}
	if got := r.k.stockAtoms(); !slices.Equal(got, []string{"short(food)"}) {
		t.Fatalf("short: %v", got)
	}
	if got := r.k.planWorld(); !slices.Contains(got, "short(food)") {
		t.Fatalf("her planner's world: %v", got)
	}
	if got := r.k.StockShort(); fmt.Sprint(got) != "map[food:[Tomato sauce]]" {
		t.Errorf("what runs low: %v", got)
	}
	r.k.lookStock("again") // CONTROL: no change
	if got := edges(); len(got) != 1 {
		t.Fatalf("CONTROL: told again with no change: %v", got)
	}
	f.set(`{"short": []}`, nil)
	r.k.lookStock("bought")
	if got := edges(); !slices.Equal(got, []string{"short(food)", "restocked(food)"}) {
		t.Fatalf("restocked: %v", got)
	}
	f.set("", errors.New("Grocy: not set"))
	r.k.lookStock("fails") // CONTROL: no reading, no edge
	if got := r.k.stockAtoms(); len(got) != 0 {
		t.Fatalf("CONTROL: a failed read is a reading: %v", got)
	}
	if got := edges(); len(got) != 2 {
		t.Fatalf("CONTROL: a failed read told: %v", got)
	}
	f.set(`{"nothing": 1}`, nil)
	r.k.lookStock("no list") // CONTROL: an answer without its list is none
	if got := r.k.stockAtoms(); len(got) != 0 {
		t.Fatalf("CONTROL: an answer with no list: %v", got)
	}
	f.set(shortSauce, nil)
	r.k.lookStock("short after the failure") // compared with the last known (there)
	if got := edges(); !slices.Equal(got, []string{"short(food)", "restocked(food)", "short(food)"}) {
		t.Fatalf("after a failure: %v", got)
	}
	for _, d := range r.stockRows() {
		if c, _ := d["concluded"].([]any); len(c) > 0 {
			t.Logf("%s concluded %v", d["edge"], c)
		}
		for _, a := range []string{fmt.Sprint(d["reading"]), fmt.Sprint(d["edge"])} {
			if strings.Contains(a, "Tomato") {
				t.Errorf("a name in an atom: %v", d)
			}
		}
	}
}

// Two providers of one supply: short if either says so, there only when each one answered. CONTROL: a class that is
// no stocks: row's supply is not read.
func TestTwoProvidersOfOneSupply(t *testing.T) {
	r, f := stockRig(t, StockSpec{Provider: "kitchen", Class: "food", Read: "kitchen_stock", Short: "short"},
		StockSpec{Provider: "pantry", Class: "food", Read: "pantry_read", Short: "low"},
		StockSpec{Provider: "garage", Class: "lighting", Read: "garage_read", Short: "low"})
	f.set(`{"short": [], "low": ["rice"]}`, nil)
	r.k.lookStock("start")
	if got := r.k.stockAtoms(); !slices.Equal(got, []string{"short(food)"}) {
		t.Fatalf("one says short: %v", got)
	}
	f.set(`{"short": [], "low": []}`, nil)
	r.k.lookStock("again")
	if got := r.k.stockAtoms(); !slices.Equal(got, []string{"have(food)"}) {
		t.Fatalf("both say there: %v", got)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "garage") {
			t.Errorf("CONTROL: a class no stocks: row has was read: %v", f.calls)
		}
	}
}

// Her director has no reading of the stock (short is an edge there): a question while the stock is short leaves
// nothing that nothing explains, and the edge alone concludes nothing but itself (journaled). An act of hers on an
// entry looks again; a deed on another class does not.
func TestHerDirectorHasTheEdgeNotAReading(t *testing.T) {
	r, f := stockRig(t)
	f.set(`{"short": []}`, nil)
	r.k.lookStock("start")
	f.set(shortSauce, nil)
	r.k.lookStock("ran low")
	notes := len(r.k.gate.L.Notes)
	done, refusal := r.k.JudgeDeed("kitchen", "kitchen_add", "add", "entry")
	if refusal != "" {
		t.Fatalf("her rules on an entry: %s", refusal)
	}
	if got := r.k.gate.L.Notes[notes:]; len(got) != 0 {
		t.Errorf("a question while short left a note (the reading among her director's): %v", got)
	}
	f.mu.Lock()
	before := len(f.calls)
	f.mu.Unlock()
	done(true)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		n := len(f.calls)
		f.mu.Unlock()
		if n > before {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if f.mu.Lock(); len(f.calls) == before {
		t.Error("an entry added: the stock not looked at again")
	}
	f.mu.Unlock()
	if r.k.within("lighting", stockAfterEntry) || !r.k.within("entry", stockAfterEntry) || !r.k.within("cooking", stockAfterCooking) {
		t.Error("CONTROL: within")
	}
	for _, d := range r.stockRows() {
		if d["edge"] == "short(food)" && fmt.Sprint(d["concluded"]) != "[short(food)]" {
			t.Errorf("the edge alone concluded %v", d["concluded"])
		}
	}
}

// The day's part turned is a moment to look; the first beat only learns the part. CONTROLS: a beat in the same part
// looks at nothing; a deed on another class than an entry or a cooking looks at nothing.
func TestTheDaysPartTurnedLooksAgain(t *testing.T) {
	r, f := stockRig(t)
	at := 1765350000.0 // 2025-12-10 07:00 UTC
	r.k.Cfg.Now = func() float64 { return at }
	calls := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }
	settle := func() {
		for i := 0; i < 500; i++ {
			r.k.stock.mu.Lock()
			busy := r.k.stock.running
			r.k.stock.mu.Unlock()
			if !busy {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	r.k.stockPart()
	at += 60
	r.k.stockPart()
	r.k.stockAfter("lighting", "a lamp turned on")
	settle()
	if n := calls(); n != 0 {
		t.Fatalf("CONTROLS: the first beat, the same part, a lamp: %d looks", n)
	}
	at += 12 * 3600 // another part of the day
	r.k.stockPart()
	settle()
	if n := calls(); n != 1 {
		t.Fatalf("the day's part turned: %d looks", n)
	}
	r.k.stockAfter("cooking", "begin cooking done")
	settle()
	if n := calls(); n != 2 {
		t.Fatalf("a cooking done: %d looks", n)
	}
}
