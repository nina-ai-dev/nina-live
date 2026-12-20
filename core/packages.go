package core

// An installed plugin's own rules (docs/design/module-hosts.md, accepted 2026-12-10): a marketplace plugin cannot add
// itself to her compiled composition, so one with rules of its own (the kitchen) brings its certified package (its
// image, port.rows and intent.yaml), and it runs on a runtime of its own beside hers (ontolink.Load). Its card is
// its intent.yaml's; each call is asked of her director, carried out on its runtime and told to her director
// (ontolink's Person). What its rules read of the world comes from its module, as its host.yaml declares (readings:
// its tool, asked with the verb and the frame; the answer checked by ReadAnswer). A wait it begins is carried by her
// timers, and its ring is told back (WaitOver).

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// PluginPackage is an installed plugin's package and the way to its module.
type PluginPackage struct {
	Plugin string           // the installed plugin that brings it
	Pkg    ontolink.Package // its files, and the SHA-256 its marketplace listing pins (never the plugin's own word)
	// Read calls a tool of the plugin's module (its host.yaml's readings: tool) with args → its answer's text
	Read func(ctx context.Context, tool string, args map[string]any) (string, error)
}

// ReadingsWait bounds a readings call: it is made inside the link's lock and the home's Hold.
const ReadingsWait = 2 * time.Second

type ownRules struct {
	plugin string // the installed plugin that brought it
	p      *ontolink.Plugin
	mu     sync.Mutex
	values ontolink.Frame // the last readings answer's values: its reports' frame (a wait's minutes, an item)
}

func (o *ownRules) setValues(v ontolink.Frame) {
	o.mu.Lock()
	o.values = v
	o.mu.Unlock()
}

func (o *ownRules) report(string) ontolink.Frame {
	o.mu.Lock()
	defer o.mu.Unlock()
	f := ontolink.Frame{}
	for k, v := range o.values {
		f[k] = v
	}
	return f
}

type packages struct {
	mu     sync.Mutex
	loaded map[string]*ownRules
	cards  map[string]metishome.Tool // each card made once: kept when it is turned off, and offered only while on (PackageOn)
	order  []string
	waits  map[string][2]string // a timer's subject → the procedure and the wait it carries (WaitOver at its ring)
	going  map[string]string    // an open procedure of a package → its plugin's package (kept in her log: packages going)
	about  map[string]string    // an open procedure → the person's words for it (its begin's frame: "pasta")
	class  map[string]string    // an open procedure → its class, as her link began it
	asking string               // the words of the call being asked now (calls are one at a time: Home.Hold)
	told   bool                 // what was going before her restart: said once
	dirs   map[string]string    // each package's folder (its intent.yaml: the card, and the rules that ask, asksOf)
}

// LoadPackage checks an installed plugin's package and puts it beside her domains. Refused, with the reason: without
// her home's gate (no director to ask), a package that is not the certified one or does not fit her ontology, or a
// name she has already.
func (k *Core) LoadPackage(pp PluginPackage) error {
	name := pp.Pkg.Name
	if k.gate == nil || k.Home == nil {
		return fmt.Errorf("%s: her home's gate is off (no ontology): no director to ask about its acts, so it is not loaded", name)
	}
	k.pk.mu.Lock()
	_, already := k.pk.loaded[name]
	k.pk.mu.Unlock()
	if already {
		return nil
	}
	card, err := metishome.ToolForDir(pp.Pkg.Dir, name)
	if err != nil {
		return fmt.Errorf("%s: its card: %w", name, err)
	}
	p, err := ontolink.Load(k.gate.L.T, pp.Pkg)
	if err != nil {
		return err
	}
	own := &ownRules{plugin: pp.Plugin, p: p}
	p.Readings = k.readingsOf(name, p.Bridge, pp.Read, own)
	p.Report = own.report
	p.Told = k.toldOf(name, p.Bridge, pp.Read)
	k.Home.Hold(func() { err = k.gate.L.Add(name, p) })
	if err != nil {
		p.M.Close()
		return err
	}
	k.pk.mu.Lock()
	if k.pk.loaded == nil {
		k.pk.loaded, k.pk.cards = map[string]*ownRules{}, map[string]metishome.Tool{}
	}
	k.pk.loaded[name] = own
	if _, had := k.pk.cards[name]; !had {
		k.pk.order = append(k.pk.order, name)
	}
	k.pk.cards[name] = card
	if k.pk.dirs == nil {
		k.pk.dirs = map[string]string{}
	}
	k.pk.dirs[name] = pp.Pkg.Dir
	k.pk.mu.Unlock()
	k.packageLog("loaded", map[string]any{"plugin": name, "sha256": pp.Pkg.SHA256})
	k.endedAtRestart()
	return nil
}

