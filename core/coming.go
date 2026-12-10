package core

// What is planned, so coming (nina-narratives ontology/provides.yaml, plans:; methodology/ONTOLOGY-FIRST.md, step 5,
// a week's plan). A week's plan is a provider's (the kitchen's Mealie): a plugin names its read tool, the list of its
// answer that holds what is planned and each one's day field (its ontology.yaml, coming:), and the tool's arguments,
// plain or her host's own ($today: her local day). It is read at the stock's moments, before the stock (one look
// does both, stock.go), and what is planned for today (her local day) is coming:
//   - her director has the reading coming(C) with each question and each edge told (as level_is), her planner too;
//   - nothing is told when it changes (a reading, not an edge); but a stock still short is told again when a class
//     becomes coming that was not at the last look (a meal planned for today, the pantry short since yesterday).
// Nothing planned today, or a read that fails: not coming (a plan nobody reads foretells nothing). The first look
// makes nothing become coming (nothing is known to have changed). Journal: stream ontology, kind coming.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ComingSpec: one plugin's coming: entry (its ontology.yaml).
type ComingSpec struct {
	Provider string         // the plugin
	Class    string         // what is planned: a plans: row's class, or a class below one
	Read     string         // its read tool
	List     string         // the field of its answer that lists what is planned
	Day      string         // the field of each that is its day (2026-12-10, or a time on that day)
	Title    string         // the field of each that names it ("": unnamed), for her words only
	Args     map[string]any // the tool's arguments: plain values, or her host's own ($today)
}

// planRow: one of the ontology's plans: rows.
type planRow struct {
	Class   string `yaml:"class"`
	Reading string `yaml:"reading"` // her director's reading: coming(C)
	Plan    string `yaml:"plan"`    // her planner's
}

// readPlanRows reads the ontology's plans: (none: nothing planned is read).
func readPlanRows(ontology string) []planRow {
	if ontology == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(ontology, "provides.yaml"))
	if err != nil {
		return nil
	}
	var t struct {
		Plans []planRow `yaml:"plans"`
	}
	if yaml.Unmarshal(b, &t) != nil {
		return nil
	}
	var out []planRow
	for _, r := range t.Plans {
		if r.Class != "" && r.Reading != "" && r.Plan != "" {
			out = append(out, r)
		}
	}
	return out
}

// planRowOf: the row a class planned is read by (its own, or one above it's).
func (k *Core) planRowOf(class string) (planRow, bool) {
	for _, r := range k.planRows {
		if k.within(class, r.Class) {
			return r, true
		}
	}
	return planRow{}, false
}

// today: her local day, as a plan writes it (2026-12-10).
func (k *Core) today() string {
	now := k.Cfg.Now()
	return time.Unix(int64(now), int64((now-float64(int64(now)))*1e9)).Local().Format("2006-01-02")
}

// comingAtoms: what is coming as her director's readings (coming(cooking)), sorted.
func (k *Core) comingAtoms() []string { return k.comingAs(func(r planRow) string { return r.Reading }) }

// comingPlanAtoms: the same, as her planner's.
func (k *Core) comingPlanAtoms() []string {
	return k.comingAs(func(r planRow) string { return r.Plan })
}

func (k *Core) comingAs(pred func(planRow) string) []string {
	k.stock.mu.Lock()
	defer k.stock.mu.Unlock()
	var out []string
	for class := range k.stock.coming {
		if r, ok := k.planRowOf(class); ok {
			out = append(out, pred(r)+"("+class+")")
		}
	}
	sort.Strings(out)
	return out
}

