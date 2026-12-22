package app

// A plugin's adapter to her ontology (nina-narratives methodology/ONTOLOGY-FIRST.md, step 4; the maintainer,
// 2026-12-09): ontology.yaml beside its plugin.yaml names each of its own tools as a read, its own state, or a deed
// on a class. A tool it does not name is not offered to her tasks (hidden: nothing says what it would do to the
// world). A read is called as it is. A deed is asked of her rules first, as a person's request carried by the task,
// and called only when they admit it; what became of it is told back (done, or not).
//
//	tools:
//	  tuya_devices: read
//	  lamp_dim:     {deed: set, class: lighting}
//	  tuya_control: {class: function, by: action, deeds: {"on": begin, "off": end, brightness: set}}
//	  android:      {class: play, by: intent, deeds: {book_pause: pause, clock_timer: {deed: begin, class: timer}}}
//
// by: the argument whose value says which deed (on the tool's class, or on a class of its own); a value with no deed
// is a read.

import (
	"context"
	"fmt"
	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/held"
	"github.com/nina-ai-dev/nina-core/tasks"
)

// toolTie is one tool's place in the ontology.
type toolTie struct {
	Read  bool               // read or own: changes nothing of the world
	Reads string             // {read: CLASS}: a read of that class (what her tasks can read, told her voice: tasksCan)
	Host  bool               // host: her host's own (an installed package's readings and told), never a task's
	Deed  string             `yaml:"deed"`
	Class string             `yaml:"class"`
	By    string             `yaml:"by"`
	Deeds map[string]deedTie `yaml:"deeds"`
	// Reaches: the parts of a thing before them its deed can reach (core.Entry.Reach: mail, whatsapp); none said,
	// any (adhoc-to-rules T13).
	Reaches []string `yaml:"reaches"`
	// Kinds: as deedTie's, for a tool that is one verb; devices: the kinds of the plugin's devices its host declared
	// (nil: none, from an ontology.yaml)
	Kinds   map[string]deedTie `yaml:"-"`
	devices *devices
}

// reaches: whether the tool's deed can reach the part of a thing its reader said its address is ("" unknown: yes).
func (t toolTie) reaches(part string) bool {
	return part == "" || len(t.Reaches) == 0 || slices.Contains(t.Reaches, part)
}

// deedTie: a by-value's deed, on the tool's class or on a class of its own.
type deedTie struct {
	Deed  string `yaml:"deed"`
	Class string `yaml:"class"`
	// Kinds: a deed for each kind of the plugin's devices, where the verb is over several whose classes differ (a
	// port's Offer.Kinds: on a lamp begin lighting, on a dehumidifier begin dehumidifying); the called device's kind
	// says which (adapterport.go devices), never a guess. Deed and Class are then empty.
	Kinds map[string]deedTie `yaml:"-"`
}

func (d *deedTie) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		d.Deed = n.Value
		return nil
	}
	type plain deedTie
	if err := n.Decode((*plain)(d)); err != nil {
		return err
	}
	if d.Deed == "" {
		return fmt.Errorf("line %d: a deed, or {deed, class}", n.Line)
	}
	return nil
}

func (t *toolTie) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		if n.Value != "read" && n.Value != "own" && n.Value != "host" {
			return fmt.Errorf("line %d: %q (read, {read: CLASS}, own, host, or a deed on a class)", n.Line, n.Value)
		}
		t.Read, t.Host = n.Value != "host", n.Value == "host"
		return nil
	}
	if n.Kind == yaml.MappingNode && len(n.Content) == 2 && n.Content[0].Value == "read" { // {read: CLASS}
		if n.Content[1].Kind != yaml.ScalarNode || n.Content[1].Value == "" {
			return fmt.Errorf("line %d: {read: CLASS}", n.Line)
		}
		t.Read, t.Reads = true, n.Content[1].Value
		return nil
	}
	type plain toolTie
	if err := n.Decode((*plain)(t)); err != nil {
		return err
	}
	if t.Class == "" || (t.Deed == "") == (t.By == "" || len(t.Deeds) == 0) {
		return fmt.Errorf("line %d: a class with one deed, or with by and deeds", n.Line)
	}
	return nil
}

