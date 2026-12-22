package core

// The loop (nina-narratives ontology/LOOP.md): her ontology between what is said and what her domains do.
//
//	lift    what a person says of the world, or wants of it, becomes a statement of her ontology (ConsiderTool):
//	        a quality at a level, an end, an occurrence going on or coming. Not a deed: nothing is asked of a device.
//	stand   what was lifted is kept in her semantic world as the person's word about the place, with its end
//	        (World.Tell, as the told card's statements are), and is a reading at every later question (loopWorld):
//	        this is the loop's memory, and what makes it a recursion. Her director forgets each beat.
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
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/metis-lang-dev/metis-runtime/pkg/plan"
	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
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
	searchAgain  = 10 * 60.0
)

type loopIdea struct {
	at    float64 // when it was offered
	open  bool    // offered, and not asked for since
	words string
}

type loopRoute struct {
	plugin, verb, deed, class string
	def                       bool
	kinds                     bool // a card's verb over kinds of device: a route only while the home has one that means it (kinds.go)
}

// loopGot: what her link did and had to say while her director was told: the proposals of hers it carried out (the
// member and its verb), and what it has for her voice (a suggestion, a proposal nothing can carry out).
type loopGot struct {
	did   []loopRoute
	saids []ontolink.Said
	carry []ontolink.Proposal // hers, handed to her host to carry out (a member with no runtime of its own in the link)
	fired []ontolink.Fired    // the rules her director's questions fired, in order: what she says they concluded
	task  string              // the task of hers that asked (tasks.TaskOf): it is told the path, each rule once ("" her voice: sentences)
}

type loopState struct {
	mu         sync.Mutex
	lifting    int                        // she is considering: what the link would say comes back in the conclusions instead
	got        loopGot                    // what her link did and had to say meanwhile
	lateFired  lateFired                  // the rules the last question told outside her loop fired, with its cause (loopnarrate.go)
	given      map[string]map[string]bool // task → the rules given to it as written (loopPath: each once in a task)
	givenOrder []string                   // the tasks of given, oldest first
	searched   float64                    // when a task of hers last went to look for an answer
	deferred   map[string]bool            // "quality,level": a question's search waiting for searchAgain to pass
	suspended  map[string]string          // "aim,quality" → level: a pursuit's body waiting for her model (pursuit.go)
	retry      *time.Timer                // the one retry of the bodies waiting for her model
	resuming   bool                       // pursuitResume runs (single-flight)
	started    bool                       // the standing pursuits were taken up at her first beat with tasks
	wishing    map[string]int             // the qualities a wish is being lifted for now: its own question is the wish's (raise)
	ideas      map[string]*loopIdea       // "deed,class": her own idea
	holds      map[string]float64         // what her rules concluded, in words → until when it is shown
	holdOn     map[string]string          // a held line that is true only while a quality here is at a level → "quality,level"
	stuck      map[string]string          // a quality → the held line that her search for its cause stopped (pursuit.go
	//                                 pursuitEnd): taken back when a cause of it is known (dropStuck)
	alerts      map[string]float64 // an alert's words → when it was said
	keptDropped int
	kept        []keptNote             // her offers and news kept while nobody was there, quiet was asked or her voice was out of reach
	routes      []loopRoute            // which tool carries which deed on which class out
	going       map[string]string      // what goes on, and where: what her director holds as begun and what a member's own level says, as last read (nil: not read yet)
	occurs      []occRow               // a member's level that means an occurrence goes on (provides.yaml, occurrences:)
	asks        map[string]float64     // "why(Q,L)": a question her rules could not answer → until when it is asked again
	running     map[string]*pursuitRun // a task of hers → the pursuit it is the body of (pursuit.go)
	toldN       int                    // statements told of the place, her deeds done, persons asked: counted, so a round's
	actedN      int                    // gain is what changed since the round before
	askedN      int
	wordsDue    map[levelKey]string // a person's level words not yet told her director (evidence.go: rules.keep)
	advice      []adviceRow         // the members' rules that advise a deed (the ontology's provides.yaml, advice:)
	shown       string              // the context line as last given
	vocab       *loopVocab
}

// loopVocab is what can be lifted, read from her ontology's own source: nothing here names a quality or a class.
type loopVocab struct {
	quality, level, sphere, occ map[string]bool
	nameless                    map[string]bool // her nameless members of occurrence (her port's nameless rows)
	qs, ls, ss, os              []string
}

var ()

// readVocab: her qualities, levels and spheres as her director's image states its types (its rules.wire), and the
// classes of occurrence as her link's tree has them (ontolink Tables.Above, the pruned ones not hers): her sources are
// never read here.
func (k *Core) readVocab() *loopVocab {
	if ontologyOf(k.Cfg) == "" || k.Home == nil || k.gate == nil {
		return nil
	}
	st, err := k.Home.DirectorStatics()
	if err != nil {
		return nil
	}
	typeOf := func(name string) []string { t, _ := st.Type(name); return t.Own }
	v := &loopVocab{qs: typeOf("quality"), ls: typeOf("level"), ss: typeOf("sphere")}
	if len(v.qs) == 0 || len(v.ls) == 0 || len(v.ss) == 0 {
		return nil
	}
	T := k.gate.L.T
	for c := range T.Above {
		for x, n := T.Above[c], 0; x != "" && n < 64; x, n = T.Above[x], n+1 {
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
	v.nameless = map[string]bool{}
	for _, r := range k.herRows().Row("nameless") {
		v.nameless[r[0]] = true
	}
	return v
}

// atomOf: an atom's predicate and arguments, read by the runtime's one parser (dagent.ParseTerm); a text that is no
// atom is its own name, with no arguments.
func atomOf(a string) (name string, args []string) {
	t, ok := dagent.ParseTerm(a)
	if !ok {
		return strings.TrimSpace(a), nil
	}
	return t.Pred, t.Args
}

// isWhy: the atom is a question her rules could not answer (why(Q, L)).
func isWhy(a string) bool { t, ok := dagent.ParseTerm(a); return ok && t.Pred == "why" }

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
			for _, m := range meanings(o) { // a verb over kinds of device: a route for each kind's deed (kinds.go)
				rs = append(rs, loopRoute{name, verb, m.Deed, m.Class, o.Default, len(o.Kinds) > 0})
			}
		}
	}
	rs = append(rs, k.stepRoutes()...)
	sort.Slice(rs, func(i, j int) bool { return rs[i].plugin+" "+rs[i].verb < rs[j].plugin+" "+rs[j].verb })
	k.loop.mu.Lock()
	k.loop.routes = rs
	k.loop.advice, k.loop.occurs = readLoopTables(ontologyOf(k.Cfg))
	k.loop.mu.Unlock()
}

// stepRoutes: her plugins' tools as their adapters declare them (Config.StepTools: "deed class" → "tool (plugin)" or
// "tool (plugin, by value)"), each a way to carry its deed out from the start, before any call of it (R12, s-30d5fdc4:
// a fresh home's plugin tool was a route only once a call of it had gone through JudgeDeed). The class reduced to hers
// as JudgeDeed reduces it (classOf).
func (k *Core) stepRoutes() []loopRoute {
	if k.Cfg.StepTools == nil {
		return nil
	}
	var rs []loopRoute
	for key, ts := range k.Cfg.StepTools() {
		deed, class, ok := strings.Cut(key, " ")
		if !ok || deed == "" || class == "" {
			continue
		}
		for _, t := range ts {
			tool, rest, ok := strings.Cut(t, " (")
			plugin, _, _ := strings.Cut(strings.TrimSuffix(rest, ")"), ",")
			if !ok || tool == "" || plugin == "" {
				continue
			}
			rs = append(rs, loopRoute{"tool:" + plugin, tool, deed, k.classOf(class), false, false})
		}
	}
	return rs
}

// loopOffers: a plugin's tool known as a deed on a class (JudgeDeed) is a way to carry that deed out too (once for
// each deed and class: one tool may do several, begin and end).
func (k *Core) loopOffers(plugin, tool, deed, class string) {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	for _, r := range k.loop.routes {
		if r.plugin == "tool:"+plugin && r.verb == tool && r.deed == deed && r.class == class {
			return
		}
	}
	k.loop.routes = append(k.loop.routes, loopRoute{"tool:" + plugin, tool, deed, class, false, false})
}

