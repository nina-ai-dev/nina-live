package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// fakeStock: a provider's read tool, its answer set by the test (an error: it fails).
type fakeStock struct {
	mu           sync.Mutex
	answer       string
	err          error
	calls        []string
	delay        time.Duration     // each read takes this long
	inside, most int               // reads going now, and the most at once
	tools        map[string]string // another tool's answer (the week's plan), "" or missing: answer
	toolErr      map[string]error
	args         []map[string]any // each read's arguments
}

func (f *fakeStock) read(_ context.Context, provider, tool string, args map[string]any) (json.RawMessage, error) {
	f.mu.Lock()
	f.inside++
	f.most = max(f.most, f.inside)
	d := f.delay
	f.mu.Unlock()
	time.Sleep(d)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inside--
	f.calls = append(f.calls, provider+" "+tool)
	f.args = append(f.args, args)
	if err := f.toolErr[tool]; err != nil {
		return nil, err
	}
	if a, ok := f.tools[tool]; ok {
		return json.RawMessage(a), nil
	}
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

// stockRig: a core whose stock is read from f, set before her loop runs (rigConfig), and its clock now() (nil: the
// rig's own).
func stockRig(t *testing.T, now func() float64, specs ...StockSpec) (*rig, *fakeStock) {
	f := &fakeStock{answer: `{"stock": [], "short": []}`}
	if len(specs) == 0 {
		specs = []StockSpec{{Provider: "kitchen", Class: "food", Read: "kitchen_stock", Short: "short"}}
	}
	rigConfig = func(c *Config) {
		c.HoldRead = f.read
		c.Stocks = func() []StockSpec { return specs }
		if now != nil {
			c.Now = now
		}
	}
	t.Cleanup(func() { rigConfig = nil })
	r := packageRig(t)
	rigConfig = nil
	if len(r.k.stockRows) == 0 {
		t.Skip("this catalog's ontology has no stocks: rows")
	}
	return r, f
}

// look: one look as her moments ask it (ReadStock: one at a time), waited for.
func (r *rig) look(why string) {
	r.k.ReadStock(why)
	r.settleStock()
}

func (r *rig) settleStock() {
	for i := 0; i < 1000; i++ {
		r.k.stock.mu.Lock()
		busy := r.k.stock.running
		r.k.stock.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const shortSauce = `{"stock": [{"product": "Spaghetti", "amount": 2}], "short": [{"product": "Tomato sauce", "missing": 1}], "source": "Grocy"}`

// A supply's stock is a reading for her director and her planner, and its change an edge told once. CONTROLS: the
// first look tells nothing; a look with no change tells nothing; a provider that fails is no reading and no edge, and
// the next answer is compared with the last one known; the names are her log's, never an atom.
func TestASupplysStockIsAReadingAndItsChangeAnEdge(t *testing.T) {
	r, f := stockRig(t, nil)
	edges := func() (out []string) {
		for _, d := range r.stockRows() {
			if e, _ := d["edge"].(string); e != "" {
				out = append(out, e)
			}
		}
		return out
	}
	r.look("start") // there
	if got := r.k.stockAtoms(); !slices.Equal(got, []string{"have(food)"}) {
		t.Fatalf("there: %v", got)
	}
	f.set(shortSauce, nil)
	r.look("start") // CONTROL: the first look was there; this is a change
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
	r.look("again") // CONTROL: no change
	if got := edges(); len(got) != 1 {
		t.Fatalf("CONTROL: told again with no change: %v", got)
	}
	f.set(`{"short": []}`, nil)
	r.look("bought")
	if got := edges(); !slices.Equal(got, []string{"short(food)", "restocked(food)"}) {
		t.Fatalf("restocked: %v", got)
	}
	f.set("", errors.New("Grocy: not set"))
	r.look("fails") // CONTROL: no reading, no edge
	if got := r.k.stockAtoms(); len(got) != 0 {
		t.Fatalf("CONTROL: a failed read is a reading: %v", got)
	}
	if got := edges(); len(got) != 2 {
		t.Fatalf("CONTROL: a failed read told: %v", got)
	}
	f.set(`{"nothing": 1}`, nil)
	r.look("no list") // CONTROL: an answer without its list is none
	if got := r.k.stockAtoms(); len(got) != 0 {
		t.Fatalf("CONTROL: an answer with no list: %v", got)
	}
	f.set(shortSauce, nil)
	r.look("short after the failure") // compared with the last known (there)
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
	r, f := stockRig(t, nil, StockSpec{Provider: "kitchen", Class: "food", Read: "kitchen_stock", Short: "short"},
		StockSpec{Provider: "pantry", Class: "food", Read: "pantry_read", Short: "low"},
		StockSpec{Provider: "garage", Class: "lighting", Read: "garage_read", Short: "low"})
	f.set(`{"short": [], "low": ["rice"]}`, nil)
	r.look("start")
	if got := r.k.stockAtoms(); !slices.Equal(got, []string{"short(food)"}) {
		t.Fatalf("one says short: %v", got)
	}
	f.set(`{"short": [], "low": []}`, nil)
	r.look("again")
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
	r, f := stockRig(t, nil)
	f.set(`{"short": []}`, nil)
	r.look("start")
	f.set(shortSauce, nil)
	r.look("ran low")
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
		var concluded []string // what the beat left, less the world's family (going.go), a reading like at(..)
		for _, x := range strings.Fields(strings.Trim(fmt.Sprint(d["concluded"]), "[]")) {
			if !strings.HasPrefix(x, "still(") && !strings.HasPrefix(x, "going_on(") {
				concluded = append(concluded, x)
			}
		}
		if d["edge"] == "short(food)" && fmt.Sprint(concluded) != "[short(food)]" {
			t.Errorf("the edge alone concluded %v", d["concluded"])
		}
	}
}

// The day's part turned is a moment to look; the first beat only learns the part. CONTROLS: a beat in the same part
// looks at nothing; a deed on another class than an entry or a cooking looks at nothing.
func TestTheDaysPartTurnedLooksAgain(t *testing.T) {
	var at atomic.Int64 // her clock, in ms: now, then moved by the test
	at.Store(time.Now().UnixMilli())
	r, f := stockRig(t, func() float64 { return float64(at.Load()) / 1000 })
	calls := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }
	beats := func() { // a few of her beats (100 ms each), then the look they started, if any
		time.Sleep(400 * time.Millisecond)
		r.settleStock()
	}
	beats() // the first beats learnt the part
	at.Add(1000)
	r.k.stockAfter("lighting", "a lamp turned on")
	beats()
	if n := calls(); n != 0 {
		t.Fatalf("CONTROLS: the first beat, the same part, a lamp: %d looks", n)
	}
	at.Add(12 * 3600 * 1000) // twelve hours on: always another part of the day
	beats()
	if n := calls(); n != 1 {
		t.Fatalf("the day's part turned: %d looks", n)
	}
	r.k.stockAfter("cooking", "begin cooking done")
	r.settleStock()
	if n := calls(); n != 2 {
		t.Fatalf("a cooking done: %d looks", n)
	}
}

// Asked from two goroutines at once (a beat and a deed), the stock is looked at one look at a time, and once more
// for what was asked meanwhile: never two reads of a provider at the same time.
func TestOneLookAtATime(t *testing.T) {
	r, f := stockRig(t, nil)
	f.mu.Lock()
	f.answer, f.delay = `{"short": []}`, 30*time.Millisecond
	f.mu.Unlock()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); r.k.ReadStock("at once") }()
	}
	wg.Wait()
	r.settleStock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := len(f.calls); f.most != 1 || n < 1 || n > 2 {
		t.Fatalf("eight asks at once: %d looks, at most %d at a time (one, and one more for those asked meanwhile)", n, f.most)
	}
}