// meant: one deed a tool's call can be, on its class, and the value of its argument that says it ("": a tool that is
// one verb).
type meant struct{ deed, class, value string }

// meant: every deed a tool's calls can be. A verb over kinds of device (its port's Offer.Kinds) is each kind's deed,
// each said once, so her plans and her tasks' list know what it does on every kind it reaches, as her link's
// Offer.meanings does; which one a call is, the called device's kind says (deed).
func (t toolTie) meant() []meant {
	if t.Read || t.Host {
		return nil
	}
	var out []meant
	each := func(d deedTie, value string) {
		if d.Class == "" {
			d.Class = t.Class
		}
		ds := []deedTie{d}
		if len(d.Kinds) > 0 {
			ds = nil
			for _, k := range slices.Sorted(maps.Keys(d.Kinds)) {
				ds = append(ds, d.Kinds[k])
			}
		}
		for _, x := range ds {
			if m := (meant{x.Deed, x.Class, value}); x.Deed != "" && !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	if t.By == "" {
		each(deedTie{Deed: t.Deed, Class: t.Class, Kinds: t.Kinds}, "")
		return out
	}
	for _, v := range slices.Sorted(maps.Keys(t.Deeds)) {
		each(t.Deeds[v], v)
	}
	return out
}

// deed: the deed this call is, and its class ("" a read).
func (t toolTie) deed(args map[string]any) (string, string) {
	if t.Read {
		return "", ""
	}
	if t.Deed != "" || t.By == "" && len(t.Kinds) > 0 {
		d, _ := t.devices.kind(deedTie{Deed: t.Deed, Class: t.Class, Kinds: t.Kinds}, args)
		return d.Deed, d.Class
	}
	d := t.Deeds[fmt.Sprint(args[t.By])]
	if d.Class == "" {
		d.Class = t.Class
	}
	d, _ = t.devices.kind(d, args)
	return d.Deed, d.Class
}

// unknownKind: why a call is declined before anything is done: its verb is a deed for each kind of device, and the
// device it names has no kind declared that has one ("": none to decline; adapterport.go devices).
func (t toolTie) unknownKind(args map[string]any) string {
	d := deedTie{Deed: t.Deed, Class: t.Class, Kinds: t.Kinds}
	if t.By != "" {
		d = t.Deeds[fmt.Sprint(args[t.By])]
	}
	_, why := t.devices.kind(d, args)
	return why
}

// readAdapter reads a plugin folder's adapter → its tools' ties (adapterport.go: its port.rows, else its
// ontology.yaml; nil: none, or one that does not read: every tool hidden, and why).
func readAdapter(dir string) (map[string]toolTie, error) {
	a, err := adapterOf(dir)
	return a.ties, err
}

// parseAdapter: an ontology.yaml's tools' ties.
func parseAdapter(b []byte) (map[string]toolTie, error) {
	var a struct {
		Classes map[string]string  `yaml:"classes"`
		Tools   map[string]toolTie `yaml:"tools"`
	}
	if err := yaml.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("ontology.yaml: %v", err)
	}
	for name, t := range a.Tools { // a deed on a class of the plugin's own is asked of her rules as one on its parent
		t.Class = parentOf(a.Classes, t.Class)
		for v, d := range t.Deeds {
			d.Class = parentOf(a.Classes, d.Class)
			t.Deeds[v] = d
		}
		a.Tools[name] = t
	}
	return a.Tools, nil
}

// parentOf: a plugin's own class (its ontology.yaml's classes: {NAME: PARENT}: the kinds of its own devices her
// ontology has no word for, the user, 2026-12-12: "literally Home Assistant devices") as the class of hers it is
// under, which her rules know; a class of hers as it is. nina-narratives ontology/providers.py checks that each parent
// is hers and that no name of hers is taken again.
func parentOf(own map[string]string, class string) string {
	for i := 0; i < 8; i++ { // an own class under another own class, a few deep at most
		p, ok := own[class]
		if !ok {
			return class
		}
		class = p
	}
	return class
}

// Judge asks her rules about a deed a plugin's tool would do (core.JudgeDeed): done, to call with what became of it
// when admitted; or the refusal to give the task.
type Judge func(ctx context.Context, plugin, tool, deed, class string, said dialoguegate.Said) (done func(ok bool), refusal string)

// itNote: what a deed tool says of "it".
const itNote = "When the person's words named no one or nothing for it (\"share it with her\", \"invite him\") and something is " +
	"before them, write \"it\" in its place (an address, an id): her host fills it in, or says what to ask first; never look it up."

// tied gives a plugin's tools to her tasks by its adapter: the unnamed hidden, the deeds judged first.
// it: what a task's "it" is (core.ItFor; gesture.go fillIt); nil: never filled. confirm: her registry of held calls,
// which holds a call whose "it" is to be asked of first (gesture.go holdMeant); nil: refused with the question.
// Hold asks a deed her rules just doubted on her confirm card (core.HoldDoubted), carry its call on the person's yes.
type Hold func(ctx context.Context, plugin, tool, deed, class string, args map[string]any, carry func() metishome.Outcome) (string, bool)

// hold (optional, the last): a deed her rules doubt is asked on her card, the call answered pending; without it, the
// doubt is the refusal's words alone.
func tied(plugin, dir string, ts []tasks.Tool, judge Judge, it func(string) (core.Entry, string), confirm func(core.Held) string, logf func(string, ...any), hold ...Hold) []tasks.Tool {
	ties, err := readAdapter(dir)
	if err != nil && len(ts) > 0 {
		logf("plugin %s: %v: its %d tools are hidden from her tasks", plugin, err, len(ts))
		return nil
	}
	out := make([]tasks.Tool, 0, len(ts))
	for _, t := range ts {
		tie, ok := ties[t.Name]
		if !ok {
			logf("plugin %s: tool %s is not named in its ontology.yaml: hidden from her tasks", plugin, t.Name)
			continue
		}
		if tie.Host { // her host calls it (its rules' readings, what they did): a task never does
			continue
		}
		if !tie.Read && judge != nil {
			if it != nil { // her host fills "it" (gesture.go fillIt): the tool says so where the task reads it (Pascal,
				// 2026-12-13, case 12: a share to "her" with a contact before them looked "me" up in the contacts)
				t.Description = strings.TrimSpace(t.Description) + " " + itNote
			}
			call, name := t.Call, t.Name
			t.Call = func(ctx context.Context, args map[string]any) (string, string) {
				if why := tie.unknownKind(args); why != "" { // never a guess at what the device is
					return "refused", why
				}
				deed, class := tie.deed(args)
				if deed == "" {
					return call(ctx, args)
				}
				run := func(ctx context.Context, args map[string]any) (string, string) {
					done, refusal := judge(ctx, plugin, name, deed, class, saidOf(ctx, args))
					if refusal != "" {
						first := context.WithoutCancel(ctx)
						for _, h := range hold { // held for the person's yes: her card at the hold, the call made on it
							if text, asked := h(ctx, plugin, name, deed, class, args, func() metishome.Outcome {
								st, res := call(withDeed(first, heldDeed{plugin: plugin, tool: name, deed: deed, class: class, args: args}), args)
								return metishome.Outcome{Status: st, Text: res}
							}); asked {
								return "pending", text
							}
						}
						return "refused", refusal
					}
					// the deed rides on the call: a provider that asks the person to confirm it is answered by her
					// registry, which knows the deed (app/confirm.go)
					status, text := call(withDeed(ctx, heldDeed{plugin: plugin, tool: name, deed: deed, class: class, args: args}), args)
					done(status != "error" && status != "refused")
					return status, text
				}
				filled, ask, meant, onYes := fillItMeant(it, deed, args) // the person's words named no thing: what is before them
				if ask != "" && onYes != nil && confirm != nil {         // before them a while ago: held for the person's yes
					first := context.WithoutCancel(ctx)
					return holdMeant(confirm, plugin, name, deed, class, fmt.Sprintf("%s for %s", strings.ReplaceAll(name, "_", " "),
						meant.Name), ask, onYes, func(a map[string]any) (string, string) { return run(first, a) })
				}
				if ask != "" {
					return "refused", ask
				}
				return run(ctx, filled)
			}
		}
		t.Bound = tie.Read || judge != nil // it reads, or her rules are asked with the turn's force
		out = append(out, t)
	}
	return out
}

// tiedBuiltins: a builtin plugin's tools (the app's own, in Backends.Tools) tied by the ontology.yaml in its folder
// (Backends.Builtins), as a plugin's are: the tools its adapter names, judged; the others, not its, as they are. A
// builtin with no adapter keeps its tools as they are, and her log says so (the app carries it: hiding them would
// leave the device's own actions unreachable).
func tiedBuiltins(ts []tasks.Tool, builtins map[string]string, judge Judge, logf func(string, ...any), hold ...Hold) []tasks.Tool {
	out := ts
	for plugin, dir := range builtins {
		ties, err := readAdapter(dir)
		if err != nil {
			logf("builtin %s: %v: its tools as they are", plugin, err)
			continue
		}
		var mine, rest []tasks.Tool
		for _, t := range out {
			if _, ok := ties[t.Name]; ok {
				mine = append(mine, t)
			} else {
				rest = append(rest, t)
			}
		}
		out = append(rest, tied(plugin, dir, mine, judge, nil, nil, logf, hold...)...)
	}
	return out
}

// hostSettings: a plugin's settings for her host over its tools' fields (watch, stock, coming): its host.yaml, as a
// package's are, once its adapter is a port (s-bc9a6dee O4, Q4); its ontology.yaml while that stands.
func hostSettings(dir string) (file string, b []byte, err error) {
	for _, file = range []string{"host.yaml", "ontology.yaml"} {
		if b, err = os.ReadFile(filepath.Join(dir, file)); err == nil {
			return file, b, nil
		}
	}
	return file, nil, err
}

// holdsOf: what her plugins let her hold (each adapter's watch: section, by provider/class; held/): a section that
// does not read, or an entry not whole, is left out and said why.
//
//	watch:
//	  journey: {hold: "…", read: travel_journeys, time: at, before: [60, 30, 10], again: held.changes,
//	            until: held.arrives, yes_when: held.disrupted, words: held.disruption, who: source,
//	            variable: disrupted, edge: "ahead(disruption, outside)", going: leg}
func holdsOf(ps []Plugin, disabled map[string]bool, logf func(string, ...any)) map[string]held.Spec {
	out := map[string]held.Spec{}
	for _, p := range ps {
		if disabled[p.Name] {
			continue
		}
		file, b, err := hostSettings(expand(p.Path))
		if err != nil {
			continue
		}
		var a struct {
			Watch map[string]held.Spec `yaml:"watch"`
		}
		if err := yaml.Unmarshal(b, &a); err != nil {
			logf("plugin %s: %s watch: %v: nothing of it held", p.Name, file, err)
			continue
		}
		for class, s := range a.Watch {
			s.Provider, s.Class = p.Name, class
			if err := s.Check(); err != nil {
				logf("plugin %s: %s %v: not held", p.Name, file, err)
				continue
			}
			out[p.Name+"/"+class] = s
		}
	}
	return out
}

// stocksOf: the supplies her plugins read the stock of (each adapter's stock: section; core/stock.go), those switched
// off left out. An entry not whole is left out and said why (logf; nil: quietly).
//
//	stock:
//	  food: {read: kitchen_stock, short: short}
func stocksOf(ps []Plugin, off func(string) bool, logf func(string, ...any)) []core.StockSpec {
	var out []core.StockSpec
	for _, p := range ps {
		if off(p.Name) {
			continue
		}
		file, b, err := hostSettings(expand(p.Path))
		if err != nil {
			continue
		}
		var a struct {
			Stock map[string]struct {
				Read  string `yaml:"read"`
				Short string `yaml:"short"`
			} `yaml:"stock"`
		}
		if err := yaml.Unmarshal(b, &a); err != nil {
			if logf != nil {
				logf("plugin %s: %s stock: %v: no stock read", p.Name, file, err)
			}
			continue
		}
		classes := make([]string, 0, len(a.Stock))
		for c := range a.Stock {
			classes = append(classes, c)
		}
		sort.Strings(classes)
		for _, c := range classes {
			s := a.Stock[c]
			if s.Read == "" || s.Short == "" {
				if logf != nil {
					logf("plugin %s: %s stock: %s needs read and short: not read", p.Name, file, c)
				}
				continue
			}
			out = append(out, core.StockSpec{Provider: p.Name, Class: c, Read: s.Read, Short: s.Short})
		}
	}
	return out
}

// comingsOf: what her plugins say is planned (each adapter's coming: section; core/coming.go), those switched off left
// out. An entry not whole is left out and said why (logf; nil: quietly).
//
//	coming:
//	  cooking: {read: kitchen_week, list: meals, day: date, title: title, args: {from: $today, days: 1}}
func comingsOf(ps []Plugin, off func(string) bool, logf func(string, ...any)) []core.ComingSpec {
	var out []core.ComingSpec
	for _, p := range ps {
		if off(p.Name) {
			continue
		}
		file, b, err := hostSettings(expand(p.Path))
		if err != nil {
			continue
		}
		var a struct {
			Coming map[string]struct {
				Read  string         `yaml:"read"`
				List  string         `yaml:"list"`
				Day   string         `yaml:"day"`
				Title string         `yaml:"title"`
				Args  map[string]any `yaml:"args"`
			} `yaml:"coming"`
		}
		if err := yaml.Unmarshal(b, &a); err != nil {
			if logf != nil {
				logf("plugin %s: %s coming: %v: no plan read", p.Name, file, err)
			}
			continue
		}
		classes := make([]string, 0, len(a.Coming))
		for c := range a.Coming {
			classes = append(classes, c)
		}
		sort.Strings(classes)
		for _, c := range classes {
			s := a.Coming[c]
			if s.Read == "" || s.List == "" || s.Day == "" {
				if logf != nil {
					logf("plugin %s: %s coming: %s needs read, list and day: not read", p.Name, file, c)
				}
				continue
			}
			out = append(out, core.ComingSpec{Provider: p.Name, Class: c, Read: s.Read, List: s.List, Day: s.Day, Title: s.Title, Args: s.Args})
		}
	}
	return out
}

// stepTools: the deeds her plugins' tools are, by their adapters ("deed class" → "tool (plugin)"; a tool whose
// argument says which deed: "tool (plugin, action on)"), for her planner's steps (core/plan_steps.go). A plugin
// switched off, or with no adapter, gives none.
func stepTools(ps []Plugin, disabled map[string]bool, builtins map[string]string) map[string][]string {
	out := map[string][]string{}
	add := func(plugin, dir string) {
		ties, err := readAdapter(dir)
		if err != nil {
			return
		}
		for tool, t := range ties {
			for _, m := range t.meant() {
				step := tool + " (" + plugin + ")"
				if m.value != "" {
					step = fmt.Sprintf("%s (%s, %s %s)", tool, plugin, t.By, m.value)
				}
				out[m.deed+" "+m.class] = append(out[m.deed+" "+m.class], step)
			}
		}
	}
	for _, p := range ps {
		if !disabled[p.Name] {
			add(p.Name, expand(p.Path))
		}
	}
	for plugin, dir := range builtins {
		add(plugin, dir)
	}
	for _, tools := range out { // the same each time: a deed's tools in their names' order, not the maps'
		sort.Strings(tools)
	}
	return out
}

// tasksCan: what her tasks can read and do through her plugins, a line a class, in the ontology's words (nina-controller,
// 2026-12-10: her voice did not know a plugin's reads were her tasks', and answered from the web). From each plugin's
// adapter: "read" when a read names the class ({read: CLASS}), and its deeds by their deed names; a plugin whose reads
// name no class: its provides: classes as read. A plugin stopped (disabled) says nothing. Sorted by class; read first.
//
//	document: read, add, revise
//	feed: read, add, remove
func tasksCan(ps []Plugin, disabled map[string]bool) []string {
	can := map[string]map[string]bool{}
	var through []string // each plugin's own line (its manifest's line:): the services by the names the person uses
	put := func(class, verb string) {
		if class == "" || verb == "" {
			return
		}
		if can[class] == nil {
			can[class] = map[string]bool{}
		}
		can[class][verb] = true
	}
	for _, p := range ps {
		if disabled[p.Name] || p.Path == "" {
			continue
		}
		dir := expand(p.Path)
		ties, err := readAdapter(dir)
		if err != nil {
			continue
		}
		bare, named := false, false
		for _, t := range ties {
			switch {
			case t.Host:
			case t.Reads != "":
				named = true
				put(t.Reads, "read")
			case t.Read:
				bare = true
			default:
				for _, m := range t.meant() {
					put(m.class, m.deed)
				}
			}
		}
		if bare && !named {
			for _, classes := range providesOf(dir) {
				for _, c := range classes {
					put(c, "read")
				}
			}
		}
		if l := manifestLine(dir); l != "" && len(ties) > 0 {
			through = append(through, l)
		}
	}
	classes := make([]string, 0, len(can))
	for c := range can {
		classes = append(classes, c)
	}
	sort.Strings(classes)
	out := make([]string, 0, len(classes))
	for _, c := range classes {
		var verbs []string
		for v := range can[c] {
			if v != "read" {
				verbs = append(verbs, v)
			}
		}
		sort.Strings(verbs)
		if can[c]["read"] {
			verbs = append([]string{"read"}, verbs...)
		}
		out = append(out, c+": "+strings.Join(verbs, ", "))
	}
	if len(out) > 0 && len(through) > 0 {
		sort.Strings(through)
		out = append(out, "through "+strings.Join(through, " | "))
	}
	return out
}

// manifestLine: a plugin's own one line (plugin.yaml's line:), "" without one.
func manifestLine(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return ""
	}
	var m struct {
		Line string `yaml:"line"`
	}
	if yaml.Unmarshal(b, &m) != nil {
		return ""
	}
	return strings.TrimSpace(m.Line)
}