// endedAtRestart: a procedure of a package going when she stopped is not taken up again (its state is its runtime's,
// and that starts empty): it ended with her restart, and she says so, once.
func (k *Core) endedAtRestart() {
	k.pk.mu.Lock()
	if k.pk.told || k.Log == nil {
		k.pk.mu.Unlock()
		return
	}
	k.pk.told = true
	k.pk.mu.Unlock()
	e, ok, err := k.Log.Latest(context.Background(), "packages", "going")
	var was map[string]json.RawMessage
	if err != nil || !ok || json.Unmarshal(e.Data, &was) != nil || len(was) == 0 {
		return
	}
	var what, procs, classes []string // the person's words; the ids for her log only
	for proc, raw := range was {
		var g goingRecord
		if json.Unmarshal(raw, &g) != nil { // an older row: the plugin's name alone
			json.Unmarshal(raw, &g.Plugin)
		}
		if g.Class != "" && !slices.Contains(classes, g.Class) {
			classes = append(classes, g.Class)
		}
		w := g.Plugin
		if g.About != "" {
			w = fmt.Sprintf("the %s (%s)", g.About, g.Plugin)
		}
		what, procs = append(what, w), append(procs, g.Plugin+" "+proc)
	}
	sort.Strings(what)
	sort.Strings(procs)
	k.Log.Append(k.Cfg.Now(), "packages", "going", "", "her restart", map[string]goingRecord{}, 1)
	d := map[string]any{"procedures": procs, "said": what}
	if k.Cfg.RulesKeep && k.gate != nil && len(classes) > 0 {
		// what her director kept is back (keep.go): it hears these ended with her restart, as she says they did
		sort.Strings(classes)
		var told []string
		for _, c := range classes {
			told = append(told, "noted(end,"+c+")")
		}
		var out []string
		var err error
		k.Home.Hold(func() { out, err = k.gate.L.Consider(ontolink.Frame{}, k.knownOnly(told)...) })
		d["told"], d["concluded"] = told, out
		if err != nil {
			d["error"] = err.Error()
		}
	}
	k.packageLog("ended-at-restart", d)
	if k.View != nil {
		go k.View.Say("packages", "important", fmt.Sprintf("You were restarted, and what was going ended with it: %s (its steps are "+
			"not kept across a restart). Tell the person in a few words, when the moment is quiet, so they can start it again.", strings.Join(what, ", ")))
	}
}

// goingRecord: an open procedure of a package, as her log keeps it across a restart.
type goingRecord struct {
	Plugin string `json:"plugin"`
	About  string `json:"about,omitempty"` // the words its begin was asked with ("tomato pasta")
	Class  string `json:"class,omitempty"` // its class, as her link began it (what her director holds going)
}

// packageCrossing: the link's crossing of a package's procedure, beginning or ending, as the link types it
// (ontolink Crossing.Proc; called inside the link's lock: only the map and a log row). A wait that is over ends nothing.
func (k *Core) packageCrossing(c ontolink.Crossing) {
	p := c.Proc
	if p == nil || p.How == ontolink.ProcWaitOver {
		return
	}
	what := c.What
	k.pk.mu.Lock()
	defer k.pk.mu.Unlock()
	proc, name := p.ID, p.Plugin
	if p.How == ontolink.ProcBegins {
		if _, ours := k.pk.loaded[name]; !ours {
			return
		}
		if k.pk.going == nil {
			k.pk.going = map[string]string{}
		}
		k.pk.going[proc] = name
		if k.pk.about == nil {
			k.pk.about = map[string]string{}
		}
		k.pk.about[proc] = k.pk.asking
		if k.pk.class == nil {
			k.pk.class = map[string]string{}
		}
		k.pk.class[proc] = p.Class
	} else if _, ours := k.pk.going[proc]; ours {
		delete(k.pk.going, proc)
		delete(k.pk.about, proc)
		delete(k.pk.class, proc)
	} else {
		return
	}
	if k.Log != nil {
		now := map[string]goingRecord{}
		for p, n := range k.pk.going {
			now[p] = goingRecord{Plugin: n, About: k.pk.about[p], Class: k.pk.class[p]}
		}
		k.Log.Append(k.Cfg.Now(), "packages", "going", "", what, now, 1)
	}
}