// loopBest → the member's verb that carries the deed on the class out, and the other verbs of that member that fit as
// well (the deed alone does not say which: set, on the airing). The class itself before a class above it, before one
// below it; a verb marked as the default before another.
func (k *Core) loopBest(deed, class string) (r loopRoute, ties []string, ok bool) {
	k.loop.mu.Lock()
	rs := slices.Clone(k.loop.routes)
	k.loop.mu.Unlock()
	best, score := -1, 0
	for i, r := range rs {
		if r.deed != deed || r.kinds && !k.homeMeans(r) {
			continue
		}
		s := 0
		switch {
		case r.class == class:
			s = 6
		case strings.HasPrefix(r.plugin, "tool:") && k.within(class, r.class):
			// a plugin tool declared on a class above the deed's is no route for it: its arguments are a model's to
			// fill, and it would choose the device (Tuya's tuya_control on function was a route for every way of hers
			// with no card: claudia, rules-run-on step 5 O4-a). A card's verb on a broader class keeps it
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
		return loopRoute{}, nil, false
	}
	if strings.HasPrefix(rs[best].plugin, "tool:") {
		ties = nil
	}
	return rs[best], ties, true
}

// loopRoute → how the deed on the class is carried out, in words for the model ("" nobody offers it).
func (k *Core) loopRoute(deed, class string) string {
	r, ties, ok := k.loopBest(deed, class)
	if !ok {
		return ""
	}
	if len(ties) > 0 { // as her link has it: ambiguous, and none is picked for her
		return fmt.Sprintf("it is one of the intents of the tool home_%s (%s): which one is the person's to say",
			r.plugin, strings.Join(append([]string{r.verb}, ties...), ", "))
	}
	if p, ok := strings.CutPrefix(r.plugin, "tool:"); ok {
		return fmt.Sprintf("your tasks do it (delegate) with %s's tool %s", p, r.verb)
	}
	return fmt.Sprintf("it is done by the tool home_%s with intent %s", r.plugin, r.verb)
}

// loopWorld: the world's readings with what was said of the place laid over them (loopStanding: the semantic world's
// own statements), and what goes on. A person's word about a level stands in the place of a sensor's fair or unknown
// one for the same quality and sphere; a read high or low stands against it.
func (k *Core) loopWorld(world []string) []string {
	said, _ := k.loopStanding()
	k.loop.mu.Lock()
	// what her director holds as begun, and what a member's own level says, goes on: the reading her influence rules
	// ask for (at), which no rule of hers makes of going and nobody gave her before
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
			if r := read[x[0]+","+x[1]]; r != "" && r != k.herVals().fair && r != x[2] {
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
			now[x[0]] = k.herVals().here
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
		out, got, err := k.loopTold(g, k.loopMay(), nil, atoms...)
		d := map[string]any{"began": fresh, "asked": atoms, "concluded": out}
		if err != nil {
			d["error"] = err.Error()
		}
		k.loopLog("joined", d)
		if err == nil && out != nil {
			k.loopConcluded(plainWord(strings.Join(fresh, ", "))+" began", atoms, out, got, true)
		}
	}()
}

// loopLevel: the quality's level in the sphere as her rules are given it ("" not known): a read high or low, else
// what was said, else what is read.
func (k *Core) loopLevel(q, s string) string {
	read := k.levels()[q+","+s]
	if read != "" && read != k.herVals().fair {
		return read
	}
	said, _ := k.loopStanding()
	for _, a := range said {
		if n, x := atomOf(a); n == "level_is" && len(x) == 3 && x[0] == q && x[1] == s {
			return x[2]
		}
	}
	return read
}

// Place is the world's entry for the place in question (her ontology's here, with what lies beside and outside it).
// What a person says of it is kept there as their word, with the turn it was said in and its end (metis-worlds
// World.Tell, as what they say of somebody is: told.go): a level (level_Q_S: L), what goes on (going_C: where), what
// is coming (coming_C: where), what is wanted here (wanted_Q: L). So it is part of her semantic world: kept in her
// log, rebuilt with the world, ended by the world's own time.
const Place = "place_here"

// loopTell keeps a statement about the place (value "": taken back).
func (k *Core) loopTell(relation, value string, long float64) {
	k.loopTellAs(thePerson, relation, value, long)
}

// thePerson says what is lifted in a turn; herSearch, what a task of hers found when her rules asked (loopSearch).
const (
	thePerson = "the person"
	herSearch = "her search"
)

// loopSearching marks the context of a task her rules started to find something out.
type loopSearching struct{}

// loopTellAs keeps a statement about the place as the word of who made it.
func (k *Core) loopTellAs(who, relation, value string, long float64) {
	if k.World == nil {
		return
	}
	now := k.Cfg.Now()
	ev := sw.Event{At: now, Kind: "tell", Person: who, ID: Place, Var: relation, Value: value}
	if value != "" {
		ev.Until, ev.Ref = now+long, k.lastSaid(context.Background())
	}
	// what already stood, said again, is nothing learned (localhost, 2026-12-11: a wish's acting task told the wish
	// again with consider, and the round counted it as a gain)
	again := value != "" && k.placeSaid(relation) == value
	if _, err := k.World.Apply(ev); err != nil && value != "" && k.Log != nil {
		k.Log.Diagnostic(now, "core", "loop: a statement about the place", err.Error())
	} else if value != "" && !again && who != herRules { // something crossed into the world: a round's gain (pursuit.go)
		k.loop.mu.Lock()
		k.loop.toldN++
		k.loop.mu.Unlock()
	}
}

// loopStanding: what was said of the place and stands now: her rules' readings of it, and the levels wanted here
// (quality → level).
// goingOn: is the occurrence said to be going on somewhere, or coming.
func (k *Core) goingOn(c string) bool {
	atoms, _ := k.loopStanding()
	for _, a := range atoms {
		if strings.HasPrefix(a, "at("+c+",") || a == "coming("+c+")" {
			return true
		}
	}
	return false
}

func (k *Core) loopStanding() (atoms []string, ends map[string]string) {
	ends = map[string]string{}
	if k.World == nil {
		return nil, ends
	}
	now := k.Cfg.Now()
	h := k.World.Dom
	h.World().Lock()
	told := h.World().Tolds(now)
	h.World().Unlock()
	for _, s := range told {
		if s.About != Place || s.Value == "" {
			continue
		}
		if a, ok := supposedAtom(s.Relation, s.Value); ok { // her model's judgement, kept with its source and its end
			if k.knows(a) {
				atoms = append(atoms, a)
			}
			continue
		}
		switch kind, x, _ := strings.Cut(s.Relation, "_"); kind {
		case "level":
			// a person's word about a level stands until a sensor's reading of it changes after it: the reading is
			// then the newer (step 5 case 3, 2026-12-15: "it's damp" stood over the kitchen read dry again, and the
			// dehumidifier that dried it was judged to have done nothing). Under rules.keep her rules decide it
			// (evidence.go, ledger X9); off, her host's clock does, as before
			i := strings.LastIndex(x, "_")
			if i <= 0 {
				continue
			}
			q, sp := x[:i], x[i+1:]
			stands := !k.levelMovedSince(q+","+sp, s.At)
			if k.wordRules() {
				stands = k.wordKept(q, sp, s.Value)
			}
			if stands {
				atoms = append(atoms, fmt.Sprintf("level_is(%s,%s,%s)", q, sp, s.Value))
			}
		case "going":
			atoms = append(atoms, fmt.Sprintf("at(%s,%s)", x, s.Value))
		case "coming":
			atoms = append(atoms, fmt.Sprintf("coming(%s)", x))
		case "wanted":
			ends[x] = s.Value
		}
	}
	sort.Strings(atoms)
	return atoms, ends
}

// loopEnd: the level wanted here for the quality ("" none stands).
func (k *Core) loopEnd(q string) string {
	_, ends := k.loopStanding()
	return ends[q]
}

// loopGoing: what goes on, and where: what her director holds as begun (here), what a member's own level says, and
// what was said to be going on.
func (k *Core) loopGoing() map[string]string {
	out := map[string]string{}
	if k.Home != nil {
		for _, a := range k.Home.DirectorHolds() {
			if n, args := atomOf(a); n == "going" && len(args) == 1 {
				out[args[0]] = k.herVals().here
			}
		}
	}
	k.loop.mu.Lock()
	for c, where := range k.loop.going {
		out[c] = where
	}
	k.loop.mu.Unlock()
	said, _ := k.loopStanding()
	for _, a := range said {
		if n, args := atomOf(a); n == "at" && len(args) == 2 {
			out[args[0]] = args[1]
		}
	}
	return out
}

// adviceRow: a member's rule that advises a deed, and the verb of the member's that carries it out.
type adviceRow struct {
	Member string `yaml:"member"`
	Rule   string `yaml:"rule"`
	Deed   string `yaml:"deed"`
	Class  string `yaml:"class"`
	Verb   string `yaml:"verb"`
	// Where says which of the member's verbs is meant, in the terms of its bridge's offers (winter: on): her link
	// picks the verb by it when she carries the advice out herself.
	Where map[string]string `yaml:"where"`
	// Slots: the verb's slots filled from the rule's own bindings (device: U, for cold_advice[U=u1]): which unit it
	// advises for, so that her own call names it (a verb that needs a device is refused without one).
	Slots map[string]string `yaml:"slots"`
}

// frame: the advice's frame for her link: which verb (where), and its slots from the rule's bindings.
func (a adviceRow) frame(rule string) ontolink.Frame {
	f := ontolink.Frame{}
	for k, v := range a.Where {
		f[k] = v
	}
	_, binds, _ := strings.Cut(strings.TrimSuffix(rule, "]"), "[")
	for _, b := range strings.Split(binds, ",") {
		name, v, ok := strings.Cut(strings.TrimSpace(b), "=")
		for slot, want := range a.Slots {
			if ok && name == want && v != "" {
				f[slot] = v
			}
		}
	}
	return f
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
	h := k.World.Dom
	h.World().Lock()
	defer h.World().Unlock()
	for _, r := range rows {
		if r.Class == "" || r.Sphere == "" {
			continue
		}
		atoms := h.Board().LevelAtoms(r.Reads.Member)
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
	if !k.member() { // under rules.keep her rules' own reached ends it, in the edge's question (member.go)
		k.pursuitEnd("wish", q, l, "satisfied") // her rules' base case, seen by her host first: the same end
	}
	k.loopTell("wanted_"+q, "", 0)
	k.loop.mu.Lock()
	if k.loop.holds == nil {
		k.loop.holds = map[string]float64{}
	}
	line := fmt.Sprintf("the %s is %s here now, as it was wanted", plainWord(q), l)
	k.loop.holds[line] = k.Cfg.Now() + holdStands
	if k.loop.holdOn == nil {
		k.loop.holdOn = map[string]string{}
	}
	k.loop.holdOn[line] = q + "," + l
	k.loop.mu.Unlock()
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
		// she does it herself once: advised again within two hours, something took it back (a person, most likely), and
		// she does not do it against them: it is offered then, and not again
		key := r.Domain + ":" + rule
		k.loop.mu.Lock()
		if k.loop.ideas == nil {
			k.loop.ideas = map[string]*loopIdea{}
		}
		i := k.loop.ideas[key]
		carry := k.loopMay() && !(i != nil && k.Cfg.Now()-i.at < ideaAgain)
		if carry {
			k.loop.ideas[key] = &loopIdea{at: k.Cfg.Now(), words: text}
		}
		k.loop.mu.Unlock()
		out, got, err := k.loopTold(g, carry, row.frame(rule), atom)
		if carry && len(got.did) == 0 { // not done after all: it is an idea to offer
			k.loop.mu.Lock()
			delete(k.loop.ideas, key)
			k.loop.mu.Unlock()
		}
		kind := ""
		for _, a := range out {
			if n, x := atomOf(a); (n == "propose" || n == "suggest") && len(x) == 2 && x[0] == row.Deed && x[1] == row.Class && kind != "suggest" {
				kind = n
			}
		}
		why := "the " + r.Domain + "'s advice"
		how := "left by her rules"
		offered := func(decides string) string {
			return k.loopOffer(key, fmt.Sprintf("%q. It is %s; on the person's yes, it is done by the tool home_%s with intent %s",
				text, decides, row.Member, row.Verb), why)
		}
		switch {
		case err != nil || out == nil:
			how = "the domain's own word"
			if k.View != nil {
				k.View.Deliver(view.Line{Source: view.Rules, Domain: r.Domain, Kind: r.Kind, Text: r.Line})
			}
		case len(got.did) > 0: // hers to do, and done: the advice is a report of what she did
			how = k.loopSayDone(got.did[0].plugin+","+got.did[0].verb+","+row.Deed+","+row.Class, fmt.Sprintf("%q You did it yourself (the %s's %s)", text, plainWord(got.did[0].plugin), got.did[0].verb), why)
		case kind == "suggest":
			how = k.loopAskPerson(&loopRoute{plugin: row.Member, verb: row.Verb}, row.Deed, row.Class, fmt.Sprintf("to %s the %s (%s)", plainWord(row.Deed), plainWord(row.Class), text), false)
			if how == "" {
				how = offered("for a person to decide")
			}
		case kind == "propose": // not carried out: quiet is asked, or her link cannot tell which verb is meant
			how = offered("easily taken back")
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
		// an ask is a why(Q,L) (loopConcluded keeps no other): told again with its look again (whyAtoms)
		if _, x := atomOf(a); len(x) == 2 && k.loopLevel(x[0], k.herVals().here) == x[1] {
			atoms = append(atoms, whyAtoms(x[0], x[1])...)
		}
	}
	return atoms
}

// loopTold tells her director with the home held (no beat meanwhile). carry: a proposal of hers (her agency's
// propose: a mild deed, hers to do) is carried out at once by her link, by the member that offers it; the frame says
// which verb is meant where several do the deed (ontolink Tell, verbFor). Without it the proposal comes back as an
// idea only (Consider). → what it concluded, and what her link did and said meanwhile.
func (k *Core) loopTold(g *ontolink.Gate, carry bool, f ontolink.Frame, atoms ...string) (out []string, got loopGot, err error) {
	if f == nil {
		f = ontolink.Frame{}
	}
	for _, a := range k.pursuitAtoms() { // what she pursues stands in every beat: the base case is her rules' to see
		if !slices.Contains(atoms, a) {
			atoms = append(atoms, a)
		}
	}
	words, said := k.wordsNow() // a person's level words since the last question, told once (evidence.go)
	atoms = append(atoms, said...)
	ask := func() {
		k.loop.mu.Lock()
		k.loop.lifting++
		k.loop.got = loopGot{}
		k.loop.mu.Unlock()
		if carry {
			out, err = g.L.Tell(f, atoms...)
		} else {
			out, err = g.L.Consider(f, atoms...)
		}
		k.loop.mu.Lock()
		k.loop.lifting--
		got, k.loop.got = k.loop.got, loopGot{}
		k.loop.mu.Unlock()
	}
	if k.Home == nil {
		ask()
	} else {
		k.Home.Hold(ask)
	}
	if err == nil {
		k.wordsTold(words)
	}
	k.loopCarry(&got)
	if err == nil && len(out) > 0 {
		k.pursuitKeep(out)
	}
	return out, got, err
}

// loopCarry: her proposals the link handed her host, carried out now by the member's verb, after the hold (a call takes
// the service's lock), asked as her own (role nina: her agency says what is hers); the link's ticket closed with what
// came of it. got.did becomes what was done: those done, and those her link's own members ran. A proposal the member
// did not do is not "done" (localhost, 2026-12-11: every proposal was dropped by the host, and said as done); one
// refused for want of which one is meant (no device) is a cannot of her link's, offered for the person's word.
func (k *Core) loopCarry(got *loopGot) {
	var did []loopRoute
	for _, d := range got.did { // crossed "her own": run by a member of the link's own, unless it was handed to the host
		if !slices.ContainsFunc(got.carry, func(p ontolink.Proposal) bool { return p.Ticket.Plugin == d.plugin && p.Ticket.Verb == d.verb }) {
			did = append(did, d)
		}
	}
	for _, p := range got.carry {
		t := p.Ticket
		args := map[string]any{"intent": t.Verb}
		for key, v := range p.Frame {
			if key != "plugin" && key != "force" && key != "consent" && key != "room" && v != "" {
				args[key] = v
			}
		}
		o := metishome.Outcome{}
		calls, none := k.inRooms(t.Plugin, p.Frame["room"], args)
		for _, a := range calls {
			ctx, cancel := context.WithTimeout(forClass(metishome.WithRole(context.Background(), FromHer), t.Class), max(k.Cfg.CallTimeout, 10*time.Second))
			r := k.Call(ctx, "home_"+t.Plugin, a)
			cancel()
			if o.Status != "done" { // done in one room is done; else the last answer
				o = r
			}
		}
		if o.Status == "" { // no room where it was read has one device of it: said so, naming the room (never another)
			o = metishome.Outcome{Status: "refused", Text: "Nothing was done: " + none + "."}
			got.saids = append(got.saids, ontolink.Said{Kind: "cannot", Deed: t.Deed, Class: t.Class, Why: none})
		}
		status := "confirmed"
		if o.Status != "done" {
			status = "failed"
		}
		if g := k.gate; g != nil && k.Home != nil {
			k.Home.Hold(func() { _ = g.L.Done(t, ontolink.Outcome{Status: status}) })
		}
		k.loopLog("carried", map[string]any{"plugin": t.Plugin, "verb": t.Verb, "deed": t.Deed, "class": t.Class, "status": o.Status, "text": o.Text})
		if o.Status == "done" {
			did = append(did, loopRoute{plugin: t.Plugin, verb: t.Verb, deed: t.Deed, class: t.Class})
		} else if slot, ok := neededSlot(o); ok {
			got.saids = append(got.saids, ontolink.Said{Kind: "cannot", Deed: t.Deed, Class: t.Class, Why: "no " + slot})
		}
	}
	got.did = did
}

// inRooms: her own deed's calls, one a room where the reading that moved her rules was read (the edge's frame,
// tellEdges). A member that names its device (air: a unit, lights: a light) is given the room's one device of its
// family; a room with none or with several gets no call (never a guess: the person names it). A member that takes a
// room is given its name. No room in the frame: the call as it was.
func (k *Core) inRooms(plugin, rooms string, args map[string]any) (out []map[string]any, none string) {
	p, ok := k.World.Places()
	if rooms == "" || args["device"] != nil || !ok {
		return []map[string]any{args}, ""
	}
	names := map[string]string{}
	for _, r := range p.Places() {
		names[r.ID] = r.Name
	}
	type dev struct{ room, word string }
	var family []dev
	switch plugin {
	case "air":
		for _, u := range p.Fixtures("unit") {
			family = append(family, dev{u.Place, first(u.Words, "")})
		}
	} // the lights are her member devices' (HOME-MODEL.md §10 step 7): a room is its own slot (the default below)
	var nones []string
	for _, r := range strings.Split(rooms, ",") {
		a := maps.Clone(args)
		switch {
		case family != nil:
			var here []string
			for _, d := range family {
				if d.room == r && d.word != "" {
					here = append(here, d.word)
				}
			}
			if len(here) != 1 {
				what := map[string]string{"air": "ventilation unit"}[plugin]
				room := firstNonEmpty(names[r], r)
				n := fmt.Sprintf("there is no %s in the %s", what, room)
				if len(here) > 1 {
					n = fmt.Sprintf("the %s has %d of them and none is named", room, len(here))
				}
				nones = append(nones, n)
				k.loopLog("carried", map[string]any{"plugin": plugin, "verb": args["intent"], "room": r, "status": "not here", "text": n})
				continue
			}
			a["device"] = here[0]
		default:
			if name := names[r]; name != "" && a["room"] == nil {
				a["room"] = name
			}
		}
		out = append(out, a)
	}
	return out, strings.Join(nones, "; ")
}

// neededSlot: a call refused for want of a slot (the card's Unplaced, not given) → the slot, in words.
func neededSlot(o metishome.Outcome) (string, bool) {
	if u := o.Unplaced; u != nil && u.Why == dagent.NotGiven {
		return strings.ReplaceAll(u.Slot, "_", " "), true
	}
	return "", false
}

// loopHand: a proposal of hers the link hands her host while her director is told (Link.Carry): kept to be carried
// out after the hold. false: not while she is telling it (a timer wait of an installed plugin's, carryWait).
func (k *Core) loopHand(p ontolink.Proposal) bool {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	if k.loop.lifting == 0 || p.Ticket.Deed == "begin" && p.Ticket.Class == "timer" && p.Frame["wait"] != "" {
		return false
	}
	k.loop.got.carry = append(k.loop.got.carry, p)
	return true
}

// dropStuck: the line of a stopped search for why q is as it is, taken back (a cause of it is known now). Under
// k.loop.mu.
func (k *Core) dropStuck(q string) {
	if l, ok := k.loop.stuck[q]; ok {
		delete(k.loop.holds, l)
		delete(k.loop.holdOn, l)
		delete(k.loop.stuck, q)
	}
}

// loopHerOwn: her link carried a proposal of hers out by a member's verb (its crossing "her own: VERB").
func (k *Core) loopHerOwn(plugin, verb string) {
	k.loop.mu.Lock()
	k.loop.actedN++
	if k.loop.lifting > 0 {
		k.loop.got.did = append(k.loop.got.did, loopRoute{plugin: plugin, verb: verb})
	}
	k.loop.mu.Unlock()
}

// loopMay: may she act by herself now. Not while quiet is asked: what she would do waits as an idea, and is said
// when the quiet is over.
func (k *Core) loopMay() bool { return !k.quietNow() }

// loopSayDone: what her rules did themselves is said, with the reason: now, or kept while nobody is there.
// key: what was done (its deed and target): a newer word of the same deed takes the older one's place when kept.
func (k *Core) loopSayDone(key, words, why string) string {
	note := "Your home's rules did something themselves (" + why + "): " + words + ". Tell the person in one sentence " +
		"what was done and why. It is easily taken back: they need only say so."
	if k.newsHeld() {
		k.keepNote("done "+key, note)
		return "done, kept to say"
	}
	k.View.Say("rules", "info", note)
	return "done, said"
}

// loopSayNews: what became of something of hers, said once with the reason: now, or kept while nobody is there. It is
// no idea: nothing is offered and nothing waits for a yes.
// key: what the news is of (a pursuit's aim and quality): newer news of the same thing takes the older one's place.
func (k *Core) loopSayNews(key, words, why string) string {
	note := "Your home's rules tell you what became of it (" + why + "): " + words + ". Tell the person in one sentence; " +
		"nothing is to be done for it."
	if k.newsHeld() {
		k.keepNote("news "+key, note)
		return "kept"
	}
	k.View.Say("rules", "info", note)
	return "said"
}

// loopAskPerson: an idea of hers that is a person's to decide is a question of her one confirmation protocol
// (confirm.go; nina-narratives ontology/SECURITY.md): her rules are told confirm_asked(D,K,rules), the card is on her
// screens, a person's yes (spoken, typed, tapped) carries it out by the member's verb, their no leaves it, and it
// lapses by itself. by: the member's verb, when the caller knows it (nil: the one verb that offers the deed).
// Where no single verb of a member does it, or (nobody asking) nobody is there or quiet is asked, there is no
// question to hold: "" (the caller offers it in words, and a person's yes is then a request like any other).
func (k *Core) loopAskPerson(by *loopRoute, deed, class, words string, asking bool) string {
	key := deed + "," + class
	if by == nil {
		r, ties, ok := k.loopBest(deed, class)
		if !ok || len(ties) > 0 {
			return ""
		}
		by = &r
	}
	k.mu.Lock()
	nobody := k.presenceSeen && !k.presence.Present
	k.mu.Unlock()
	if strings.HasPrefix(by.plugin, "tool:") || k.Home == nil || !asking && (nobody || k.quietNow()) {
		return ""
	}
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	if k.loop.ideas == nil {
		k.loop.ideas = map[string]*loopIdea{}
	}
	if i := k.loop.ideas[key]; i != nil && i.open && now-i.at < ideaAgain {
		k.loop.mu.Unlock()
		return "offered before"
	}
	k.loop.ideas[key] = &loopIdea{at: now, open: true, words: words}
	k.loop.mu.Unlock()
	tool, verb := "home_"+by.plugin, by.verb
	return k.HoldForConfirmation(Held{ID: "idea-" + key, Demander: "rules", Plugin: by.plugin, Tool: tool + " " + verb, Deed: deed, Class: class,
		What: strings.TrimPrefix(words, "to "),
		Answer: func(choice string) (string, error) {
			k.loop.mu.Lock()
			if i := k.loop.ideas[key]; i != nil {
				i.open = false
			}
			k.loop.mu.Unlock()
			if choice == ConfirmNo {
				k.loopLog("idea", map[string]any{"deed": deed, "class": class, "how": "left: a person's no"})
				return "", nil
			}
			ctx := metishome.WithRole(dialoguegate.WithForce(context.Background(), "request"), k.asksAs())
			o := k.Home.Call(ctx, tool, map[string]any{"intent": verb})
			k.loopLog("idea", map[string]any{"deed": deed, "class": class, "how": "carried out on a person's yes", "tool": tool, "verb": verb, "status": o.Status})
			if o.Status != "done" {
				return o.Text, fmt.Errorf("%s", firstNonEmpty(o.Text, o.Status))
			}
			return o.Text, nil
		}})
}

// ConsiderTool is the lift: her voice's and her tasks' way to tell her rules what is so, what is wanted, what goes on
// and what is coming, and to hear what they make of it across everything. No tool without an ontology to read.
func (k *Core) ConsiderTool() (tasks.Tool, bool) {
	v := k.readVocab()
	if v == nil {
		return tasks.Tool{}, false
	}
	k.loop.mu.Lock()
	k.loop.vocab = v
	k.loop.mu.Unlock()
	enum := func(xs []string, d string) map[string]any {
		e := make([]any, len(xs))
		for i, x := range xs {
			e[i] = x
		}
		return map[string]any{"type": "string", "enum": e, "description": d}
	}
	return tasks.Tool{Name: "consider", Bound: true, Domain: "ontology",
		Description: "Your home's own reasoning across everything it knows: the rooms, outside, what is going on, what " +
			"is planned. Call it BEFORE choosing a device whenever a person says how things are or how they want them, " +
			"or what is going on or coming, without naming a deed: \"it's stuffy\", \"it is cold in here\", \"too loud\", " +
			"\"I'd like it brighter\", \"why is it so humid?\", \"we are about to cook\", \"I'm going to rest\", \"a storm " +
			"is coming\". Call it too when something you read (the forecast, a message, a search) holds what the home " +
			"should be ready for. what: is (the quality is at that level) | wanted (they want it at that level) | why " +
			"(they ask why it is so) | going (an occurrence goes on now: what was found, read or told going on, never what you " +
			"are doing, checking or suspect) | coming (one is foretold or planned) | over " +
			"(it has ended, or is no longer wanted) | other (something about the world or a wish that none of these can " +
			"say: give it in words, it is recorded). It answers with the cause the rules know, what stands against " +
			"what, and the one deed that would help with the tool that does it: offer that to the person with its " +
			"reason, and do it on their yes. What you tell it stands for a while and is weighed in what is asked later. " +
			"Not for a plain request that names its device or deed: ask that directly. Call it once for each thing " +
			"said: \"It's damp in here; I'd like it drier\" is two calls, what=is and then what=wanted.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"what": enum([]string{"is", "wanted", "why", "going", "coming", "over", "supposed", "other"}, "what kind of statement it is. supposed: "+
				"YOUR OWN judgement that an occurrence drives a quality to a level (the dog barking makes the noise high), when the rules "+
				"know nothing of it: kept as your judgement with its end; the rules explain with it and may do a mild deed on it, never "+
				"one that lasts"),
			"direction": enum([]string{"more", "less", "enough"}, "for wanted, when they say it relatively and name no level: a bit "+
				"warmer = temperature more; not so loud = noise less; drier = humidity LESS; more humid = humidity more; fresher = "+
				"freshness more; that's enough = enough. Leave level out then: the home says what that means from what it reads"),
			"called": map[string]any{"type": "string", "description": "the person's own word for the occurrence, when they named it " +
				"(the sourdough, the dog barking): she uses it when she speaks. Required with occurrence=unnamed"},
			"quality": enum(v.qs, "for is, wanted, why: the quality spoken of, its level read on that quality's own scale (stuffy or stale air is freshness LOW; dry air is humidity LOW, damp air humidity high)"),
			"level": enum(v.ls, "required with is and wanted: the level it is at, or is wanted at, on its quality's own scale (stuffy, stale, dry: low; "+
				"too loud, humid: high; cold, chilly, freezing: temperature LOW; hot, warm, boiling: temperature high). "+
				"A wish for comfort is the level fair: fresher, drier, warmer, quieter, when it is not right now"),
			"where": enum(v.ss, "where it is so: here (the place in question, the default), beside (the next room), outside"),
			"occurrence": enum(append([]string{"unnamed"}, v.os...), "for going, coming, over, supposed: what goes on or is coming. unnamed: "+
				"none of these covers it; give its name in called, and it is bound to a free member for as long as it stands"),
			"words": map[string]any{"type": "string", "description": "what was said or read, in a few words"}},
			"required": []any{"what"}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			str := func(key string) string { s, _ := a[key].(string); return strings.TrimSpace(s) }
			who := thePerson
			// her own tasks (a search, a wish's acting task) speak as her search, never as the person; and a wish is the
			// person's to say (localhost, 2026-12-11: a less-humid wish's acting task called consider wanted high, and
			// the person's wish for fair became one for high)
			if ctx.Value(loopSearching{}) != nil || ctx.Value(herOwnTask{}) != nil {
				who = herSearch
				if str("what") == "wanted" {
					return "refused", "What is wanted is the person's to say, and it stands as they said it: tell what you find (what=is, going or coming), or ask the rules with plan."
				}
			}
			// the person's own words go with it: the room they name is theirs (O2), not the voice's few words
			status, text := k.liftWith(who, str("what"), str("quality"), str("level"), str("where"), str("occurrence"), str("words"), str("direction"), str("called"), tasks.TaskOf(ctx), dialoguegate.PersonWords(ctx))
			// one call for each thing said: a statement whose words also want something has a wish left to say (finding
			// 6, step4-answers.md: "It's damp in here; I'd like it drier" was lifted as the statement alone). A nudge in
			// the answer, not a parse that decides: the voice calls again
			if w := str("what"); who == thePerson && status == "done" && (w == "is" || w == "going" || w == "coming") {
				if form := wantingForm(str("words") + " " + dialoguegate.PersonWords(ctx)); form != "" {
					text += fmt.Sprintf(" The person's words also want something (%q): call consider again for it, "+
						"what=wanted, one call for each thing said.", form)
				}
			}
			return status, text
		}}, true
}

