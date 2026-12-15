package core

// A supply's stock for her rules (nina-narratives ontology/provides.yaml, stocks:; methodology/ONTOLOGY-FIRST.md,
// step 5, a pantry). No member of her home reads a pantry: a provider's read tool does (the kitchen's Grocy). A plugin
// names the tool and the list of its answer that holds what runs low (its ontology.yaml, stock:). She asks it at a
// few moments, never in a loop: when a provider is ready (her start, a plugin turned on), at each change of the day's
// part, and after an act of hers on an entry or a cooking that was done. From the answer:
//   - her planner has the reading: short(S) while the list has anything, else have(S) (the row's plan: names). Her
//     director has none: there short(S) is an edge, used up by a rule, and as a reading it was left over at every
//     question as something nothing explains (measured 2026-12-10; provides.yaml, catalog abec673);
//   - her director is told the edge when it changes: short(S) when a supply that was there runs low, restocked(S)
//     when one that was short is there again (the row's edges:). The first look tells nothing, as with a level.
//     What the edge leads to needs a cooking that is coming (activity: restock); nothing says that at a stock's
//     change yet, so what her rules conclude is journaled and no more.
// The names of what runs low are the provider's words, kept for what she says (journal: stream ontology, kind
// stock), never an atom. A read that fails is not known: no reading, never an edge; the next answer is compared
// with the last one known. Two providers of one supply: short if either says so; there only if each one answered.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"

	"gopkg.in/yaml.v3"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"

	"github.com/nina-ai-dev/nina-live/taste"
)

// StockSpec: one plugin's stock: entry (its ontology.yaml): the supply it reads, by which tool, in which list.
type StockSpec struct {
	Provider string // the plugin
	Class    string // the supply: a stocks: row's, or a class below one
	Read     string // its read tool
	Short    string // the field of its answer that lists what runs low
}

// StockWait bounds one provider's read.
var StockWait = 5 * time.Second

// The classes an act of hers on which is followed by a look at the stock and the plans (the list's entries, a
// cooking, the week's plan).
const stockAfterEntry, stockAfterCooking, stockAfterPlan = "entry", "cooking", "plan"

// stockRow: one of the ontology's stocks: rows.
type stockRow struct {
	Supply string `yaml:"supply"`
	Edges  struct {
		Low  string `yaml:"low"`
		Back string `yaml:"back"`
	} `yaml:"edges"`
	Plan struct {
		Low   string `yaml:"low"`
		There string `yaml:"there"`
	} `yaml:"plan"`
}

// readStockRows reads the ontology's stocks: (none: no stock is read, and nothing said of it).
func readStockRows(ontology string) []stockRow {
	if ontology == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(ontology, "provides.yaml"))
	if err != nil {
		return nil
	}
	var t struct {
		Stocks []stockRow `yaml:"stocks"`
	}
	if yaml.Unmarshal(b, &t) != nil {
		return nil
	}
	var out []stockRow
	for _, r := range t.Stocks {
		if r.Supply != "" && r.Edges.Low != "" && r.Edges.Back != "" && r.Plan.Low != "" && r.Plan.There != "" {
			out = append(out, r)
		}
	}
	return out
}

// stockState: what the looks found (under mu).
type stockState struct {
	mu      sync.Mutex
	known   map[string]bool     // supply class → short, as last known (what an edge is a change from)
	now     map[string]bool     // supply class → short, as the last look read it (the reading; absent: not known)
	names   map[string][]string // supply class → what runs low, in the providers' words
	whose   map[string][]string // supply class → whose list it is: each provider that says it runs low (stockWhose)
	running bool
	again   bool
	part    string // the day's part at the last beat ("": none yet)
	// what is planned for today (coming.go): class → what is planned, in the providers' words; and whether a look was
	coming       map[string][]string
	comingLooked bool
	kept         []string // her notes of what runs low for what is coming, kept while nobody was there
}

// within: the class, or one above it (her ontology's is_a; a class of the united vocabulary as what it is judged as).
func (k *Core) within(class, other string) bool {
	g := k.gate
	class = k.classOf(class) // a class of the vocabulary: as the one of hers it is judged as (judged.go)
	for c, n := class, 0; c != "" && n < 64; n++ {
		if c == other {
			return true
		}
		if g == nil {
			return false
		}
		c = g.L.T.Above[c]
	}
	return false
}

// stockRowOf: the row a supply class is read by (its own, or one above it's).
func (k *Core) stockRowOf(class string) (stockRow, bool) {
	for _, r := range k.stockRows {
		if k.within(class, r.Supply) {
			return r, true
		}
	}
	return stockRow{}, false
}