// PackageCard makes the card of an installed plugin's package that is off, without loading it: her voice's tools are
// fixed when her voice starts, so a plugin turned on while she runs has its card there already (a call says it is off
// until then). Only from the certified files (its digest is its pin): nothing unchecked goes into her tools.
func (k *Core) PackageCard(pp PluginPackage) error {
	name := pp.Pkg.Name
	if k.gate == nil {
		return fmt.Errorf("%s: her home's gate is off: no card", name)
	}
	got, err := ontolink.Digest(pp.Pkg)
	if err != nil {
		return fmt.Errorf("%s: its files: %w", name, err)
	}
	if pp.Pkg.SHA256 == "" || !strings.EqualFold(got, pp.Pkg.SHA256) {
		return fmt.Errorf("%s: it is not the certified package (sha256 %s, want %q)", name, got, pp.Pkg.SHA256)
	}
	if _, taken := k.gate.L.Plugins[name]; taken {
		return fmt.Errorf("%s: she has a domain of that name", name)
	}
	card, err := metishome.ToolForDir(pp.Pkg.Dir, name)
	if err != nil {
		return fmt.Errorf("%s: its card: %w", name, err)
	}
	k.pk.mu.Lock()
	defer k.pk.mu.Unlock()
	if k.pk.cards == nil {
		k.pk.loaded, k.pk.cards = map[string]*ownRules{}, map[string]metishome.Tool{}
	}
	if _, had := k.pk.cards[name]; !had {
		k.pk.order = append(k.pk.order, name)
		k.pk.cards[name] = card
	}
	return nil
}

// PackageOn: whether tool is the card of a plugin's own package (owned), and whether its rules are loaded now (on): a
// card of a plugin turned off is not offered to her voice (app liveOffer; the user, 2026-12-20: a plugin's tools go
// with the plugin on, not with it installed).
func (k *Core) PackageOn(tool string) (owned, on bool) {
	k.pk.mu.Lock()
	defer k.pk.mu.Unlock()
	for name, c := range k.pk.cards {
		if c.Function.Name == tool {
			return true, k.pk.loaded[name] != nil
		}
	}
	return false, false
}

// UnloadPackage takes the package a plugin brought away (the plugin turned off, updated, uninstalled; named by the
// plugin or its package): what of it was going is over for her director (Link.Remove); its card stays and says it is
// off. Nothing loaded by that name: nothing to do.
func (k *Core) UnloadPackage(plugin string) error {
	k.pk.mu.Lock()
	name := ""
	for n, o := range k.pk.loaded {
		if n == plugin || o.plugin == plugin {
			name = n
		}
	}
	delete(k.pk.loaded, name)
	k.pk.mu.Unlock()
	if name == "" {
		return nil
	}
	var err error
	k.Home.Hold(func() { err = k.gate.L.Remove(name) })
	k.packageLog("unloaded", map[string]any{"plugin": name, "error": errText(err)})
	return err
}

// readingsOf: what its rules read for an act of a verb its host.yaml declares readings for, from its module.
func (k *Core) readingsOf(name string, b *ontolink.Bridge, read func(context.Context, string, map[string]any) (string, error), own *ownRules) func(string, ontolink.Frame) []string {
	return func(verb string, f ontolink.Frame) []string {
		if b.Readings == nil || len(b.Readings.Verbs[verb]) == 0 {
			return nil
		}
		own.setValues(nil)
		if read == nil {
			k.packageLog("readings", map[string]any{"plugin": name, "verb": verb, "error": "no module to ask"})
			return nil
		}
		frame := map[string]any{}
		for key, v := range f {
			frame[key] = v
		}
		ctx, cancel := context.WithTimeout(context.Background(), ReadingsWait)
		defer cancel()
		raw, err := read(ctx, b.Readings.Tool, map[string]any{"verb": verb, "frame": frame})
		var a ontolink.Answer
		if err == nil {
			a, err = b.ReadAnswer(verb, []byte(raw))
		}
		if err != nil { // no answer: her rules decide without it
			k.packageLog("readings", map[string]any{"plugin": name, "verb": verb, "error": err.Error()})
			return nil
		}
		own.setValues(a.Values)
		k.packageLog("readings", map[string]any{"plugin": name, "verb": verb, "atoms": a.Atoms, "values": a.Values})
		return a.Atoms
	}
}

