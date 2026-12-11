package core

// The loop (nina-narratives ontology/LOOP.md): her ontology between what is said and what her domains do.
//
//	lift    what a person says of the world, or wants of it, becomes a statement of her ontology (ConsiderTool):
//	        a quality at a level, an end, an occurrence going on or coming. Not a deed: nothing is asked of a device.
//	stand   what was lifted stands for a while in her semantic world and is a reading at every later question
//	        (loopWorld): this is the loop's memory, and what makes it a recursion. Her director forgets each beat.
//	spread  her director answers across its units with all of it: the cause, what is carried in, what clashes, what
//	        is coming, and the deed that would help (her own idea).
//	lower   the deed on its class is routed by her ontology's offers to the one tool that carries it out (loopRoute):
//	        the model is told the tool, it does not choose the domain.
//	render  the answer goes back in words with its reasons: as the tool's result when she was asked, as a note of her
//	        own when the world changed (loopOffer), and as one context line of what stands (loopShow).
//
// Her own ideas are offered and never carried out here: a person's yes is a request like any other, judged by the
// gate. What is lifted can only add what is so; it cannot say who asks, who consented, or that anything is allowed.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"gopkg.in/yaml.v3"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/view"
)

// How long what was lifted stands, in seconds: a person's word about a level, what they say is going on, what is
// foretold, an end they want; and how long before the same idea of hers is offered again, or an alert said again.
const (
	levelStands  = 30 * 60.0
	goingStands  = 2 * 3600.0
	comingStands = 12 * 3600.0
	endStands    = 2 * 3600.0
	ideaAgain    = 2 * 3600.0
	alertAgain   = 10 * 60.0
	holdStands   = 30 * 60.0
)

type loopIdea struct {
	at    float64 // when it was offered
	open  bool    // offered, and not asked for since
	words string
}

type loopRoute struct {
	plugin, verb, deed, class string
	def                       bool
}

type loopState struct {
	mu      sync.Mutex
	lifting int                  // she is considering: what the link would say comes back in the conclusions instead
	stands  map[string]float64   // a reading lifted from what was said → until when it stands
	ends    map[string]float64   // "quality,level": wanted so here → until when
	ideas   map[string]*loopIdea // "deed,class": her own idea
	holds   map[string]float64   // what her rules concluded, in words → until when it is shown
	alerts  map[string]float64   // an alert's words → when it was said
	kept    []string             // her offers kept while nobody was there, or quiet was asked
	routes  []loopRoute          // which tool carries which deed on which class out
	going   map[string]string    // what goes on, and where: what her director holds as begun and what a member's own level says, as last read (nil: not read yet)
	occurs  []occRow             // a member's level that means an occurrence goes on (provides.yaml, occurrences:)
	asks    map[string]float64   // "why(Q,L)": a question her rules could not answer → until when it is asked again
	advice  []adviceRow          // the members' rules that advise a deed (the ontology's provides.yaml, advice:)
	shown   string               // the context line as last given
	vocab   *loopVocab
}

// loopVocab is what can be lifted, read from her ontology's own source: nothing here names a quality or a class.
type loopVocab struct {
	quality, level, sphere, occ map[string]bool
	qs, ls, ss, os              []string
}

var (
	isaRe  = regexp.MustCompile(`is_a\((\w+), *(\w+)\)`)
	atomIn = regexp.MustCompile(`^(\w+)\(([^()]*)\)$`)
)

func readVocab(ontology string) *loopVocab {
	if ontology == "" {
		return nil
	}
	read := func(unit string) string {
		b, _ := os.ReadFile(filepath.Join(ontology, unit, "facts.llp"))
		return string(b)
	}
	q := read("qualities")
	typeOf := func(name string) []string {
		m := regexp.MustCompile(`(?m)^type ` + name + ` \{([^}]*)\}`).FindStringSubmatch(q)
		if m == nil {
			return nil
		}
		return strings.Fields(m[1])
	}
	v := &loopVocab{qs: typeOf("quality"), ls: typeOf("level"), ss: typeOf("sphere")}
	if len(v.qs) == 0 || len(v.ls) == 0 || len(v.ss) == 0 {
		return nil
	}
	above := map[string]string{}
	for _, m := range isaRe.FindAllStringSubmatch(read("classes"), -1) {
		if _, ok := above[m[1]]; !ok {
			above[m[1]] = m[2]
		}
	}
	for c := range above {
		for x, n := above[c], 0; x != "" && n < 64; x, n = above[x], n+1 {
			if x == "occurrence" {
				v.os = append(v.os, c)
				break
			}
		}
	}
	sort.Strings(v.os)
	set := func(xs []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range xs {
			m[x] = true
		}
		return m
	}
	v.quality, v.level, v.sphere, v.occ = set(v.qs), set(v.ls), set(v.ss), set(v.os)
	return v
}

func atomOf(a string) (name string, args []string) {
	m := atomIn.FindStringSubmatch(strings.TrimSpace(a))
	if m == nil {
		return strings.TrimSpace(a), nil
	}
	for _, x := range strings.Split(m[2], ",") {
		args = append(args, strings.TrimSpace(x))
	}
	return m[1], args
}

func plainWord(s string) string { return strings.ReplaceAll(s, "_", " ") }

func whereWord(s string) string {
	switch s {
	case "here":
		return "here"
	case "beside":
		return "in the next room"
	}
	return plainWord(s)
}

// knows: the image's rules know the atom's name. An atom they do not know is never put to her director: it would
// fail the whole question (a reading of a newer host before an older ontology).
func (k *Core) knows(atom string) bool {
	g := k.gate
	if g == nil {
		return false
	}
	n, _, _ := strings.Cut(atom, "(")
	return g.L.T.Preds[n]
}