// stockAtoms: the stock as her planner's readings, sorted (short(food), have(food)); never her director's.
func (k *Core) stockAtoms() []string {
	k.stock.mu.Lock()
	defer k.stock.mu.Unlock()
	var out []string
	for class, short := range k.stock.now {
		r, ok := k.stockRowOf(class)
		if !ok {
			continue
		}
		p := r.Plan.There
		if short {
			p = r.Plan.Low
		}
		out = append(out, p+"("+class+")")
	}
	sort.Strings(out)
	return out
}

// StockReady: a provider is ready (her start, a plugin turned on or started again): its stock, or its plan, is
// looked at.
func (k *Core) StockReady(plugin string) {
	if k.Cfg.Stocks != nil {
		for _, s := range k.Cfg.Stocks() {
			if s.Provider == plugin {
				k.ReadStock(plugin + " ready")
				return
			}
		}
	}
	if k.Cfg.Comings != nil {
		for _, s := range k.Cfg.Comings() {
			if s.Provider == plugin {
				k.ReadStock(plugin + " ready")
				return
			}
		}
	}
}

// looksAtAll: there is a stock or a plan to read.
func (k *Core) looksAtAll() bool {
	return (k.Cfg.Stocks != nil || k.Cfg.Comings != nil) && k.Cfg.HoldRead != nil
}

// stockAfter: an act of hers on a class was done: on an entry, a cooking or a plan, the stock and the plans are looked
// at again.
func (k *Core) stockAfter(class, what string) {
	if class != "" && (k.within(class, stockAfterEntry) || k.within(class, stockAfterCooking) || k.within(class, stockAfterPlan)) {
		k.ReadStock(what)
	}
}

// stockPart: at each beat, a change of the day's part is a moment to look (the first beat sets it, looks at nothing).
func (k *Core) stockPart() {
	if !k.looksAtAll() || k.Cfg.Now == nil {
		return
	}
	now := k.Cfg.Now()
	part := taste.Part(time.Unix(int64(now), int64((now-float64(int64(now)))*1e9)))
	k.stock.mu.Lock()
	was := k.stock.part
	k.stock.part = part
	k.stock.mu.Unlock()
	if was != "" && was != part {
		k.ReadStock("the " + part + " began")
	}
}

// ReadStock looks at the stock in the background: one look at a time, and one more if asked meanwhile.
func (k *Core) ReadStock(why string) {
	if !k.looksAtAll() {
		return
	}
	k.stock.mu.Lock()
	if k.stock.running {
		k.stock.again = true
		k.stock.mu.Unlock()
		return
	}
	k.stock.running = true
	k.stock.mu.Unlock()
	go func() {
		for {
			k.lookStock(why)
			k.stock.mu.Lock()
			if !k.stock.again {
				k.stock.running = false
				k.stock.mu.Unlock()
				return
			}
			k.stock.again = false
			k.stock.mu.Unlock()
			why = "asked again meanwhile"
		}
	}()
}

// stockLook: what one supply's providers answered at a look.
type stockLook struct {
	providers []string
	answered  int
	short     bool
	names     []string
	whose     []string
	errs      []string
}