var wanting = regexp.MustCompile(`(?i)\b(i'?d like|i would like|i want|i'?d prefer|i would prefer|i wish|make it|could you make|can you make)\b`)

// wantingForm: the wanting form in the person's words ("I'd like", "make it", "I want"), "" none.
func wantingForm(words string) string { return wanting.FindString(words) }

// lift: one statement from language to her rules, and their answer in words.
func (k *Core) lift(who, what, q, l, s, c, words string) (status, text string) {
	return k.liftWith(who, what, q, l, s, c, words, "", "", "", "")
}

// ownRequest: the person's own request past how q reads (O1, O9): carried by her voice on the device's card as they
// ask it, in the room O2.1 names (requestRooms: the room in their words, else where it reads so, else where somebody
// is). Nothing of her rules takes it up.
func (k *Core) ownRequest(who, what, q, l, bent, cur, heard string) (status, text string) {
	k.loopLog("lift", map[string]any{"who": who, "what": what, "quality": q, "level": l, "direction": bent, "read": cur,
		"request": "the person's own, on the device's card", "words": heard})
	there := "the device"
	if rooms := k.requestRooms(q, heard); len(rooms) == 1 {
		there = "the device in the " + k.roomName(rooms[0])
	}
	return "done", fmt.Sprintf("By what your home reads, the %s is %s here already: what they ask goes past that, so "+
		"it is their own request, not your home's wish, and nothing of your home's rules takes it up. Do it on %s as "+
		"they ask, with that device's own tool, and say it is done only when the tool has done it.", plainWord(q), cur, there)
}