func (k *Core) knownOnly(atoms []string) []string {
	out := atoms[:0:0]
	for _, a := range atoms {
		if k.knows(a) {
			out = append(out, a)
		}
	}
	return out
}

// loopRoutes: who carries what out, from the offers her gate was made with (once, before anything is asked).
func (k *Core) loopRoutes(g *ontolink.Gate) {
	var rs []loopRoute
	for name, p := range g.L.Plugins {
		if p == nil || p.Bridge == nil {
			continue
		}
		for verb, o := range p.Bridge.Offers {
			if o.Hers != nil && !*o.Hers {
				continue
			}
			rs = append(rs, loopRoute{name, verb, o.Deed, o.Class, o.Default})
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].plugin+" "+rs[i].verb < rs[j].plugin+" "+rs[j].verb })
	k.loop.mu.Lock()
	k.loop.routes = rs
	k.loop.advice, k.loop.occurs = readLoopTables(ontologyOf(k.Cfg))
	k.loop.mu.Unlock()
}

// loopOffers: a plugin's tool known as a deed on a class (JudgeDeed) is a way to carry that deed out too.
func (k *Core) loopOffers(plugin, tool, deed, class string) {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	for _, r := range k.loop.routes {
		if r.plugin == "tool:"+plugin && r.verb == tool {
			return
		}
	}
	k.loop.routes = append(k.loop.routes, loopRoute{"tool:" + plugin, tool, deed, class, false})
}

// loopRoute → how the deed on the class is carried out, in words for the model ("" nobody offers it). The class
// itself before a class above it, before one below it; a verb marked as the default before another.
func (k *Core) loopRoute(deed, class string) string {
	k.loop.mu.Lock()
	rs := slices.Clone(k.loop.routes)
	k.loop.mu.Unlock()
	best, score := -1, 0
	var ties []string // other verbs as good as the best: the deed alone does not say which (set, on the airing)
	for i, r := range rs {
		if r.deed != deed {
			continue
		}
		s := 0
		switch {
		case r.class == class:
			s = 6
		case k.within(class, r.class):
			s = 4
		case k.within(r.class, class):
			s = 2
		}
		if s > 0 && r.def {
			s++
		}
		switch {
		case s == 0:
		case s > score:
			best, score, ties = i, s, nil
		case s == score && rs[best].plugin == r.plugin:
			ties = append(ties, r.verb)
		}
	}
	if best < 0 {
		return ""
	}
	if len(ties) > 0 && !strings.HasPrefix(rs[best].plugin, "tool:") { // as her link has it: ambiguous, and none is picked for her
		return fmt.Sprintf("it is one of the intents of the tool home_%s (%s): which one is the person's to say",
			rs[best].plugin, strings.Join(append([]string{rs[best].verb}, ties...), ", "))
	}
	r := rs[best]
	if p, ok := strings.CutPrefix(r.plugin, "tool:"); ok {
		return fmt.Sprintf("your tasks do it (delegate) with %s's tool %s", p, r.verb)
	}
	return fmt.Sprintf("it is done by the tool home_%s with intent %s", r.plugin, r.verb)
}

// loopWorld: the world's readings with what was said laid over them. A person's word about a level stands in the place
// of a sensor's fair or unknown one for the same quality and sphere (lift refuses a word against a read high or low);
// what they said is going on or coming is a reading too.
func (k *Core) loopWorld(world []string) []string {
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	var said []string
	for a, until := range k.loop.stands {
		if until > now {
			said = append(said, a)
		}
	}
	// what her director holds as begun goes on here: the reading her influence rules ask for (at), which no rule of
	// hers makes of going and nobody gave her before (so no cause, clash or objection could be found in a home)
	for c, where := range k.loop.going {
		if a := "at(" + c + "," + where + ")"; !slices.Contains(said, a) {
			said = append(said, a)
		}
	}
	k.loop.mu.Unlock()
	if len(said) == 0 {
		return world
	}
	sort.Strings(said)
	// a level said and a level read for one quality and sphere: the read one stands when it is high or low (what is
	// said never takes a read trouble away, also one read after it was said); else the said one
	read := map[string]string{}
	for _, a := range world {
		if n, x := atomOf(a); n == "level_is" && len(x) == 3 {
			read[x[0]+","+x[1]] = x[2]
		}
	}
	over := map[string]bool{}
	kept := said[:0:0]
	for _, a := range said {
		if n, x := atomOf(a); n == "level_is" && len(x) == 3 {
			if r := read[x[0]+","+x[1]]; r != "" && r != "fair" && r != x[2] {
				continue
			}
			over["level_is("+x[0]+","+x[1]+","] = true
		}
		kept = append(kept, a)
	}
	out := world[:0:0]
	for _, a := range world {
		drop := slices.Contains(kept, a)
		for p := range over {
			drop = drop || strings.HasPrefix(a, p)
		}
		if !drop {
			out = append(out, a)
		}
	}
	return append(out, kept...)
}