// providesOf: an adapter's provides (its skills and the classes each is provided for): adapterport.go.
func providesOf(dir string) map[string][]string {
	a, _ := adapterOf(dir)
	return a.provides
}

// askedAs: a class of hers in the person's own words for it, where theirs are not the ontology's (the user,
// 2026-12-13: "what is the news today" went to web_search, whose words claim news, while her tasks read the feeds the
// person follows; asked to follow a feed, she said she had no way to).
var askedAs = map[string]string{
	"feed": `the news ("what's the news": the newest stories of the news sites and blogs the person follows), and following or unfollowing one`,
}

// feedFollowing: a feed's words when her voice reads the news itself (her news tool, skills.go): only following and
// unfollowing a feed are her tasks'.
const feedFollowing = `following or unfollowing one of the news sites or blogs the person follows (the news itself is your news tool's, never a task's)`

// askedWords: the person's words for the classes her tasks can read (a tasksCan line "CLASS: read, …"), where askedAs
// has them.
func askedWords(can []string) []string { return askedWordsOf(can, false) }

// askedWordsOf: askedWords, with her news tool or without it.
func askedWordsOf(can []string, news bool) []string {
	var out []string
	for _, l := range can {
		c, verbs, ok := strings.Cut(l, ": ")
		w := askedAs[c]
		if news && c == "feed" {
			w = feedFollowing
		}
		if ok && w != "" && strings.HasPrefix(verbs, "read") {
			out = append(out, w)
		}
	}
	return out
}