// comingTitles: the names of what is planned today of a class or below it (her words only; unnamed ones left out).
func (k *Core) comingTitles(class string) (out []string) {
	k.stock.mu.Lock()
	defer k.stock.mu.Unlock()
	cs := make([]string, 0, len(k.stock.coming))
	for c := range k.stock.coming {
		cs = append(cs, c)
	}
	sort.Strings(cs)
	for _, c := range cs {
		if class != "" && !k.within(c, class) {
			continue
		}
		for _, t := range k.stock.coming[c] {
			if t != "" && !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// comingArgs: a spec's arguments for its tool, her host's own filled in ($today); an unknown one is an error.
func (k *Core) comingArgs(s ComingSpec) (map[string]any, error) {
	args := map[string]any{}
	for key, v := range s.Args {
		if str, ok := v.(string); ok && strings.HasPrefix(str, "$") {
			switch str {
			case "$today":
				v = k.today()
			default:
				return nil, fmt.Errorf("args %s: %s is none of her host's ($today)", key, str)
			}
		}
		args[key] = v
	}
	return args, nil
}

// lookComing: what is planned for today, read (synchronous); → the classes that became coming at this look (none at
// the first look).
func (k *Core) lookComing(why string) (became []string) {
	if k.Cfg.Comings == nil || k.Cfg.HoldRead == nil {
		return nil
	}
	today := k.today()
	type look struct {
		providers, planned, errs []string
	}
	looks := map[string]*look{}
	var rows []map[string]any
	for _, s := range k.Cfg.Comings() {
		if _, ok := k.planRowOf(s.Class); !ok {
			rows = append(rows, map[string]any{"class": s.Class, "providers": []string{s.Provider}, "why": why,
				"error": fmt.Sprintf("%s is no plans: row's class nor below one (provides.yaml): not read", s.Class)})
			continue
		}
		l := looks[s.Class]
		if l == nil {
			l = &look{}
			looks[s.Class] = l
		}
		l.providers = append(l.providers, s.Provider)
		args, err := k.comingArgs(s)
		var raw json.RawMessage
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), StockWait)
			raw, err = k.Cfg.HoldRead(ctx, s.Provider, s.Read, args)
			cancel()
		}
		var planned []string
		if err == nil {
			planned, err = plannedOn(raw, s.List, s.Day, s.Title, today)
		}
		if err != nil {
			l.errs = append(l.errs, fmt.Sprintf("%s %s: %v", s.Provider, s.Read, err))
			continue
		}
		l.planned = append(l.planned, planned...)
	}
	k.stock.mu.Lock()
	first := !k.stock.comingLooked
	k.stock.comingLooked = true
	was := k.stock.coming
	now := map[string][]string{}
	for c, l := range looks {
		d := map[string]any{"class": c, "providers": l.providers, "why": why, "day": today, "coming": len(l.planned) > 0}
		if len(l.errs) > 0 {
			d["error"] = strings.Join(l.errs, "; ")
		}
		if len(l.planned) > 0 { // coming if any provider has it planned today; a failed one foretells nothing
			now[c] = l.planned
			d["planned"] = l.planned
			if _, had := was[c]; !had && !first {
				became = append(became, c)
				d["became"] = true
			}
		}
		rows = append(rows, d)
	}
	k.stock.coming = now
	k.stock.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return fmt.Sprint(rows[i]["class"]) < fmt.Sprint(rows[j]["class"]) })
	for _, d := range rows {
		if k.Log != nil {
			k.Log.Append(k.Cfg.Now(), "ontology", "coming", "", "", d, 1)
		}
	}
	sort.Strings(became)
	return became
}

// plannedOn: the items of the answer's list whose day field is day, each named by its title field ("": unnamed, as
// is one whose title is empty).
func plannedOn(raw json.RawMessage, list, dayField, titleField, day string) ([]string, error) {
	var o map[string]json.RawMessage
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, fmt.Errorf("its answer is not an object")
	}
	l, ok := o[list]
	if !ok {
		return nil, fmt.Errorf("its answer has no %s", list)
	}
	var items []map[string]any
	if err := json.Unmarshal(l, &items); err != nil {
		return nil, fmt.Errorf("its answer's %s is not a list of objects", list)
	}
	out := []string{}
	for _, it := range items {
		d, _ := it[dayField].(string)
		if !strings.HasPrefix(strings.TrimSpace(d), day) {
			continue
		}
		name := ""
		if titleField != "" {
			name, _ = it[titleField].(string)
			name = strings.TrimSpace(name)
		}
		if rs := []rune(name); len(rs) > 80 {
			name = string(rs[:80])
		}
		out = append(out, name)
	}
	return out, nil
}