// loopGoingRead: what her director holds as begun, read between beats (her world's readings are asked for inside a
// question, where the home cannot be read). An occurrence newly going on beside another is an edge for her rules
// (joined): what they conclude of the two together is hers to offer.
func (k *Core) loopGoingRead() {
	g := k.gate
	if k.Home == nil || g == nil {
		return
	}
	now := k.loopOccurring() // by the members' own levels (a unit that runs)
	for _, a := range k.Home.DirectorHolds() {
		if n, x := atomOf(a); n == "going" && len(x) == 1 {
			now[x[0]] = "here"
		}
	}
	k.loop.mu.Lock()
	was := k.loop.going
	k.loop.going = now
	k.loop.mu.Unlock()
	if was == nil {
		return // the first look: what was going on before she started has not just begun
	}
	var fresh []string
	for c := range now {
		if _, ok := was[c]; !ok {
			fresh = append(fresh, c)
		}
	}
	if len(fresh) == 0 {
		return
	}
	sort.Strings(fresh)
	var atoms []string
	for d, where := range k.loopGoing() {
		for _, c := range fresh {
			if d != c && !slices.Contains(fresh, d) {
				atoms = append(atoms, fmt.Sprintf("joined(%s,%s,%s)", c, d, where))
			}
		}
	}
	if atoms = k.knownOnly(atoms); len(atoms) == 0 {
		return
	}
	sort.Strings(atoms)
	go func() {
		out, err := k.loopConsider(g, atoms...)
		d := map[string]any{"began": fresh, "asked": atoms, "concluded": out}
		if err != nil {
			d["error"] = err.Error()
		}
		k.loopLog("joined", d)
		if err == nil && out != nil {
			k.loopConcluded(plainWord(strings.Join(fresh, ", "))+" began", atoms, out, true)
		}
	}()
}

// loopLevel: the quality's level in the sphere as her rules are given it ("" not known).
func (k *Core) loopLevel(q, s string) string {
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	for a, until := range k.loop.stands {
		if n, args := atomOf(a); until > now && n == "level_is" && len(args) == 3 && args[0] == q && args[1] == s {
			k.loop.mu.Unlock()
			return args[2]
		}
	}
	k.loop.mu.Unlock()
	return k.levels()[q+","+s]
}

func (k *Core) loopStand(atom string, long float64) {
	k.loop.mu.Lock()
	if k.loop.stands == nil {
		k.loop.stands = map[string]float64{}
	}
	k.loop.stands[atom] = k.Cfg.Now() + long
	k.loop.mu.Unlock()
}

// loopSave: what stands, to her log: her semantic world is rebuilt from the log, and so is this part of it
// (loopRestore), so what a person said an hour ago still stands after a restart.
func (k *Core) loopSave() {
	k.loop.mu.Lock()
	d := map[string]any{"stands": maps.Clone(k.loop.stands), "ends": maps.Clone(k.loop.ends)}
	k.loop.mu.Unlock()
	k.loopLog("stands", d)
}

func (k *Core) loopRestore() {
	if k.Log == nil {
		return
	}
	var last struct{ Stands, Ends map[string]float64 }
	_ = k.Log.Read(context.Background(), max(0, k.Log.Last()-20000), func(e nlog.Event) error {
		if e.Kind == "stands" {
			var d struct{ Stands, Ends map[string]float64 }
			if json.Unmarshal(e.Data, &d) == nil {
				last = d
			}
		}
		return nil
	}, "ontology")
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	if k.loop.stands == nil {
		k.loop.stands = map[string]float64{}
	}
	if k.loop.ends == nil {
		k.loop.ends = map[string]float64{}
	}
	for a, until := range last.Stands {
		if until > now {
			k.loop.stands[a] = until
		}
	}
	for e, until := range last.Ends {
		if until > now {
			k.loop.ends[e] = until
		}
	}
}

// loopUnstand: what stands with that beginning stands no longer.
func (k *Core) loopUnstand(prefix string) {
	k.loop.mu.Lock()
	for a := range k.loop.stands {
		if strings.HasPrefix(a, prefix) {
			delete(k.loop.stands, a)
		}
	}
	k.loop.mu.Unlock()
}

// loopEnd: the level wanted here for the quality ("" none stands).
func (k *Core) loopEnd(q string) string {
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	for e, until := range k.loop.ends {
		if x, l, _ := strings.Cut(e, ","); x == q && until > now {
			return l
		}
	}
	return ""
}

// loopGoing: what goes on, and where: what her director holds as begun (here), and what was said to be going on.
func (k *Core) loopGoing() map[string]string {
	out := map[string]string{}
	if k.Home != nil {
		for _, a := range k.Home.DirectorHolds() {
			if n, args := atomOf(a); n == "going" && len(args) == 1 {
				out[args[0]] = "here"
			}
		}
	}
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	for c, where := range k.loop.going {
		out[c] = where
	}
	for a, until := range k.loop.stands {
		if n, args := atomOf(a); until > now && n == "at" && len(args) == 2 {
			out[args[0]] = args[1]
		}
	}
	k.loop.mu.Unlock()
	return out
}

// adviceRow: a member's rule that advises a deed, and the verb of the member's that carries it out.
type adviceRow struct {
	Member string `yaml:"member"`
	Rule   string `yaml:"rule"`
	Deed   string `yaml:"deed"`
	Class  string `yaml:"class"`
	Verb   string `yaml:"verb"`
}

// occRow: a member's level atom that, while it holds, means an occurrence goes on in a sphere.
type occRow struct {
	Class  string `yaml:"class"`
	Sphere string `yaml:"sphere"`
	Reads  struct {
		Member string            `yaml:"member"`
		Holds  map[string]string `yaml:"holds"` // the member's level pred → its name that means it goes on (power: on)
	} `yaml:"reads"`
}

func readLoopTables(ontology string) (advice []adviceRow, occurs []occRow) {
	if ontology == "" {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(ontology, "provides.yaml"))
	if err != nil {
		return nil, nil
	}
	var t struct {
		Advice      []adviceRow `yaml:"advice"`
		Occurrences []occRow    `yaml:"occurrences"`
	}
	if yaml.Unmarshal(b, &t) != nil {
		return nil, nil
	}
	return t.Advice, t.Occurrences
}