// toldOf: what its rules did with each act, told to its module's told tool (host.yaml's told:), so that the module
// keeps its state (a recipe's step) by what was decided. Inside the link's lock: bounded as readings are; a failure is
// logged (the module's state may then be behind: its next readings say what it has).
func (k *Core) toldOf(name string, b *ontolink.Bridge, read func(context.Context, string, map[string]any) (string, error)) func(string, ontolink.Act) {
	if b.Told == nil {
		return nil
	}
	return func(verb string, a ontolink.Act) {
		reports := append([]string{}, a.Reports...)
		args := map[string]any{"verb": verb, "cmd": a.Cmd, "done": a.Done, "refused": a.Refused, "advanced": a.Advanced, "reports": reports}
		err := fmt.Errorf("no module to tell")
		if read != nil {
			ctx, cancel := context.WithTimeout(context.Background(), ReadingsWait)
			_, err = read(ctx, b.Told.Tool, args)
			cancel()
		}
		k.packageLog("told", map[string]any{"plugin": name, "verb": verb, "act": args, "error": errText(err)})
		if o, ok := b.Offers[verb]; ok && a.Done { // a cooking begun or ended: the stock looked at again (stock.go)
			k.stockAfter(o.Class, fmt.Sprintf("%s %s done (%s)", o.Deed, o.Class, name))
		}
	}
}

// PackageTools: the installed packages' cards, as a task's or her voice's tools.
func (k *Core) PackageTools(from string) []tasks.Tool {
	k.pk.mu.Lock()
	defer k.pk.mu.Unlock()
	var out []tasks.Tool
	for _, name := range k.pk.order {
		name, t := name, k.pk.cards[name]
		out = append(out, tasks.Tool{Name: t.Function.Name, Description: t.Function.Description, Parameters: t.Function.Parameters,
			Domain: name, Call: func(ctx context.Context, args map[string]any) (string, string) {
				at := k.Log.Last()
				st, text := k.callPackage(from, name, args)
				o := k.askedAgain(ctx, name, at, metishome.Outcome{Status: st, Text: text}, 0) // a rule of it that asks
				return o.Status, o.Text
			}})
	}
	return out
}

// callPackage: a call of an installed package's card, asked of her director and carried out on its runtime.
func (k *Core) callPackage(from, name string, args map[string]any) (status, text string) {
	verb, _ := args["intent"].(string)
	if verb == "" {
		return "error", "the call needs an intent"
	}
	f := personsFrame(args)
	k.pk.mu.Lock()
	_, on := k.pk.loaded[name]
	k.pk.mu.Unlock()
	if !on {
		return "refused", fmt.Sprintf("Not done: %s is off (its rules are not loaded). Say so.", name)
	}
	role := k.asksAs()
	var o ontolink.Outcome
	var err error
	k.Home.Hold(func() {
		k.pk.mu.Lock()
		k.pk.asking = frameWords(f)
		k.pk.mu.Unlock()
		o, err = k.gate.L.Person(role, name, verb, f)
		k.pk.mu.Lock()
		k.pk.asking = ""
		k.pk.mu.Unlock()
	})
	k.packageLog("call", map[string]any{"plugin": name, "verb": verb, "frame": f, "from": from, "role": role,
		"status": o.Status, "reason": o.Reason, "because": o.Because, "error": errText(err)})
	what := strings.ToLower(verb)
	if o.Deed != "" {
		what = o.Deed + " " + o.Class
	}
	switch {
	case err != nil:
		return "error", fmt.Sprintf("Not done: %s could not be asked or carried out (%v). Say so; do not try another way.", name, err)
	case o.Status == "confirmed":
		return "done", fmt.Sprintf("Done: %s (%s).", what, name)
	case o.Status == "doubted":
		return "refused", fmt.Sprintf("Not done yet: to %s is not easily taken back, and needs the person's yes. Ask them whether to do exactly this.", what)
	case o.Status == "declined" && o.Reason == "refused":
		return "refused", fmt.Sprintf("Not done: %s's own rules did not take it now (to %s: not ready, or not in a state for it). Say so; do not try another way.", name, what)
	case o.Status == "declined":
		why := o.Reason
		if len(o.Because) > 0 {
			why += ": " + strings.Join(o.Because, ", ")
		}
		return "refused", fmt.Sprintf("Not done: to %s was declined by her rules (%s). Say so, and why; do not try another way.", what, why)
	}
	return "failed", fmt.Sprintf("It did not work: %s (%s %s).", what, o.Status, o.Reason)
}