// lookStock: one look (synchronous): what is planned first (coming.go), then each provider of a stock read, the
// readings set, each change told; and a stock still short told again when something became coming.
func (k *Core) lookStock(why string) {
	if !k.looksAtAll() {
		return
	}
	became := k.lookComing(why)
	var specs []StockSpec
	if k.Cfg.Stocks != nil {
		specs = k.Cfg.Stocks()
	}
	looks := map[string]*stockLook{}
	for _, s := range specs {
		if _, ok := k.stockRowOf(s.Class); !ok {
			k.stockLog(map[string]any{"class": s.Class, "providers": []string{s.Provider}, "why": why,
				"error": fmt.Sprintf("%s is no stocks: row's supply nor below one (provides.yaml): not read", s.Class)})
			continue
		}
		l := looks[s.Class]
		if l == nil {
			l = &stockLook{}
			looks[s.Class] = l
		}
		l.providers = append(l.providers, s.Provider)
		ctx, cancel := context.WithTimeout(context.Background(), StockWait)
		raw, err := k.Cfg.HoldRead(ctx, s.Provider, s.Read, map[string]any{})
		cancel()
		var names []string
		if err == nil {
			names, err = shortNames(raw, s.Short)
		}
		if err != nil {
			l.errs = append(l.errs, fmt.Sprintf("%s %s: %v", s.Provider, s.Read, err))
			continue
		}
		l.answered++
		if len(names) > 0 {
			l.short = true
			l.names = append(l.names, names...)
			l.whose = append(l.whose, stockWhose(s.Provider, raw))
		}
	}
	classes := make([]string, 0, len(looks))
	for c := range looks {
		classes = append(classes, c)
	}
	sort.Strings(classes)
	type edge struct {
		atom string
		d    map[string]any
	}
	var edges []edge
	k.stock.mu.Lock()
	if k.stock.now == nil {
		k.stock.known, k.stock.now, k.stock.names = map[string]bool{}, map[string]bool{}, map[string][]string{}
		k.stock.whose = map[string][]string{}
	}
	for c := range k.stock.now { // a supply no provider reads any more is not known
		if looks[c] == nil {
			delete(k.stock.now, c)
			delete(k.stock.names, c)
			delete(k.stock.whose, c)
		}
	}
	for _, c := range classes {
		l := looks[c]
		r, _ := k.stockRowOf(c)
		d := map[string]any{"class": c, "providers": l.providers, "why": why}
		if len(l.errs) > 0 {
			d["error"] = strings.Join(l.errs, "; ")
		}
		known := l.short || l.answered == len(l.providers) // short if either; there only if each one answered
		if !known {
			delete(k.stock.now, c)
			delete(k.stock.names, c)
			delete(k.stock.whose, c)
			d["reading"] = ""
			edges = append(edges, edge{"", d}) // logged, never told
			continue
		}
		k.stock.now[c] = l.short
		k.stock.names[c] = l.names
		k.stock.whose[c] = l.whose
		if l.short {
			d["reading"], d["short"] = r.Plan.Low+"("+c+")", l.names
		} else {
			d["reading"] = r.Plan.There + "(" + c + ")"
		}
		was, had := k.stock.known[c]
		k.stock.known[c] = l.short
		switch {
		case had && !was && l.short:
			edges = append(edges, edge{r.Edges.Low + "(" + c + ")", d})
		case had && was && !l.short:
			edges = append(edges, edge{r.Edges.Back + "(" + c + ")", d})
		default: // the first look, or no change: nothing told
			edges = append(edges, edge{"", d})
			if had && was && l.short && len(became) > 0 { // short since before, and something became coming: told again
				edges = append(edges, edge{r.Edges.Low + "(" + c + ")", map[string]any{"class": c, "providers": l.providers,
					"why": why, "reading": d["reading"], "short": l.names, "again": "became coming: " + strings.Join(became, ", ")}})
			}
		}
	}
	k.stock.mu.Unlock()
	g := k.gate
	for _, e := range edges {
		if e.atom != "" && g != nil {
			out, err := k.considerHeld(g, e.atom) // her proposals are her host's to say: none carried out
			e.d["edge"], e.d["concluded"] = e.atom, out
			if err != nil {
				e.d["tell_error"] = err.Error()
			}
			if said := k.stockConcluded(out); said != "" {
				e.d["note"] = said
			}
		}
		k.stockLog(e.d)
	}
}

// considerHeld: an edge told her director with the home held (as tellHeld), by ontolink's Consider: what it concludes
// is returned, and no proposal of hers is carried out (her host says it: stockConcluded).
func (k *Core) considerHeld(g *ontolink.Gate, atoms ...string) (out []string, err error) {
	if k.Home == nil {
		return g.L.Consider(ontolink.Frame{}, atoms...)
	}
	k.Home.Hold(func() { out, err = g.L.Consider(ontolink.Frame{}, atoms...) })
	return out, err
}

// The proposal of hers a stock's edge leads to that her host says (provides.yaml plans:): an entry for the list.
const stockProposal = "propose(add,entry)"

// stockConcluded: what a stock's edge concluded (now, or told late: Link.Considered). Her director's proposal of an
// entry for a supply short and something coming (activity restock: propose(add,entry) wanted_for(S,C)) is one note
// to her voice: what runs low in the provider's words, what is planned, an offer; she adds nothing before a yes
// (the yes is a request like any other: kitchen_add, judged). Nobody there (her presence known and nobody), or quiet
// asked (quietNow: her narration lowered, do-not-disturb, the premises' quiet hours): kept, and said when somebody
// comes in or a conversation opens and quiet is not asked. Kept for quiet because View.Say has no filter of its own:
// the voice's holds back an info note only while she is asleep or her narration is lowered, and do-not-disturb and
// the quiet hours never reach it (they are a reading for her rules). Anything else (restocked's idea, nothing):
// journaled only. → how it went: "said", "kept", "kept: quiet", or "".
func (k *Core) stockConcluded(out []string) string {
	if !slices.Contains(out, stockProposal) {
		return ""
	}
	supply, class := "", ""
	for _, a := range out {
		if t, ok := dagent.ParseTerm(a); ok && t.Pred == "wanted_for" && len(t.Args) == 2 {
			supply, class = t.Args[0], t.Args[1]
			break
		}
	}
	k.stock.mu.Lock()
	names, whose := slices.Clone(k.stock.names[supply]), slices.Clone(k.stock.whose[supply])
	k.stock.mu.Unlock()
	note := stockNote(names, k.comingTitles(class), whose)
	k.mu.Lock()
	nobody := k.presenceSeen && !k.presence.Present
	k.mu.Unlock()
	if nobody || k.quietNow() {
		k.stock.mu.Lock()
		k.stock.kept = append(k.stock.kept, note)
		k.stock.mu.Unlock()
		if !nobody {
			return "kept: quiet"
		}
		return "kept"
	}
	k.View.Say("stock", "info", note)
	return "said"
}