// loopOccurring: what goes on by the members' own levels, class → sphere.
func (k *Core) loopOccurring() map[string]string {
	out := map[string]string{}
	k.loop.mu.Lock()
	rows := k.loop.occurs
	k.loop.mu.Unlock()
	if k.World == nil || len(rows) == 0 {
		return out
	}
	h := k.World.Home
	h.W.Lock()
	defer h.W.Unlock()
	for _, r := range rows {
		if r.Class == "" || r.Sphere == "" {
			continue
		}
		atoms := h.B.LevelAtoms(r.Reads.Member)
		for pred, name := range r.Reads.Holds {
			for a, ok := range atoms {
				if ok && (strings.HasPrefix(a, pred+"("+name+",") || a == pred+"("+name+")") {
					out[r.Class] = r.Sphere
				}
			}
		}
	}
	return out
}

// loopReached: the level a person wanted here is read now: the end stands no longer, and her context says so.
func (k *Core) loopReached(q, l string) {
	k.loop.mu.Lock()
	delete(k.loop.ends, q+","+l)
	if k.loop.holds == nil {
		k.loop.holds = map[string]float64{}
	}
	k.loop.holds[fmt.Sprintf("the %s is %s here now, as it was wanted", plainWord(q), l)] = k.Cfg.Now() + holdStands
	k.loop.mu.Unlock()
	k.loopSave()
	k.loopLog("reached", map[string]any{"quality": q, "level": l})
	k.loopShow()
}

// loopAdvice: a domain's own advice is an idea of hers. The rule that fired is one her ontology's table names: her
// director is told idea(D,K) and her agency says what becomes of it (hers to offer, a person's to decide, nothing);
// she offers it once, in the domain's own sentence, with the verb that does it. → taken: the domain does not say it
// itself (when her director cannot be asked it does, as before: nothing is lost).
func (k *Core) loopAdvice(r metishome.Reasoning, rule string) bool {
	g := k.gate
	base, _, _ := strings.Cut(rule, "[")
	k.loop.mu.Lock()
	var row *adviceRow
	for i := range k.loop.advice {
		if a := &k.loop.advice[i]; a.Member == r.Domain && a.Rule == base {
			row = a
		}
	}
	k.loop.mu.Unlock()
	if g == nil || row == nil || base == "" || !k.knows("idea") {
		return false
	}
	text := firstNonEmpty(r.Text, r.Line)
	go func() {
		atom := fmt.Sprintf("idea(%s,%s)", row.Deed, row.Class)
		out, err := k.loopConsider(g, atom)
		kind := ""
		for _, a := range out {
			if n, x := atomOf(a); (n == "propose" || n == "suggest") && len(x) == 2 && x[0] == row.Deed && x[1] == row.Class && kind != "suggest" {
				kind = n
			}
		}
		how := "left by her rules"
		switch {
		case err != nil || out == nil:
			how = "the domain's own word"
			if k.View != nil {
				k.View.Deliver(view.Line{Source: view.Rules, Domain: r.Domain, Kind: r.Kind, Text: r.Line})
			}
		case kind != "":
			words := fmt.Sprintf("%q. It is %s; on the person's yes, it is done by the tool home_%s with intent %s", text,
				map[bool]string{true: "for a person to decide", false: "easily taken back"}[kind == "suggest"], row.Member, row.Verb)
			how = k.loopOffer(r.Domain+":"+rule, words, "the "+r.Domain+"'s advice")
		}
		d := map[string]any{"member": r.Domain, "rule": rule, "asked": atom, "concluded": out, "how": how}
		if err != nil {
			d["error"] = err.Error()
		}
		k.loopLog("advice", d)
	}()
	return true
}

// loopAsks: the atoms, and with them every question her rules could not answer while its level still stands: what is
// newly said or read may be its answer. This closes the loop: their question, the model's search, a statement, the
// question again.
func (k *Core) loopAsks(atoms []string) []string {
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	var again []string
	for a, until := range k.loop.asks {
		if until <= now {
			delete(k.loop.asks, a)
		} else if !slices.Contains(atoms, a) {
			again = append(again, a)
		}
	}
	k.loop.mu.Unlock()
	sort.Strings(again)
	for _, a := range again {
		if _, x := atomOf(a); len(x) == 2 && k.loopLevel(x[0], "here") == x[1] {
			atoms = append(atoms, a)
		}
	}
	return atoms
}

// loopConsider: her director told and asked, with nothing of hers carried out and nothing said by the link: what it
// concludes is the caller's to render (loopConcluded).
func (k *Core) loopConsider(g *ontolink.Gate, atoms ...string) ([]string, error) {
	k.loop.mu.Lock()
	k.loop.lifting++
	k.loop.mu.Unlock()
	defer func() {
		k.loop.mu.Lock()
		k.loop.lifting--
		k.loop.mu.Unlock()
	}()
	return k.considerHeld(g, atoms...)
}