// newsToTasks: web_search's words with the person's own news left to her news tool when she has it (skills.go), else
// to her tasks when they read the feeds the person follows (web_search's own words claim news and current events);
// the other tools as they are.
func newsToTasks(reads []tasks.Tool, can []string) []tasks.Tool {
	if hasNews(reads) {
		out := make([]tasks.Tool, len(reads))
		copy(out, reads)
		for i, t := range out {
			if t.Name == "web_search" {
				out[i].Description = t.Description + " The person's own news (\"what's the news\", the sites and blogs they " +
					"follow) is your news tool's first: search the web for news only for what their feeds do not cover, and " +
					"never when the news tool says no feed is followed."
			}
		}
		return out
	}
	follows := false
	for _, l := range can {
		if c, verbs, _ := strings.Cut(l, ": "); c == "feed" && strings.HasPrefix(verbs, "read") {
			follows = true
		}
	}
	if !follows {
		return reads
	}
	out := make([]tasks.Tool, len(reads))
	copy(out, reads)
	for i, t := range out {
		if t.Name == "web_search" {
			out[i].Description = t.Description + " The person's own news (\"what's the news\", the sites and blogs they " +
				"follow) is your tasks' first (delegate): search the web for news only for what their feeds do not cover."
		}
	}
	return out
}