// whyAtoms: a why told to her rules, with its looking: her influence rules' walk over what drives the quality to
// that level starts from it (once a why: rules-run-on step 4, nina-narratives' local walk; its check.py asks the same
// of every rule and trace that gives a why). An ontology that has no looking drops it (knownOnly).
func whyAtoms(q, l string) []string {
	return []string{fmt.Sprintf("why(%s,%s)", q, l), fmt.Sprintf("looking(%s,%s)", q, l)}
}

// liftWith: … with the open words (LOOP.md, open words and closed ports): bent, a relative word for what is wanted
// (more, less, enough: her rules say what it means from what is read, and the world says again what is fair for the
// person); called, the person's own word for an occurrence, which rides along and is hers to speak with; an
// occurrence no class covers, bound to a nameless member; and her model's own judgement (what=supposed). heard: the
// person's own words of the turn ("" none), where the room they name is read (O2: memberNamed, memberStated).
func (k *Core) liftWith(who, what, q, l, s, c, words, bent, called, task, heard string) (status, text string) {
	g := k.gate
	k.loop.mu.Lock()
	v := k.loop.vocab
	k.loop.mu.Unlock()
	if g == nil || v == nil {
		return "done", "Your home's rules are not here now: decide by what you see, and say what you assumed."
	}
	// a coming said of no place: where it is, her rules say (influence placed_outside, placed_here: a phenomenon comes
	// from outside); told here meanwhile, and as they place it after (step 0, M8, s-2d98c0b9)
	unsaid := s == "" && what == "coming" && k.knows("ahead_unsaid(")
	if s == "" {
		s = k.herVals().here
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
	// an occurrence no class of hers covers is bound to a nameless member, by the person's own word for it
	if what == "going" || what == "coming" || what == "supposed" || what == "over" && q == "" {
		// her own search's words are not an occurrence's name: what it found it names (called); what it does or
		// suspects is no occurrence (claudia's pass 2: "checking for ongoing activities…" and "I suspect there might
		// be a noisy appliance" became unnamed_a and unnamed_b, each a gain)
		if who == herSearch && (what == "going" || what == "coming") && called == "" && (c == "unnamed" || c == "" || !v.occ[c]) {
			return "refused", "Tell what you found going on by its name (called), or one of the occurrences: what you are doing, checking or suspect is no occurrence (a suspicion of a cause: what=supposed)."
		}
		switch {
		case c == "unnamed" || c == "" || !v.occ[c]:
			if u := k.unnamed(v, who, firstNonEmpty(called, words), what != "over"); u != "" {
				c = u
			} else if c == "unnamed" {
				return "error", "called: the person's own word for it; or no nameless member is free now: say it with what=other"
			}
		case what == "supposed" && !k.goingOn(c):
			// a judgement is of something going on: a class that is not, named beside words that meet a nameless
			// occurrence that is, is that occurrence (localhost, 2026-12-11: "the dog barking" was unnamed_a, and the
			// model's supposed came as occurrence=disruption with those words: no cause)
			if u := k.unnamed(v, who, firstNonEmpty(called, words), false); u != "" && k.goingOn(u) {
				c = u
				break
			}
			fallthrough
		case called != "":
			if called != "" {
				k.loopTellAs(who, "called_"+c, called, calledStands)
			}
		}
	}
	// a level wanted on the other side of fair from what is read here is a wish for comfort: fair, the unit's wish(Q)
	// ("drier" with the humidity high, "fresh" with the freshness low, "warm" when it is cold). A direction that goes
	// the other way is the voice's error, ignored and logged ("drier" as humidity low and more: claudia's step 4 case 4
	// split asked them "what makes you feel it should be drier?"). The same side ("even warmer" when it is warm) stays
	// as it was (finding 5, step4-answers.md).
	if what == "wanted" && v.quality[q] {
		if cur := k.loopLevel(q, k.herVals().here); k.herVals().opposite(l, cur) {
			toward := k.herVals().toward(cur)
			if bent != "" && bent != toward {
				k.loopLog("lift", map[string]any{"who": who, "what": what, "quality": q, "level": l, "read": cur,
					"direction": bent, "ignored": "it goes away from fair, against the level wanted", "words": words})
			}
			l, bent = k.herVals().fair, ""
		}
	}
	// under the member (step5-answers.md, O1 / O9): a level on the same side as the reading, or a relative word past
	// fair, is the person's own request, carried by her voice on the device's card as they ask it: no pursuit, and no
	// wish of her rules'. Read fair (O9): theirs. Else a level is its word's way (high: more), and what that way means
	// is her rules' (below): past how it reads is beyond (pursuit relative_beyond), their own request, and their
	// why-question on it ends moot (beyond_unasked: step 5 case 15); where nothing reads, it is how it is for them
	// (relative_unread)
	if what == "wanted" && v.quality[q] && k.member() && (k.herVals().past[bent] != "" || k.herVals().lacked(l)) {
		if cur := k.loopLevel(q, k.herVals().here); cur == k.herVals().fair {
			return k.ownRequest(who, what, q, l, bent, cur, words+" "+heard)
		}
		if bent == "" {
			bent, l = k.herVals().bentPast(l), ""
		}
	}
	// a relative word: a direction, never a level. Her rules say what it means from what is read here
	if what == "wanted" && bent != "" {
		if bent == "enough" && !v.quality[q] { // "that is enough": the one wish standing (localhost, 2026-12-11: refused for no quality)
			_, ends := k.loopStanding()
			if len(ends) == 1 {
				for x := range ends {
					q = x
				}
			}
		}
		if !v.quality[q] {
			return "error", "quality: one of " + strings.Join(v.qs, ", ")
		}
		if !k.knows("toward(") {
			return "error", "level: one of " + strings.Join(v.ls, ", ") + " (this home's rules take no relative word yet)"
		}
		out, _, err := k.loopTold(g, false, nil, fmt.Sprintf("toward(%s,%s)", q, bent))
		if err != nil || out == nil {
			return "done", "Your home's rules could not be asked now: say so, and ask again in a moment."
		}
		felt, beyond := "", ""
		for _, a := range out {
			switch n, x := atomOf(a); {
			case n == "felt" && len(x) == 2 && x[0] == q:
				felt = x[1]
			case n == "beyond" && len(x) == 2 && x[0] == q:
				beyond = x[1]
			}
		}
		k.loopLog("lift", map[string]any{"who": who, "what": what, "quality": q, "direction": bent, "felt": felt, "beyond": beyond, "words": words})
		switch {
		case bent == "enough": // it is right for them as it is: what was felt stands no longer. The wish's end is her
			// rules' (pursuit enough: satisfied, which ends it: pursuitEnd); step 0, M3's half (s-2d98c0b9). The level said
			// goes with the precedence of a level (wave B)
			k.tellLevel(who, q, k.herVals().here, "", 0)
			k.loopShow()
			return "done", fmt.Sprintf("Noted: the %s is right for them as it is now. Nothing more is done for it.", plainWord(q))
		case beyond != "" && k.member(): // their own request (O1): on the device's card, as they ask
			return k.ownRequest(who, what, q, l, bent, beyond, words+" "+heard)
		case beyond != "":
			return "done", fmt.Sprintf("Your home reads the %s as %s here already: %s of it is beyond where its rules bring it. "+
				"Say plainly how it reads, and ask what they feel.", plainWord(q), beyond, bent)
		case felt != "": // the world says again what is fair for this person: to them it is so, whatever is read
			k.tellLevel(who, q, k.herVals().here, felt, levelStands)
			k.loopTellAs(who, "shift_"+q, bent, shiftStands)
		}
		// nothing read here: their word says how it is for them, and that is her rules' too (pursuit relative_unread:
		// felt, above). Step 0, M1 (s-2d98c0b9): the host's own copy of the lacks table is gone
		l = k.herVals().fair
	}
	switch what {
	case "supposed":
		if !v.occ[c] {
			return "error", "occurrence: what you judge to drive it (one of " + strings.Join(v.os, ", ") + "; or unnamed, with called)"
		}
		if e := needQ(true); e != "" {
			return "error", e
		}
		if !k.knows("supposed(") {
			return "done", "Your home's rules take no judgement of yours yet: say it to the person as what you think."
		}
		k.loopTellAs(herModel, supposedRel(c, q), l, supposedStands)
		noted = fmt.Sprintf("your judgement that %s makes the %s %s is kept as a judgement, not as a rule of theirs, for some hours; "+
			"it explains only while that is said to be going on (what=going)", k.wordFor(c), plainWord(q), l)
		if l != k.herVals().fair && k.loopLevel(q, k.herVals().here) == l {
			atoms = append(atoms, whyAtoms(q, l)...)
		}
	case "is":
		if e := needQ(true); e != "" {
			return "error", e
		}
		// What is said can add a trouble, never take a read one away: a sensor's high or low stands against a word.
		if read := k.levels()[q+","+s]; read != "" && read != k.herVals().fair && read != l {
			k.loopLog("lift", map[string]any{"what": what, "quality": q, "level": l, "where": s, "words": words, "against": read})
			return "done", fmt.Sprintf("Your home reads the %s as %s %s, against what was said (%s): the reading stands, and "+
				"nothing was changed. Say plainly that it reads otherwise, and ask what they feel.", plainWord(q), read, whereWord(s), l)
		}
		k.tellLevel(who, q, s, l, levelStands)
		if k.member() && who == thePerson { // the room their words name, for a wish that may follow (memberNamed)
			k.memberStated(q, words+" "+heard, s)
		}
		atoms = append(atoms, fmt.Sprintf("became(%s,%s,%s)", q, s, l))
		if l != k.herVals().fair && (s == k.herVals().here || k.loopLevel(q, k.herVals().here) == l) {
			atoms = append(atoms, whyAtoms(q, l)...)
		}
		noted = fmt.Sprintf("the %s is %s %s", plainWord(q), l, whereWord(s))
	case "why":
		if e := needQ(false); e != "" {
			return "error", e
		}
		// at which level the why is asked is her rules' (qualities why_read, why_fair, why_unread: the home's level, read
		// or said and standing; theirs only where none is): step 0, M7 (s-2d98c0b9). A level their words do not carry
		// is no level of theirs: asked as fair, so only the home's can make it a question
		if !v.level[l] {
			l = k.herVals().fair
		}
		atoms = append(atoms, fmt.Sprintf("asked_why(%s,%s)", q, l))
	case "wanted":
		if e := needQ(true); e != "" {
			return "error", e
		}
		k.loopTellAs(who, "wanted_"+q, l, endStands)
		noted = fmt.Sprintf("the %s is wanted %s here", plainWord(q), l)
		if k.member() && who == thePerson {
			k.memberNamed(q, words+" "+heard, s) // the room their words name (O2): the voice's few and their own
		}
		switch cur := k.loopLevel(q, k.herVals().here); {
		case k.member() && k.memberWish(q, l) != nil && cur != l: // the unit takes it up and finds its ways (member.go)
			atoms = append(atoms, k.memberWish(q, l)...)
			if who == thePerson { // the person's own wish: carried while quiet, its news held (O6, memberTheirs)
				k.loopTellAs(herRules, pursuitRel(keyAsker, "wish", q), "person", pursuitStands)
			}
		case cur == l:
			k.loopShow()
			return "done", fmt.Sprintf("By what your home reads, the %s is %s here already. It stays wanted so: if the person "+
				"feels otherwise, call this with what=is and what they feel.", plainWord(q), l)
		case cur != "" && cur != k.herVals().fair:
			atoms = append(atoms, whyAtoms(q, cur)...)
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
			case s == k.herVals().here:
				atoms = append(atoms, fmt.Sprintf("joined(%s,%s,%s)", c, d, where))
			case where == k.herVals().here:
				atoms = append(atoms, fmt.Sprintf("joined(%s,%s,%s)", d, c, s))
			}
		}
		sort.Strings(atoms)
		k.loopTellAs(who, "going_"+c, s, goingStands)
		k.loopTellAs(who, "coming_"+c, "", 0) // it was coming: it is here
		noted = fmt.Sprintf("%s is going on %s", k.wordFor(c), whereWord(s))
	case "coming":
		if !v.occ[c] {
			return "error", "occurrence: one of " + strings.Join(v.os, ", ")
		}
		k.loopTellAs(who, "coming_"+c, s, comingStands)
		if unsaid {
			atoms = append(atoms, fmt.Sprintf("ahead_unsaid(%s)", c))
		} else {
			atoms = append(atoms, fmt.Sprintf("ahead(%s,%s)", c, s))
		}
		noted = fmt.Sprintf("%s is coming %s", k.wordFor(c), whereWord(s))
	case "over":
		switch {
		case v.occ[c]:
			k.loopTellAs(who, "going_"+c, "", 0)
			k.loopTellAs(who, "coming_"+c, "", 0)
			if v.nameless[c] { // the nameless member is free again, and what was supposed of it gone
				k.loopTellAs(who, "called_"+c, "", 0)
				for _, x := range v.qs {
					k.loopTellAs(herModel, supposedRel(c, x), "", 0)
				}
			}
		case v.quality[q]:
			k.tellLevel(who, q, s, "", 0)
			k.loopTellAs(who, "wanted_"+q, "", 0)
		default:
			return "error", "over: the occurrence that ended, or the quality no longer in question"
		}
		k.loopShow()
		k.loopLog("lift", map[string]any{"what": what, "quality": q, "occurrence": c, "where": s})
		return "done", "Noted: it no longer stands."
	case "other":
		k.loopLog("gap", map[string]any{"words": words, "quality": q, "level": l, "where": s, "occurrence": c})
		return "done", "Your home's rules have no word for this yet: it is recorded for those who write them. Go on by what " +
			"you see, and say what you assumed."
	default:
		return "error", "what: is, wanted, why, going, coming, over, supposed or other"
	}
	if what == "is" || what == "going" || what == "coming" { // what a person says of the place is a round of what she pursues
		atoms = append(atoms, k.pursuitSaid()...)
	}
	atoms = k.knownOnly(k.loopAsks(atoms))
	d := map[string]any{"who": who, "what": what, "quality": q, "level": l, "where": s, "occurrence": c, "words": words, "atoms": atoms}
	if len(atoms) == 0 {
		k.loopShow()
		k.loopLog("lift", d)
		return "done", "Noted: " + noted + ". It stands for a while and is weighed in what is asked next. Nothing else your " +
			"home knows of clashes with it now."
	}
	// a question is no ground to act; anything else said of the place is: what her rules propose then, they do
	// (her search's finding is weighed as the world's own change is: she acts on it by herself unless quiet is asked)
	mine := who != thePerson
	since := int64(0) // what her log holds before the question: the member answers after it (memberSince)
	if k.Log != nil {
		since = k.Log.Last()
	}
	out, got, err := k.loopTold(g, what != "why" && (!mine || k.loopMay()), nil, atoms...)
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
	if what == "wanted" { // a why asked for a wish is the wish's own question (pursueWish raises it), not one of its own
		k.loop.mu.Lock()
		if k.loop.wishing == nil {
			k.loop.wishing = map[string]int{}
		}
		k.loop.wishing[q]++
		k.loop.mu.Unlock()
		defer func() {
			k.loop.mu.Lock()
			if k.loop.wishing[q]--; k.loop.wishing[q] <= 0 {
				delete(k.loop.wishing, q)
			}
			k.loop.mu.Unlock()
		}()
	}
	if what == "why" { // her rules made no question of it: it reads fair here, or nothing is read and theirs is fair
		if !slices.ContainsFunc(out, func(a string) bool { n, x := atomOf(a); return n == "why" && len(x) == 2 && x[0] == q }) {
			fair := slices.Contains(out, "reads_fair("+q+")")
			d["concluded"] = out
			k.loopLog("lift", d)
			return "done", fmt.Sprintf("Your home reads the %s as %s here, so its rules have nothing to explain. Ask the person "+
				"what they notice (too high, too low), then call this again with what=is.", plainWord(q), map[bool]string{false: "not known", true: k.herVals().fair}[fair])
		}
	}
	if unsaid { // where her rules placed what is coming (influence placed): the world keeps it so
		for _, a := range out {
			if n, x := atomOf(a); n == "placed" && len(x) == 2 && x[0] == c && x[1] != s {
				s = x[1]
				k.loopTellAs(who, "coming_"+c, s, comingStands)
				noted = fmt.Sprintf("%s is coming %s", k.wordFor(c), whereWord(s))
			}
		}
		d["where"] = s
	}
	got.task = task
	text = k.loopConcluded(map[bool]string{false: "asked: ", true: "her search found: "}[mine]+strings.Join(atoms, " "), atoms, out, got, mine)
	if mine { // her search asks no person (its goal, loopSearch): it reads on (localhost, 2026-12-11: told to ask the person)
		text = strings.ReplaceAll(text, "ask the person what is going on, look at your home's lines", "read on, and ask no person")
	}
	// an end her director's one step does not reach is her planner's: the whole way, several deeds in order
	if what == "wanted" && !slices.ContainsFunc(out, func(a string) bool { n, _ := atomOf(a); return n == "propose" || n == "suggest" }) {
		if way := k.loopPlan(q, l, !mine); way != "" {
			text += " Their planner looked further than one step. " + way
			d["planned"] = true
		}
	}
	if what == "wanted" { // the wish is taken up: pursued until it is read here, or her rules give it up (pursuit.go)
		helped := slices.ContainsFunc(out, func(a string) bool {
			n, _ := atomOf(a)
			return n == "cause" || n == "carried" || n == "propose" || n == "suggest"
		})
		unit := k.member() && k.memberWish(q, l) != nil
		if !unit {
			k.pursueWish(q, l, k.loopLevel(q, k.herVals().here), helped || d["planned"] == true)
		}
		// taken up: a task of hers acts on it now (pursueAct), so her voice neither asks the person what to do nor does
		// it a second time itself (localhost, 2026-12-14: "Shall I turn on some lights?" while her task switched one on)
		// an idea of hers that waits on the person's word for which one is meant (her link's cannot: 7927da6) is not
		// under way: her voice is not told to say she is on it (nina-controller: never a phrase taken back after)
		onIt := " Tell the person in one sentence that you are on it."
		if len(cannots(got.saids)) > 0 {
			onIt = ""
		}
		if p, ok := k.pursuitOf("wish", q); unit && ok && p.l == l && !mine {
			text = strings.ReplaceAll(text, " It is yours to find out (ask the person what is going on, look at your home's lines), and tell "+
				"them what you find with what=going or what=coming: they ask themselves again then.", "")
			text += " Your home's rules took the wish up and see to it themselves: what is easily taken back they do, what " +
				"would last they ask the person on the screen, and what came of it reaches you as a note." + onIt +
				" Do not ask them what to do, and call no device for it yourself."
		} else if ok && p.l == l && !mine && k.Tasks != nil {
			text = strings.ReplaceAll(text, " It is yours to find out (ask the person what is going on, look at your home's lines), and tell "+
				"them what you find with what=going or what=coming: they ask themselves again then.", "")
			text += " Your home's rules took the wish up: a task of yours is acting on it now, by the way they found, and what " +
				"came of it reaches you as a note." + onIt + " Do not ask them what to do, and call no device for it yourself."
		}
	}
	// what the member answered of its deeds meanwhile, last (A1); a deed not done takes back "you are on it"
	if after, notDone, gone := k.memberSince(since, out); after != "" {
		if notDone {
			text = strings.ReplaceAll(text, " Tell the person in one sentence that you are on it.", "")
		}
		text = k.unsaid(text, got.fired, gone) + after
	}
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
// cannots: what her link could not carry of her ideas for want of which one is meant ((deed, class) → what is missing):
// each waits on the person's word.
func cannots(saids []ontolink.Said) map[[2]string]string {
	out := map[[2]string]string{}
	for _, sd := range saids {
		if sd.Kind == "cannot" {
			out[[2]string{sd.Deed, sd.Class}] = sd.Why
		}
	}
	return out
}

func (k *Core) loopConcluded(why string, asked, out []string, got loopGot, offer bool) string {
	var ideas []string
	type idea struct{ kind, deed, class, atom string }
	var mine []idea
	answered := map[string]bool{} // "quality,level": a cause was found for it (never said: whether a pursuit starts)
	seen := map[string]bool{}
	for _, a := range out {
		if seen[a] || slices.Contains(asked, a) && !isWhy(a) {
			continue
		}
		seen[a] = true
		switch n, x := atomOf(a); {
		case n == "cause" && len(x) == 4, n == "carried" && len(x) == 3:
			answered[x[0]+","+x[1]] = true
		case (n == "propose" || n == "suggest" || n == "guessed") && len(x) == 2 && a != stockProposal:
			mine = append(mine, idea{n, x[0], x[1], a}) // guessed: a suggest her rules held back, as it rests on a guess
		}
	}
	// what they concluded, in their own sentences (docs/design/narration-in-the-loop.md): the rules the question
	// fired, in order; the lines that stand are those of the rules that left a conclusion
	ts := k.loopNarration(got.fired)
	var left []string
	for a := range seen {
		// a pursuit's own count (what a round left of its budget and patience, that it goes on) is its round's to say,
		// to the task that is its body (taskRound): a question that only passed it (a thing said charges a round of
		// every pursuit with no body: pursuitSaid) does not say it. Its end (satisfied, given up, awaits) is said.
		// Localhost, 2026-12-14: "we are about to cook" was answered "That round brought something for the light."
		if n, _ := atomOf(a); n == "go_on" || n == "brought" || n == "budget" || n == "patience" || n == "pursuing" {
			continue
		}
		left = append(left, a)
	}
	said := coneLines(ts, left...)
	path := ""
	if got.task != "" { // her task: the path and its rules, each rule once in the task (loopnarrate.go loopPath)
		path = k.loopPath(got.task, ts, pathKeep(ts, left...))
	}
	held := leftBy(ts, out)
	for _, m := range mine {
		key := m.deed + "," + m.class
		words := fmt.Sprintf("to %s the %s", plainWord(m.deed), plainWord(m.class))
		if chain := chainTo(ts, m.atom); len(chain) > 0 && path == "" { // its reason: the rules that led to it
			words += ", because: " + strings.TrimRight(strings.Join(chain, " "), ". ")
		} else if len(chain) > 0 { // her task has the path: the chain to this idea is its lines, not said twice
			words += " (its reason is the path above)"
		}
		var by *loopRoute // her link carried it out: by which member's verb
		for _, d := range got.did {
			k.loop.mu.Lock()
			for _, r := range k.loop.routes {
				if r.plugin == d.plugin && r.verb == d.verb && r.deed == m.deed {
					r := r
					by = &r
				}
			}
			k.loop.mu.Unlock()
		}
		cannot := ""
		if why, ok := cannots(got.saids)[[2]string{m.deed, m.class}]; ok {
			cannot = firstNonEmpty(plainWord(why), "nothing offers it")
		}
		route := k.loopRoute(m.deed, m.class)
		how := "in her answer"
		switch {
		case by != nil: // done: hers to do, and done by the member's own rules
			words += fmt.Sprintf(". You did it just now yourself (the %s's %s): it was yours to do, and is easily taken back", plainWord(by.plugin), by.verb)
			k.loop.mu.Lock()
			if k.loop.ideas == nil {
				k.loop.ideas = map[string]*loopIdea{}
			}
			k.loop.ideas[key] = &loopIdea{at: k.Cfg.Now(), words: words}
			k.loop.mu.Unlock()
			how = "done"
			if offer {
				how = k.loopSayDone(key, words, why)
			}
		case route == "":
			words += ". Nothing in this home can do it: tell the person the cause, and what they could do themselves"
			if offer {
				how = k.loopOffer(key, words, why)
			}
		default:
			asked := ""
			// the bound on her model's credit is her rules' alone (ontology/pursuit not_on_a_guess: guessed)
			guess := m.kind == "guessed"
			if m.kind == "suggest" && !guess { // a person's to decide: her one question, with its card
				asked = k.loopAskPerson(nil, m.deed, m.class, words, !offer)
			}
			switch {
			case guess: // the bound on her model's credit: a judgement moves no deed that lasts, and asks for none
				words += ". It would last, and the cause rests on your own judgement only: no person is asked for it. Say what " +
					"you think is the cause, as a guess"
				how = "guessed"
			case asked == "asked":
				words += ". It is a person's to decide, and they are being asked now: the question is on your screens; ask it in one sentence, and call nothing for it"
				how = "asked"
			case asked != "":
				how = asked // offered before, or her rules settled it at once (dropped, refused)
			case m.kind == "suggest":
				words += ". It is for a person to decide; on their yes, " + route
			case strings.HasPrefix(cannot, "there is no "): // the room where it was read has none (inRooms)
				words += ". They would do it themselves where it was read, and cannot: " + cannot + ". If the person names " +
					"another, on their word, " + route
			case cannot != "":
				words += ". They would do it themselves and cannot tell which is meant (" + cannot + "); on the person's word, " + route
			default:
				words += ". It is easily taken back; on the person's yes, " + route
			}
			switch {
			case asked != "" || guess:
			case offer:
				how = k.loopOffer(key, words, why)
			default:
				k.loop.mu.Lock()
				if k.loop.ideas == nil {
					k.loop.ideas = map[string]*loopIdea{}
				}
				k.loop.ideas[key] = &loopIdea{at: k.Cfg.Now(), open: true, words: words}
				k.loop.mu.Unlock()
			}
		}
		k.loopLog("idea", map[string]any{"deed": m.deed, "class": m.class, "kind": m.kind, "why": why, "how": how})
		ideas = append(ideas, words)
	}
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	if k.loop.holds == nil {
		k.loop.holds = map[string]float64{}
	}
	if k.loop.holdOn == nil {
		k.loop.holdOn = map[string]string{}
	}
	var kept []told
	for _, t := range held {
		if t.rule != "" && k.gate != nil && k.gate.L.Sentence != nil {
			kept = append(kept, t) // a statement in the world, by her rules (loopnarrate.go), after her loop's lock
			continue
		}
		k.loop.holds[t.line] = now + holdStands
		if t.q != "" { // true only while its quality here is at its level
			k.loop.holdOn[t.line] = t.q + "," + t.l
		}
	}
	for on := range answered { // a cause of it known: her stopped search's line says no longer that nothing explains
		q, _, _ := strings.Cut(on, ",") // it (claudia's pass 2)
		k.dropStuck(q)
	}
	k.loop.mu.Unlock()
	for _, t := range kept {
		k.loopConclude(t, holdStands)
	}
	k.loopShow()
	var b []string
	if path != "" {
		b = append(b, "What your home's rules did with it:\n"+path+"\nWhat rests on a person's word or on your own judgement is not known for certain.\n")
	} else if len(said) > 0 {
		b = append(b, "What your home's rules concluded, in their own words, in the order they came: "+strings.Join(said, " ")+
			" Say what of it bears on this in your own words; what rests on a person's word or on your own judgement is "+
			"not known for certain.")
	}
	for _, i := range ideas {
		if strings.Contains(i, "on the person's yes") || strings.Contains(i, "on their yes") {
			i += ". Offer it to the person in a sentence with the reason; do nothing before they say yes"
		}
		b = append(b, "Their own idea: "+i+".")
	}
	// each question asked, or raised by her rules (qualities notice, miss, over: a level amiss is a question):
	// answered, it stands no longer; not answered, it stands and is asked again with what is new. Step 0, M14
	// (s-2d98c0b9): which level is a question is her rules' (amiss), not the host's own why on every edge
	questions := slices.Clone(asked)
	for _, a := range out {
		if n, x := atomOf(a); n == "why" && len(x) == 2 && !slices.Contains(questions, a) {
			questions = append(questions, a)
		}
	}
	for _, a := range questions {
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
		k.loop.mu.Lock()
		wished := k.loop.wishing[x[0]] > 0
		k.loop.mu.Unlock()
		if !was && !wished { // her rules cannot say: a pursuit of its own, whose body is one of her tasks, reading only (pursuit.go)
			go k.pursue("question", x[0], x[1], map[bool]string{true: "rules", false: "person"}[offer])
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
	if k.newsHeld() {
		k.keepNote("idea "+key, note)
		return "kept"
	}
	k.View.Say("rules", "info", note)
	return "said"
}

func (k *Core) loopSayKept(why string) {
	if k.quietNow() || k.View == nil || k.voiceDown() { // still kept (somebody away is told when they come in)
		return
	}
	k.loop.mu.Lock()
	kept := k.loop.kept
	k.loop.kept = nil
	dropped := k.loop.keptDropped
	k.loop.keptDropped = 0
	k.loop.mu.Unlock()
	if len(kept) == 0 {
		return
	}
	if len(kept) == 1 && dropped == 0 {
		k.View.Say("rules", "info", kept[0].note)
		k.loopLog("idea", map[string]any{"how": "said", "kept": true, "why": why})
		return
	}
	// one digest: what her rules did and found meanwhile, oldest first (design/ontology/sensing-and-query.md, back online)
	var b strings.Builder
	fmt.Fprintf(&b, "While you could not speak (%s), your home's rules went on. Here is what they kept for the person, "+
		"oldest first; tell it in a few sentences, the most important first, and do nothing for any of it before the "+
		"person says so:", why)
	for i, n := range kept {
		fmt.Fprintf(&b, "\n%d. %s", i+1, n.note)
	}
	if dropped > 0 {
		fmt.Fprintf(&b, "\n(%d older ones were dropped: there were too many.)", dropped)
	}
	k.View.Say("rules", "info", b.String())
	k.loopLog("idea", map[string]any{"how": "said", "kept": len(kept), "dropped": dropped, "why": why, "digest": true})
}

// keptMax: the most notes kept for the person; past it the oldest is dropped (bounded, through any outage).
const keptMax = 20

// keptNote: a note kept for the person, by its key (a newer note of the same key takes the older one's place).
type keptNote struct{ key, note string }

// keepNote: a note kept to be said later, coalesced by key and bounded.
func (k *Core) keepNote(key, note string) {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	k.loop.kept = slices.DeleteFunc(k.loop.kept, func(n keptNote) bool { return n.key == key })
	k.loop.kept = append(k.loop.kept, keptNote{key, note})
	if over := len(k.loop.kept) - keptMax; over > 0 {
		k.loop.kept = k.loop.kept[over:]
		k.loop.keptDropped += over
	}
}

// newsHeld: what her rules have for the person waits: nobody is there, quiet is asked, she has no screen or voice, or
// her voice's model is out of reach (the network down: said as one digest when it is back).
func (k *Core) newsHeld() bool {
	k.mu.Lock()
	nobody := k.presenceSeen && !k.presence.Present
	k.mu.Unlock()
	return nobody || k.quietNow() || k.View == nil || k.voiceDown()
}

// loopSay: what the link has for her voice (a suggestion, an alert, a proposal nothing can carry out). An alert is
// said now, whoever was considering. While she is considering, the rest comes back with the conclusions (loopGot);
// told at another time, a suggestion is her question to the person (apart from the link's lock: her rules are asked).
func (k *Core) loopSay(s ontolink.Said) {
	k.loop.mu.Lock()
	lifting := k.loop.lifting > 0
	if lifting && s.Kind != "alert" {
		k.loop.got.saids = append(k.loop.got.saids, s)
	}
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
		go func() {
			how := k.loopAskPerson(nil, s.Deed, s.Class, words, false)
			if how == "" {
				if route := k.loopRoute(s.Deed, s.Class); route != "" {
					words += ". It is for a person to decide; on their yes, " + route
				}
				how = k.loopOffer(s.Deed+","+s.Class, words, "a suggestion")
			}
			k.loopLog("said", map[string]any{"kind": s.Kind, "deed": s.Deed, "class": s.Class, "why": s.Why, "because": s.Because, "how": how})
		}()
		return
	}
	k.loopLog("said", map[string]any{"kind": s.Kind, "deed": s.Deed, "class": s.Class, "why": s.Why, "because": s.Because, "how": how})
}

func (k *Core) loopAlert(because []string) string {
	words := plainWord(strings.Join(because, " "))
	now := k.Cfg.Now()
	if k.againRules() { // said once in its span: her rules' (again.go), so said whenever they conclude it
		return k.loopAlertSay(words)
	}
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
	return k.loopAlertSay(words)
}

func (k *Core) loopAlertSay(words string) string {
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

// loopPlanAtoms: the home's levels as her planner is given them, with what was said of the place laid over them as
// for her director (loopWorld), and what was said to be coming in the planner's own terms (as what she reads to be
// coming is: coming.go). So her planner plans from the same world her rules reason in.
func (k *Core) loopPlanAtoms(levels []string) []string {
	var out []string
	for _, a := range k.loopWorld(levels) {
		switch n, x := atomOf(a); {
		case n == "level_is":
			out = append(out, a)
		case n == "coming" && len(x) == 1:
			if r, ok := k.planRowOf(x[0]); ok && r.Plan != "" {
				out = append(out, r.Plan+"("+x[0]+")")
			}
		}
	}
	return out
}

// loopPlan: what a person wants here and one deed of her rules does not bring: her planner is asked for the whole
// way from how the home is now ("" no planner here, already so, no way, or the wish goes beyond the level that is
// right: her planner brings a quality to fair and no further). asking: in a person's turn several ways are theirs to
// choose, on the card her plans use.
func (k *Core) loopPlan(q, l string, asking bool) string {
	cur := k.loopLevel(q, k.herVals().here)
	if k.planner == nil || cur == "" || cur == k.herVals().fair || l == cur {
		return ""
	}
	role := k.asksAs()
	k.planMu.Lock()
	r, err := k.planner.Ask(k.planWorld(), plan.Question{Want: q + " fair here", As: role})
	k.planMu.Unlock()
	d := map[string]any{"quality": q, "wanted": l, "as": role}
	if err != nil {
		d["refused"] = err.Error()
		k.loopLog("planned", d)
		return ""
	}
	d["goal"], d["plans"], d["already"] = r.Goal, len(r.Plans), r.Already
	k.loopLog("planned", d)
	if r.Already || len(r.Plans) == 0 {
		return ""
	}
	text := r.Brief()
	if h := stepsHow(r.Plans, k.stepTools()); h != "" {
		text += "\n" + h
	}
	if asking && k.offerWays(r, role) {
		text += "\nThese ways are now an open choice for the person: ask which they want, each way in the words you are given, " +
			"and give their answer with choose. Take no step of any way before they have chosen."
	}
	return text
}

// loopSearch: her rules have a question and nobody is there to answer it (why is it so: nothing they know to be
// going on or coming explains a level that was read). One of her tasks looks. It is started with the force of a
// question, so every deed it would name is left by her agency, a home tool's and a plugin's alike (core.go's tool,
// JudgeDeedAs): it can read and nothing else. What it finds it says with consider, as her search's word and not a
// person's, and her rules ask themselves again with it: the recursion closed with nobody in it. One search a question
// while it stands (the caller), and no more than one in searchAgain.
func (k *Core) loopSearch(q, l string) {
	if k.Tasks == nil {
		return
	}
	if k.pursuitWaits("question", q, l) { // the model is out of reach: suspended, not charged (pursuit.go)
		return
	}
	now := k.Cfg.Now()
	k.loop.mu.Lock()
	if k.loop.searched != 0 && now-k.loop.searched < searchAgain {
		// not now, but not dropped: a question taken up inside the window (a wish's own, raised a minute after another
		// search stopped) stood with its budget and nothing looked (localhost, 2026-12-11). It is looked into when the
		// window ends, if it still stands and nothing of hers looks into it by then.
		key := q + "," + l
		if k.loop.deferred == nil {
			k.loop.deferred = map[string]bool{}
		}
		if !k.loop.deferred[key] {
			k.loop.deferred[key] = true
			wait := time.Duration((searchAgain - (now - k.loop.searched)) * float64(time.Second))
			k.loopLog("search", map[string]any{"quality": q, "level": l, "deferred": wait.Round(time.Second).String()})
			time.AfterFunc(wait, func() {
				k.loop.mu.Lock()
				delete(k.loop.deferred, key)
				busy := false
				for _, run := range k.loop.running {
					busy = busy || run.aim == "question" && run.q == q && !run.closing
				}
				k.loop.mu.Unlock()
				if p, ok := k.pursuitOf("question", q); ok && p.l == l && !busy {
					k.loopSearch(q, l)
				}
			})
		}
		k.loop.mu.Unlock()
		return
	}
	k.loop.searched = now
	k.loop.mu.Unlock()
	goal := fmt.Sprintf("Your home's rules have a question, and nobody is there to answer it: why is the %s %s here? Nothing they "+
		"know to be going on or coming explains it. Find out by reading only: the home as its own model has it (home_read), the calendar, the "+
		"forecast, her lists, what you remember of this hour on other days. Change nothing, show nothing, send nothing, and ask "+
		"no person. Tell them each thing you find that is going on or coming with the tool consider (what=going or what=coming, "+
		"with its occurrence; what=is for a level you read somewhere else; what=supposed for your own judgement that something "+
		"going on drives it, when no class of theirs covers it): they ask themselves again with it. They count your steps: a step "+
		"counts when it tells them something new, and they say after each what is left. End with one line: what you found, or "+
		"that nothing explains it.", plainWord(q), l)
	// reading: beside the force (which leaves every deed her rules are asked about), the task is given no tool her
	// rules are not asked about: her screen, her memory's writing, what she keeps in mind (tasks.WithReading)
	ctx := tasks.WithReading(context.WithValue(dialoguegate.WithForce(context.Background(), "question"), loopSearching{}, true))
	t := k.Tasks.DelegateContext(ctx, goal, tasks.Quiet)
	k.pursuitBody(t.ID, "question", q, l, t.Done)
	k.loopLog("search", map[string]any{"quality": q, "level": l, "task": t.ID})
	go func() {
		<-t.Done
		d := map[string]any{"quality": q, "level": l, "task": t.ID, "result": t.Result, "turns": t.Turns, "calls": t.Calls}
		if t.Err != nil {
			d["error"] = t.Err.Error()
		}
		k.loopLog("searched", d)
		k.pursuitFailed("question", q, l, t.Err)
	}()
}

// loopShow: one context line of what stands: what was said, what is wanted, what her rules hold, her open ideas.
// Expired things fall out here (the home's beat calls it).
func (k *Core) loopShow() {
	if k.View == nil {
		return
	}
	now := k.Cfg.Now()
	var said, held, open []string
	stands, ends := k.loopStanding()
	for _, a := range stands {
		switch n, x := atomOf(a); {
		case n == "level_is" && len(x) == 3:
			said = append(said, fmt.Sprintf("the %s is %s %s", plainWord(x[0]), x[2], whereWord(x[1])))
		case n == "at" && len(x) == 2:
			said = append(said, fmt.Sprintf("%s is going on %s", k.wordFor(x[0]), whereWord(x[1]))) // the person's word (localhost: "unnamed a")
		case n == "coming" && len(x) == 1:
			said = append(said, k.wordFor(x[0])+" is coming")
		}
	}
	for q, l := range ends {
		said = append(said, fmt.Sprintf("the %s is wanted %s here", plainWord(q), l))
	}
	// the levels here as her rules are given them (loopLevel: a read high or low, else what was said, else what is
	// read), before her loop's lock: a line about a level that moved stands no longer
	levels := map[string]string{}
	k.loop.mu.Lock()
	for _, on := range k.loop.holdOn {
		levels[strings.SplitN(on, ",", 2)[0]] = ""
	}
	k.loop.mu.Unlock()
	for q := range levels {
		levels[q] = k.loopLevel(q, k.herVals().here)
	}
	k.loop.mu.Lock()
	for l, until := range k.loop.holds {
		on := strings.SplitN(k.loop.holdOn[l], ",", 2)
		moved := len(on) == 2 && levels[on[0]] != "" && levels[on[0]] != on[1]
		if until <= now || moved { // "high because of the cooking" after it read fair (claudia, 2026-12-11)
			delete(k.loop.holds, l)
			delete(k.loop.holdOn, l)
			continue
		}
		held = append(held, l)
	}
	k.loop.mu.Unlock()
	held = append(held, k.loopConclusions()...) // her rules' conclusions, from the world (loopnarrate.go)
	k.loop.mu.Lock()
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

// opposite: two levels on either side of fair (low and high).