// ConsiderTool is the lift: her voice's and her tasks' way to tell her rules what is so, what is wanted, what goes on
// and what is coming, and to hear what they make of it across everything. No tool without an ontology to read.
func (k *Core) ConsiderTool() (tasks.Tool, bool) {
	v := readVocab(ontologyOf(k.Cfg))
	if v == nil {
		return tasks.Tool{}, false
	}
	k.loop.mu.Lock()
	k.loop.vocab = v
	k.loop.mu.Unlock()
	k.loopRestore()
	enum := func(xs []string, d string) map[string]any {
		e := make([]any, len(xs))
		for i, x := range xs {
			e[i] = x
		}
		return map[string]any{"type": "string", "enum": e, "description": d}
	}
	return tasks.Tool{Name: "consider", Domain: "ontology",
		Description: "Your home's own reasoning across everything it knows: the rooms, outside, what is going on, what " +
			"is planned. Call it BEFORE choosing a device whenever a person says how things are or how they want them, " +
			"or what is going on or coming, without naming a deed: \"it's stuffy\", \"it is cold in here\", \"too loud\", " +
			"\"I'd like it brighter\", \"why is it so humid?\", \"we are about to cook\", \"I'm going to rest\", \"a storm " +
			"is coming\". Call it too when something you read (the forecast, a message, a search) holds what the home " +
			"should be ready for. what: is (the quality is at that level) | wanted (they want it at that level) | why " +
			"(they ask why it is so) | going (an occurrence goes on now) | coming (one is foretold or planned) | over " +
			"(it has ended, or is no longer wanted) | other (something about the world or a wish that none of these can " +
			"say: give it in words, it is recorded). It answers with the cause the rules know, what stands against " +
			"what, and the one deed that would help with the tool that does it: offer that to the person with its " +
			"reason, and do it on their yes. What you tell it stands for a while and is weighed in what is asked later. " +
			"Not for a plain request that names its device or deed: ask that directly.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"what":       enum([]string{"is", "wanted", "why", "going", "coming", "over", "other"}, "what kind of statement it is"),
			"quality":    enum(v.qs, "for is, wanted, why: the quality spoken of (stuffy air is freshness low)"),
			"level":      enum(v.ls, "for is, wanted: the level it is at, or is wanted at"),
			"where":      enum(v.ss, "where it is so: here (the place in question, the default), beside (the next room), outside"),
			"occurrence": enum(v.os, "for going, coming, over: what goes on or is coming"),
			"words":      map[string]any{"type": "string", "description": "what was said or read, in a few words"}},
			"required": []any{"what"}},
		Call: func(_ context.Context, a map[string]any) (string, string) {
			str := func(key string) string { s, _ := a[key].(string); return strings.TrimSpace(s) }
			return k.lift(str("what"), str("quality"), str("level"), str("where"), str("occurrence"), str("words"))
		}}, true
}