// stockWhose: whose list a provider's is, for her note: the plugin by its name, its tools, and the service its answer
// says it read (its source: "Grocy (the person's own)" → Grocy), so a yes goes to that plugin's tools and no other
// list (a home's to-do list is a shopping entry too).
func stockWhose(provider string, raw json.RawMessage) string {
	var o struct {
		Source string `json:"source"`
	}
	_ = json.Unmarshal(raw, &o)
	src, _, _ := strings.Cut(strings.TrimSpace(o.Source), " (")
	if rs := []rune(src); len(rs) > 40 {
		src = string(rs[:40])
	}
	if src == "" {
		return "the " + provider + " plugin's own list (its tools)"
	}
	return "the " + provider + " plugin's own list (its tools; " + src + ")"
}

// stockNote: her note, the provider's words for what runs low, the plan's for what is planned, and whose list a yes
// goes to.
func stockNote(names, titles, whose []string) string {
	low := "something on the list of what runs low"
	if len(names) > 0 {
		low = strings.Join(names, ", ")
	}
	planned := "a meal is planned for today"
	switch len(titles) {
	case 0:
	case 1:
		planned = titles[0] + " is planned for today"
	default:
		planned = strings.Join(titles, ", ") + " are planned for today"
	}
	to := "the list of the provider that says it runs low"
	if len(whose) > 0 {
		to = strings.Join(slices.Compact(slices.Sorted(slices.Values(whose))), " or ")
	}
	return fmt.Sprintf("The pantry runs low on %s, and %s. Tell the person in a sentence and offer to put it on the "+
		"shopping list. If they say yes, give it to a task to add it to %s, not to another list. Add nothing unless "+
		"they say yes.", low, planned, to)
}

// sayKept: somebody came in or a conversation opened: what was kept while nobody was there is said now.
func (k *Core) sayKept(why string) {
	if k.quietNow() {
		return // still kept
	}
	k.stock.mu.Lock()
	kept := k.stock.kept
	k.stock.kept = nil
	k.stock.mu.Unlock()
	for _, n := range kept {
		k.View.Say("stock", "info", n)
		k.stockLog(map[string]any{"note": "said", "kept": true, "why": why})
	}
}

// tellHeld tells her director an edge with the home held (no beat meanwhile): her director is asked only in a beat, a
// request, or so (metishome Hold). Told from a goroutine of its own, it ran beside the beat (go test -race).
func (k *Core) tellHeld(g *ontolink.Gate, atoms ...string) (out []string, err error) {
	if k.Home == nil {
		return g.L.Tell(ontolink.Frame{}, atoms...)
	}
	k.Home.Hold(func() { out, err = g.L.Tell(ontolink.Frame{}, atoms...) })
	return out, err
}

func (k *Core) stockLog(d map[string]any) {
	if k.Log != nil {
		k.Log.Append(k.Cfg.Now(), "ontology", "stock", "", "", d, 1)
	}
}

// StockShort: what runs low of each supply, in its providers' words, as the last look read it (for what she says).
func (k *Core) StockShort() map[string][]string {
	k.stock.mu.Lock()
	defer k.stock.mu.Unlock()
	out := map[string][]string{}
	for c, short := range k.stock.now {
		if short {
			out[c] = append([]string(nil), k.stock.names[c]...)
		}
	}
	return out
}

// shortNames: the answer's list in field, as names: each item a string, or an object's product, name or title.
// An answer that is no object, or has no such list, is no answer.
func shortNames(raw json.RawMessage, field string) ([]string, error) {
	var o map[string]json.RawMessage
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, fmt.Errorf("its answer is not an object")
	}
	l, ok := o[field]
	if !ok {
		return nil, fmt.Errorf("its answer has no %s", field)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(l, &items); err != nil {
		return nil, fmt.Errorf("its answer's %s is not a list", field)
	}
	names := []string{}
	for _, it := range items {
		var s string
		if json.Unmarshal(it, &s) != nil {
			var m map[string]any
			json.Unmarshal(it, &m)
			for _, key := range []string{"product", "name", "title"} {
				if v, ok := m[key].(string); ok && v != "" {
					s = v
					break
				}
			}
		}
		s = strings.TrimSpace(s)
		if s == "" {
			s = "something"
		}
		if rs := []rune(s); len(rs) > 80 {
			s = string(rs[:80])
		}
		names = append(names, s)
	}
	return names, nil
}