// delegateWords: delegate's description, with what her tasks can read and do (tasksCan) when any.
func delegateWords(can []string) string { return delegateWordsOf(can, false) }

// delegateWordsOf: delegateWords, with her news tool or without it.
func delegateWordsOf(can []string, news bool) string {
	return "Hand an open-ended goal to your task runner: something that takes several steps, " +
		"checking things or doing them in order, or remembering what was said before. It answers at once; " +
		"the result comes later as a note. Not for a single command a home tool does by itself." + tasksCanWordsOf(can, news)
}

// tasksCanWords: what her tasks can read and do (tasksCan), for the words of the tool that hands them a goal
// (delegate, or the escalate card where it takes delegate's place: Pascal, 2026-12-13, her voice hands goals over
// with home_escalate, whose words had none of it); "" when they can do nothing of her plugins'.
func tasksCanWords(can []string) string { return tasksCanWordsOf(can, false) }

// tasksCanWordsOf: tasksCanWords, with her news tool or without it.
func tasksCanWordsOf(can []string, news bool) string {
	d := ""
	if len(can) > 0 {
		d += " Her tasks can also read and do what your own tools cannot, by kind of thing (ask a task, as a question " +
			"when it is one): " + strings.Join(can, "; ") + ". A single question about the person's own things there " +
			"(their documents, calendar, tasks, records) is a task too: hand it over, never search the web for it, " +
			"never say you cannot see them."
		if asked := askedWordsOf(can, news); len(asked) > 0 {
			d += " In the person's words: " + strings.Join(asked, "; ") + ": a task too, handed over first, never " +
				"searched on the web first, never said to be beyond you."
		}
	}
	return d
}

// saidOf: the force of the turn behind a call: the gate's on a task's call (its args; a task's step carries no
// quote), else the voice's (its ctx, with where its reading comes from); "" a request.
func saidOf(ctx context.Context, args map[string]any) dialoguegate.Said {
	if f, _ := args["force"].(string); f != "" {
		return dialoguegate.Said{Force: f}
	}
	return dialoguegate.SaidOf(ctx)
}