// lift: one statement from language to her rules, and their answer in words.
func (k *Core) lift(what, q, l, s, c, words string) (status, text string) {
	g := k.gate
	k.loop.mu.Lock()
	v := k.loop.vocab
	k.loop.mu.Unlock()
	if g == nil || v == nil {
		return "done", "Your home's rules are not here now: decide by what you see, and say what you assumed."
	}
	if s == "" {
		s = "here"
		if what == "coming" && k.within(c, "phenomenon") {
			s = "outside"
		}
	}
	if !v.sphere[s] {
		return "error", "where: one of " + strings.Join(v.ss, ", ")
	}
	needQ := func(level bool) string {
		switch {
		case !v.quality[q]:
			return "quality: one of " + strings.Join(v.qs, ", ")
		case level && !v.level[l]:
			return "level: one of " + strings.Join(v.ls, ", ")
		}
		return ""
	}
	var atoms []string
	noted := ""
	switch what {
	case "is":
		if e := needQ(true); e != "" {
			return "error", e
		}
		// What is said can add a trouble, never take a read one away: a sensor's high or low stands against a word.
		if read := k.levels()[q+","+s]; read != "" && read != "fair" && read != l {
			k.loopLog("lift", map[string]any{"what": what, "quality": q, "level": l, "where": s, "words": words, "against": read})
			return "done", fmt.Sprintf("Your home reads the %s as %s %s, against what was said (%s): the reading stands, and "+
				"nothing was changed. Say plainly that it reads otherwise, and ask what they feel.", plainWord(q), read, whereWord(s), l)
		}
		k.loopUnstand("level_is(" + q + "," + s + ",")
		k.loopStand(fmt.Sprintf("level_is(%s,%s,%s)", q, s, l), levelStands)
		atoms = append(atoms, fmt.Sprintf("became(%s,%s,%s)", q, s, l))
		if l != "fair" && (s == "here" || k.loopLevel(q, "here") == l) {
			atoms = append(atoms, fmt.Sprintf("why(%s,%s)", q, l))
		}
		noted = fmt.Sprintf("the %s is %s %s", plainWord(q), l, whereWord(s))
	case "why":
		if e := needQ(false); e != "" {
			return "error", e
		}
		if !v.level[l] {
			l = k.loopLevel(q, "here")
		}
		if l == "" || l == "fair" {
			return "done", fmt.Sprintf("Your home reads the %s as %s here, so its rules have nothing to explain. Ask the person "+
				"what they notice (too high, too low), then call this again with what=is.", plainWord(q), map[bool]string{true: "not known", false: "fair"}[l == ""])
		}
		atoms = append(atoms, fmt.Sprintf("why(%s,%s)", q, l))
	case "wanted":
		if e := needQ(true); e != "" {
			return "error", e
		}
		k.loop.mu.Lock()
		if k.loop.ends == nil {
			k.loop.ends = map[string]float64{}
		}
		for e := range k.loop.ends {
			if x, _, _ := strings.Cut(e, ","); x == q {
				delete(k.loop.ends, e)
			}
		}
		k.loop.ends[q+","+l] = k.Cfg.Now() + endStands
		k.loop.mu.Unlock()
		noted = fmt.Sprintf("the %s is wanted %s here", plainWord(q), l)
		switch cur := k.loopLevel(q, "here"); {
		case cur == l:
			k.loopShow()
			return "done", fmt.Sprintf("By what your home reads, the %s is %s here already. It stays wanted so: if the person "+
				"feels otherwise, call this with what=is and what they feel.", plainWord(q), l)
		case cur != "" && cur != "fair":
			atoms = append(atoms, fmt.Sprintf("why(%s,%s)", q, cur))
		default:
			atoms = append(atoms, fmt.Sprintf("below(%s,%s)", q, l))
		}
	case "going":
		if !v.occ[c] {
			return "error", "occurrence: one of " + strings.Join(v.os, ", ")
		}
		for d, where := range k.loopGoing() {
			switch {
			case d == c:
			case s == "here":
				atoms = append(atoms, fmt.Sprintf("joined(%s,%s,%s)", c, d, where))
			case where == "here":
				atoms = append(atoms, fmt.Sprintf("joined(%s,%s,%s)", d, c, s))
			}
		}
		sort.Strings(atoms)
		k.loopUnstand("at(" + c + ",")
		k.loopStand(fmt.Sprintf("at(%s,%s)", c, s), goingStands)
		noted = fmt.Sprintf("%s is going on %s", plainWord(c), whereWord(s))
	case "coming":
		if !v.occ[c] {
			return "error", "occurrence: one of " + strings.Join(v.os, ", ")
		}
		k.loopStand(fmt.Sprintf("coming(%s)", c), comingStands)
		atoms = append(atoms, fmt.Sprintf("ahead(%s,%s)", c, s))
		noted = fmt.Sprintf("%s is coming %s", plainWord(c), whereWord(s))
	case "over":
		switch {
		case v.occ[c]:
			k.loopUnstand("at(" + c + ",")
			k.loopUnstand("coming(" + c + ")")
		case v.quality[q]:
			k.loopUnstand("level_is(" + q + "," + s + ",")
			k.loop.mu.Lock()
			for e := range k.loop.ends {
				if x, _, _ := strings.Cut(e, ","); x == q {
					delete(k.loop.ends, e)
				}
			}
			k.loop.mu.Unlock()
		default:
			return "error", "over: the occurrence that ended, or the quality no longer in question"
		}
		k.loopSave()
		k.loopShow()
		k.loopLog("lift", map[string]any{"what": what, "quality": q, "occurrence": c, "where": s})
		return "done", "Noted: it no longer stands."
	case "other":
		k.loopLog("gap", map[string]any{"words": words, "quality": q, "level": l, "where": s, "occurrence": c})
		return "done", "Your home's rules have no word for this yet: it is recorded for those who write them. Go on by what " +
			"you see, and say what you assumed."
	default:
		return "error", "what: is, wanted, why, going, coming, over or other"
	}
	k.loopSave()
	atoms = k.knownOnly(k.loopAsks(atoms))
	d := map[string]any{"what": what, "quality": q, "level": l, "where": s, "occurrence": c, "words": words, "atoms": atoms}
	if len(atoms) == 0 {
		k.loopShow()
		k.loopLog("lift", d)
		return "done", "Noted: " + noted + ". It stands for a while and is weighed in what is asked next. Nothing else your " +
			"home knows of clashes with it now."
	}
	out, err := k.loopConsider(g, atoms...)
	if err != nil {
		d["error"] = err.Error()
		k.loopLog("lift", d)
		return "done", "Noted: " + noted + ". Your home's rules could not be asked now; it stands, and they are told when they can be."
	}
	if out == nil { // owed: her director was busy; what it concludes comes by itself (Considered)
		d["owed"] = true
		k.loopLog("lift", d)
		return "done", "Noted: " + noted + ". Your home's rules are busy; what they make of it comes to you as a note."
	}
	text = k.loopConcluded("asked: "+strings.Join(atoms, " "), atoms, out, false)
	d["concluded"], d["text"] = out, text
	k.loopLog("lift", d)
	if noted != "" {
		text = "Noted: " + noted + ". " + text
	}
	return "done", text
}