// carryWait: one of her own proposals the link asks the host to carry out (Link.Carry). Only a wait of an installed
// plugin's procedure is carried: a timer for its minutes, its ring told back (WaitOver). Any other is dropped, as it
// was before a host carried any (its ticket closed, nothing done or told). Called inside the link's lock: both are
// done apart.
func (k *Core) carryWait(pr ontolink.Proposal) bool {
	t, f := pr.Ticket, pr.Frame
	if t.Deed != "begin" || t.Class != "timer" || f["for"] == "" || f["wait"] == "" || f["minutes"] == "" {
		go func() {
			k.Home.Hold(func() { k.gate.L.Done(t, ontolink.Outcome{Status: "dropped"}) })
			k.packageLog("not-carried", map[string]any{"deed": t.Deed, "class": t.Class, "plugin": t.Plugin, "verb": t.Verb})
		}()
		return false
	}
	k.pk.mu.Lock()
	subject := k.waitWords(f)
	if k.pk.waits == nil {
		k.pk.waits = map[string][2]string{}
	}
	k.pk.waits[subject] = [2]string{f["for"], f["wait"]} // the ids are the host's: she says the person's words
	k.pk.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), k.Cfg.CallTimeout)
		defer cancel()
		o := k.Call(metishome.WithRole(ctx, FromRoutine), "home_timers", map[string]any{"intent": "SET", "minutes": f["minutes"], "subject": subject})
		status := "confirmed"
		if o.Status != "done" {
			status = "failed"
		}
		var err error
		k.Home.Hold(func() { err = k.gate.L.Done(t, ontolink.Outcome{Status: status}) })
		k.packageLog("wait", map[string]any{"for": f["for"], "wait": f["wait"], "minutes": f["minutes"], "timer": o.Status, "error": errText(err)})
	}()
	return true
}

// waitWords: what she calls a procedure's wait when it is set and when it rings: the procedure's own words (what its
// begin was asked with: "the pasta"; else its plugin: "the kitchen") and the step, when the module's values name it
// ("the pasta: simmer"). One already taken is told apart. Called with pk.mu held.
func (k *Core) waitWords(f ontolink.Frame) string {
	what := k.pk.about[f["for"]]
	if what == "" {
		what = firstNonEmpty(k.pk.going[f["for"]], "procedure")
	}
	if !strings.HasPrefix(strings.ToLower(what), "the ") {
		what = "the " + what
	}
	if step := strings.TrimSpace(firstNonEmpty(f["step"], f["what"])); step != "" {
		what += ": " + step
	}
	s := what
	for i := 2; ; i++ {
		if _, taken := k.pk.waits[s]; !taken {
			return s
		}
		s = fmt.Sprintf("%s (%d)", what, i)
	}
}

// personsFrame: a call's arguments that are the person's (its slots), without the gate's own (the intent, the force
// and quote of the turn, its manner, its act): what a package is asked, and what a doubted request is asked in words
// (yes.go heldWords).
func personsFrame(args map[string]any) ontolink.Frame {
	f := ontolink.Frame{}
	for key, v := range args {
		switch key {
		case "intent", "force", "quote", "manner", "for_minutes", "act":
			continue
		}
		if v != nil {
			f[key] = fmt.Sprint(v)
		}
	}
	return f
}

// frameWords: the person's words in a call's frame ({recipe: pasta} → "pasta"), its slots in order.
func frameWords(f ontolink.Frame) string {
	var keys, out []string
	for key := range f {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if v := strings.TrimSpace(f[key]); v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, " ")
}

// waitRang: a timer rang; if it carried a procedure's wait, her director is told the wait is over.
func (k *Core) waitRang(subject string) {
	k.pk.mu.Lock()
	w, ok := k.pk.waits[subject]
	delete(k.pk.waits, subject)
	k.pk.mu.Unlock()
	if !ok || k.gate == nil {
		return
	}
	go func() {
		var err error
		k.Home.Hold(func() { err = k.gate.L.WaitOver(w[0], w[1]) })
		k.packageLog("wait-over", map[string]any{"for": w[0], "wait": w[1], "error": errText(err)})
	}()
}

func (k *Core) packageLog(kind string, d map[string]any) {
	if k.Log != nil {
		k.Log.Append(k.Cfg.Now(), "ontology", "package-"+kind, "", "", d, 1)
	}
}