// loopConcluded: what her director concluded, rendered. The conclusions that stand are kept for her context; each
// idea of hers gets the tool that carries it out; offer: the world changed and nobody asked, so her ideas are said as
// notes of her own (once, and kept while nobody is there or quiet is asked). → the answer in words.
func (k *Core) loopConcluded(why string, asked, out []string, offer bool) string {
	var lines, reasons, ideas []string
	wanted := ""
	answered := map[string]bool{} // "quality,level": a cause was found for it
	for _, a := range asked {
		if n, x := atomOf(a); n == "below" && len(x) == 2 {
			wanted = fmt.Sprintf("the %s is wanted %s here", plainWord(x[0]), x[1])
		}
	}
	type idea struct{ kind, deed, class string }
	var mine []idea
	seen := map[string]bool{}
	for _, a := range out {
		if seen[a] || slices.Contains(asked, a) && !strings.HasPrefix(a, "why(") {
			continue
		}
		seen[a] = true
		n, x := atomOf(a)
		w := make([]string, len(x))
		for i := range x {
			w[i] = plainWord(x[i])
		}
		switch {
		case n == "cause" && len(x) == 4:
			lines = append(lines, fmt.Sprintf("the %s is %s here because of the %s going on %s", w[0], w[1], w[2], whereWord(x[3])))
			answered[x[0]+","+x[1]] = true
		case n == "carried" && len(x) == 3:
			lines = append(lines, fmt.Sprintf("the %s is %s %s too, and that comes in here", w[0], w[1], whereWord(x[2])))
			answered[x[0]+","+x[1]] = true
		case n == "foreseen" && len(x) == 4:
			lines = append(lines, fmt.Sprintf("%s is coming: it makes the %s %s, which is bad for the %s going on", w[1], w[2], w[3], w[0]))
		case n == "threatened" && len(x) == 2:
			lines = append(lines, fmt.Sprintf("%s is reported: that is bad for the %s", w[1], w[0]))
		case n == "at_risk" && len(x) == 3:
			lines = append(lines, fmt.Sprintf("the %s is at risk while the %s is %s", w[0], w[1], w[2]))
		case n == "doubt" && len(x) == 2:
			lines = append(lines, fmt.Sprintf("to %s the %s is doubted", w[0], w[1]))
		case n == "alert":
			lines = append(lines, "a person must hear of it now: "+strings.Join(w, " "))
		case n == "because":
			reasons = append(reasons, strings.Join(w, " "))
		case (n == "propose" || n == "suggest") && len(x) == 2 && a != stockProposal:
			mine = append(mine, idea{n, x[0], x[1]})
		case n == "stands" || n == "overruled" || n == "unsure" || n == "next_up" || n == "wanted_for":
			lines = append(lines, plainWord(n)+": "+strings.Join(w, ", "))
		}
	}
	for _, m := range mine {
		key := m.deed + "," + m.class
		words := fmt.Sprintf("to %s the %s", plainWord(m.deed), plainWord(m.class))
		switch { // the reason: the end that was wanted, else the cause they found, else their own (what it bears on)
		case wanted != "":
			words += ", because " + wanted
		case len(lines) > 0:
			words += ", because " + lines[0]
		case len(reasons) > 0:
			words += " (it bears on: " + strings.Join(reasons, "; ") + ")"
		}
		route := k.loopRoute(m.deed, m.class)
		switch {
		case route == "":
			words += ". Nothing in this home can do it: tell the person the cause, and what they could do themselves"
		case m.kind == "suggest":
			words += ". It is for a person to decide; on their yes, " + route
		default:
			words += ". It is easily taken back; on the person's yes, " + route
		}
		if offer {
			how := k.loopOffer(key, words, why)
			k.loopLog("idea", map[string]any{"deed": m.deed, "class": m.class, "kind": m.kind, "why": why, "how": how})
		} else {
			k.loop.mu.Lock()
			if k.loop.ideas == nil {
				k.loop.ideas = map[string]*loopIdea{}
			}
			k.loop.ideas[key] = &loopIdea{at: k.Cfg.Now(), open: true, words: words}
			k.loop.mu.Unlock()
		}
		ideas = append(ideas, words)
	}
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	if k.loop.holds == nil {
		k.loop.holds = map[string]float64{}
	}
	for _, l := range lines {
		k.loop.holds[l] = now + holdStands
	}
	k.loop.mu.Unlock()
	k.loopShow()
	var b []string
	if len(lines) > 0 {
		b = append(b, "Your home's rules: "+strings.Join(lines, "; ")+".")
	}
	for _, i := range ideas {
		if strings.Contains(i, "on the person's yes") || strings.Contains(i, "on their yes") {
			i += ". Offer it to the person in a sentence with the reason; do nothing before they say yes"
		}
		b = append(b, "Their own idea: "+i+".")
	}
	// each question asked: answered, it stands no longer; not answered, it stands and is asked again with what is new
	for _, a := range asked {
		n, x := atomOf(a)
		if n != "why" || len(x) != 2 {
			continue
		}
		k.loop.mu.Lock()
		if k.loop.asks == nil {
			k.loop.asks = map[string]float64{}
		}
		_, was := k.loop.asks[a]
		if answered[x[0]+","+x[1]] {
			delete(k.loop.asks, a)
		} else {
			k.loop.asks[a] = now + levelStands
		}
		k.loop.mu.Unlock()
		if answered[x[0]+","+x[1]] || was && !offer {
			continue // answered; or asked again in passing: the person was told once that no cause is known
		}
		b = append(b, fmt.Sprintf("They know no cause for the %s being %s here: nothing going on or coming explains it. "+
			"It is yours to find out (ask the person what is going on, look at your home's lines), and tell them what you "+
			"find with what=going or what=coming: they ask themselves again then.", plainWord(x[0]), x[1]))
	}
	k.loopShow()
	if len(b) == 0 {
		return "Your home's rules have nothing to add: nothing they know clashes with it, and no deed of theirs would help."
	}
	return strings.Join(b, " ")
}

// loopOffer: an idea of hers that nobody asked for, as a note of her own. Once in a while for the same idea; kept
// while nobody is there or quiet is asked, and said when somebody comes in or a conversation opens (loopSayKept).
func (k *Core) loopOffer(key, words, why string) string {
	now := k.Cfg.Now()
	note := "Your home's rules have an idea of their own (" + why + "): " + words + ". Say it to the person in a sentence " +
		"with the reason; do nothing before they say yes."
	k.loop.mu.Lock()
	if k.loop.ideas == nil {
		k.loop.ideas = map[string]*loopIdea{}
	}
	if i := k.loop.ideas[key]; i != nil && now-i.at < ideaAgain {
		k.loop.mu.Unlock()
		return "offered before"
	}
	k.loop.ideas[key] = &loopIdea{at: now, open: true, words: words}
	k.loop.mu.Unlock()
	k.mu.Lock()
	nobody := k.presenceSeen && !k.presence.Present
	k.mu.Unlock()
	if nobody || k.quietNow() || k.View == nil {
		k.loop.mu.Lock()
		k.loop.kept = append(k.loop.kept, note)
		k.loop.mu.Unlock()
		return "kept"
	}
	k.View.Say("rules", "info", note)
	return "said"
}

func (k *Core) loopSayKept(why string) {
	if k.quietNow() || k.View == nil {
		return
	}
	k.loop.mu.Lock()
	kept := k.loop.kept
	k.loop.kept = nil
	k.loop.mu.Unlock()
	for _, n := range kept {
		k.View.Say("rules", "info", n)
		k.loopLog("idea", map[string]any{"how": "said", "kept": true, "why": why})
	}
}

// loopSay: what the link has for her voice (a suggestion, an alert, a proposal nothing can carry out). An alert is
// said now, whoever was considering; the rest is hers to offer, unless it comes back in an answer already.
func (k *Core) loopSay(s ontolink.Said) {
	k.loop.mu.Lock()
	lifting := k.loop.lifting > 0
	k.loop.mu.Unlock()
	how := "in her answer"
	switch {
	case s.Kind == "alert":
		how = k.loopAlert(s.Because)
	case lifting:
	case s.Kind == "cannot":
		how = "nothing can do it"
	default:
		words := fmt.Sprintf("to %s the %s", plainWord(s.Deed), plainWord(s.Class))
		if len(s.Because) > 0 {
			words += " (" + plainWord(strings.Join(s.Because, " ")) + ")"
		}
		if route := k.loopRoute(s.Deed, s.Class); route != "" {
			words += ". It is for a person to decide; on their yes, " + route
		}
		how = k.loopOffer(s.Deed+","+s.Class, words, "a suggestion")
	}
	k.loopLog("said", map[string]any{"kind": s.Kind, "deed": s.Deed, "class": s.Class, "why": s.Why, "because": s.Because, "how": how})
}

func (k *Core) loopAlert(because []string) string {
	words := plainWord(strings.Join(because, " "))
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	if k.loop.alerts == nil {
		k.loop.alerts = map[string]float64{}
	}
	if at, ok := k.loop.alerts[words]; ok && now-at < alertAgain {
		k.loop.mu.Unlock()
		return "said before"
	}
	k.loop.alerts[words] = now
	k.loop.mu.Unlock()
	if k.View == nil {
		return "no voice"
	}
	k.View.Say("rules", "urgent", "Your home's rules raise an alert: "+words+". Tell the people around now, in a sentence, "+
		"what it is and what they should do.")
	return "said"
}

// loopDone: a deed was let go by her director: an idea of hers for it is no longer open.
func (k *Core) loopDone(what string) {
	changed := false
	for _, a := range strings.Fields(what) {
		n, x := atomOf(a)
		if n != "go" || len(x) != 2 {
			continue
		}
		k.loop.mu.Lock()
		if i := k.loop.ideas[x[0]+","+x[1]]; i != nil && i.open {
			i.open, changed = false, true
		}
		k.loop.mu.Unlock()
	}
	if changed {
		go k.loopShow()
	}
}

// loopShow: one context line of what stands: what was said, what is wanted, what her rules hold, her open ideas.
// Expired things fall out here (the home's beat calls it).
func (k *Core) loopShow() {
	if k.View == nil {
		return
	}
	now := k.Cfg.Now()
	var said, held, open []string
	k.loop.mu.Lock()
	for a, until := range k.loop.stands {
		if until <= now {
			delete(k.loop.stands, a)
			continue
		}
		switch n, x := atomOf(a); {
		case n == "level_is" && len(x) == 3:
			said = append(said, fmt.Sprintf("the %s is %s %s", plainWord(x[0]), x[2], whereWord(x[1])))
		case n == "at" && len(x) == 2:
			said = append(said, fmt.Sprintf("%s is going on %s", plainWord(x[0]), whereWord(x[1])))
		case n == "coming" && len(x) == 1:
			said = append(said, plainWord(x[0])+" is coming")
		}
	}
	for e, until := range k.loop.ends {
		if until <= now {
			delete(k.loop.ends, e)
			continue
		}
		q, l, _ := strings.Cut(e, ",")
		said = append(said, fmt.Sprintf("the %s is wanted %s here", plainWord(q), l))
	}
	for l, until := range k.loop.holds {
		if until <= now {
			delete(k.loop.holds, l)
			continue
		}
		held = append(held, l)
	}
	for key, i := range k.loop.ideas {
		switch {
		case now-i.at >= ideaAgain:
			delete(k.loop.ideas, key)
		case i.open:
			open = append(open, i.words)
		}
	}
	var asks []string
	for a, until := range k.loop.asks {
		if _, x := atomOf(a); until > now && len(x) == 2 {
			asks = append(asks, fmt.Sprintf("why the %s is %s here", plainWord(x[0]), x[1]))
		}
	}
	sort.Strings(asks)
	sort.Strings(said)
	sort.Strings(held)
	sort.Strings(open)
	var parts []string
	if len(said) > 0 {
		parts = append(parts, "said and standing: "+strings.Join(said, "; "))
	}
	if len(held) > 0 {
		parts = append(parts, "they hold: "+strings.Join(held, "; "))
	}
	if len(open) > 0 {
		parts = append(parts, "their open ideas (offer, do on a yes): "+strings.Join(open, " | "))
	}
	if len(asks) > 0 {
		parts = append(parts, "they do not know "+strings.Join(asks, ", ")+" (find out what goes on or is coming, and tell them: consider)")
	}
	text := "your home's rules: nothing stands"
	if len(parts) > 0 {
		text = "your home's rules: " + strings.Join(parts, ". ")
	}
	if text == k.loop.shown || k.loop.shown == "" && len(parts) == 0 {
		k.loop.mu.Unlock()
		return
	}
	k.loop.shown = text
	k.loop.mu.Unlock()
	k.View.Deliver(view.Line{Source: view.Service, Key: "rules", Text: text})
}

func (k *Core) loopLog(kind string, d map[string]any) {
	if k.Log != nil {
		k.Log.Append(k.Cfg.Now(), "ontology", kind, "", "", d, 1)
	}
}
