package core

// The home's levels for her rules (ontology-alignment step 5: readings by quality). Her ontology speaks of a quality
// in a sphere at a level (level_is(humidity,here,high)); the home's world has them as its members' levels (comfort's
// heat, chill and damp of a room, air's outside, the lights' presence), whoever's device they come from. The table
// between the two is the ontology's own (nina-narratives ontology/provides.yaml, carriers, each row's reads:), so a
// quality gets a way in by a row there, not by code here. What is read is given to her director with each question
// (a reading: level_is), told to it when it changes (an edge: became), and is what her planner plans from. "Here" is
// the home: she does not know which room she is in, so a level holds here when it holds in any room, high before
// low. A level the world does not know is no atom at all.

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"

	"gopkg.in/yaml.v3"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// carrier is one way a quality's level gets in: a member's level atoms that mean high, low or fair.
type carrier struct {
	Quality string `yaml:"quality"`
	Sphere  string `yaml:"sphere"`
	Reads   struct {
		Member string            `yaml:"member"`
		High   map[string]string `yaml:"high"` // the member's level pred → its name that means high (heat: warm)
		Low    map[string]string `yaml:"low"`
		Fair   map[string]string `yaml:"fair"` // every one of these holds: fair
	} `yaml:"reads"`
}

// readCarriers reads the ontology's table (none: no levels read, and nothing said of it: an ontology before step 5).
func readCarriers(ontology string) []carrier {
	if ontology == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(ontology, "provides.yaml"))
	if err != nil {
		return nil
	}
	var t struct {
		Carriers []carrier `yaml:"carriers"`
	}
	if yaml.Unmarshal(b, &t) != nil {
		return nil
	}
	var out []carrier
	for _, c := range t.Carriers {
		if c.Quality != "" && c.Sphere != "" && c.Reads.Member != "" {
			out = append(out, c)
		}
	}
	return out
}

// levelOf reads one carrier from a member's level atoms (atom → holds; "heat(warm,r1)"): high if a high atom holds
// at any key, else low likewise, else fair if each fair pred holds at some key and at no key anything else is known
// against it; "" not known.
func levelOf(c carrier, atoms map[string]bool) string {
	holds := func(want map[string]string) (any bool) {
		for pred, name := range want {
			for a, ok := range atoms {
				if ok && strings.HasPrefix(a, pred+"("+name+",") || ok && a == pred+"("+name+")" {
					return true
				}
			}
		}
		return false
	}
	if holds(c.Reads.High) {
		return "high"
	}
	if holds(c.Reads.Low) {
		return "low"
	}
	if len(c.Reads.Fair) == 0 {
		return ""
	}
	for pred, name := range c.Reads.Fair {
		if !holds(map[string]string{pred: name}) {
			return ""
		}
	}
	return "fair"
}

// roomsAt: the keys (her map's rooms) where a carrier reads the level: high or low where one of its atoms holds there;
// fair where all its fair atoms hold there. The place of the evidence, so that her own deed acts where the reading
// moved (the user, 2026-12-11; design/ontology/sensing-and-query.md, decision 4).
func roomsAt(c carrier, atoms map[string]bool, level, fair string) []string {
	want := map[string]map[string]string{"high": c.Reads.High, "low": c.Reads.Low, "fair": c.Reads.Fair}[level]
	if len(want) == 0 {
		return nil
	}
	count := map[string]int{}
	for pred, name := range want {
		for a, ok := range atoms {
			if !ok || !strings.HasPrefix(a, pred+"("+name+",") {
				continue
			}
			count[strings.TrimSuffix(strings.TrimPrefix(a, pred+"("+name+","), ")")]++
		}
	}
	var out []string
	for key, n := range count {
		if level != fair || n == len(want) {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// edgeFrame: what travels beside an edge's atoms: the rooms where its level was read, and the world's own lines for
// the quality there (with their confidence and age).
type edgeFrame struct{ rooms, words []string }

func (k *Core) edgeFrameOf(e string) (f edgeFrame) {
	_, x := atomOf(e)
	if len(x) != 3 || x[1] != k.herVals().here || k.World == nil || k.World.Dom == nil {
		return
	}
	f.rooms = k.levelRooms(x[0], x[1], x[2])
	want := map[string]bool{}
	for _, r := range f.rooms {
		want[r+"."+x[0]] = true
	}
	for _, l := range k.World.Dom.Lines(k.Cfg.Now()) {
		if want[l.Key] {
			f.words = append(f.words, ages.ReplaceAllString(l.Text, ageWord(l.Age)))
		}
	}
	sort.Strings(f.words)
	return
}

// levelRooms: the rooms where the quality reads the level now (its carriers of that sphere).
func (k *Core) levelRooms(quality, sphere, level string) []string {
	if k.World == nil {
		return nil
	}
	h := k.World.Dom
	h.World().Lock()
	defer h.World().Unlock()
	var out []string
	for _, c := range k.carriers {
		if c.Quality == quality && c.Sphere == sphere {
			out = append(out, roomsAt(c, h.Board().LevelAtoms(c.Reads.Member), level, k.herVals().fair)...)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// levels: the home's levels now, "quality,sphere" → level (the known ones).
func (k *Core) levels() map[string]string {
	out := map[string]string{}
	if k.World == nil || len(k.carriers) == 0 {
		return out
	}
	h := k.World.Dom
	h.World().Lock()
	defer h.World().Unlock()
	byMember := map[string]map[string]bool{}
	for _, c := range k.carriers {
		atoms, ok := byMember[c.Reads.Member]
		if !ok {
			atoms = h.Board().LevelAtoms(c.Reads.Member)
			byMember[c.Reads.Member] = atoms
		}
		if l := levelOf(c, atoms); l != "" {
			key := c.Quality + "," + c.Sphere
			if was := out[key]; was == "" || l == "high" || was == "fair" { // two rows for one quality: high, then low, wins
				out[key] = l
			}
		}
	}
	return out
}

// levelAtoms: the levels as her ontology's readings, sorted.
func (k *Core) levelAtoms() []string {
	var out []string
	for key, l := range k.levels() {
		out = append(out, "level_is("+key+","+l+")")
	}
	sort.Strings(out)
	return out
}

// tellLevels: a level that changed since the last look is an edge for her rules (became). The first look tells
// nothing, nor does a level that was not known before: what was so before she started, or before its sensor was
// first read, has not just become so. The world's push (core/sensing.go) is the way in now; this whole look stays for
// tests only (levels are read from the world: a home with no world has none to tell).
func (k *Core) tellLevels() {
	if k.gate == nil || len(k.carriers) == 0 {
		return
	}
	k.tellEdges(k.levelEdges(k.levels(), nil))
}

// levelEdges: the levels now (of the keys given; nil: of all) against the last known ones, which are kept through a
// spell of not knowing: a reading that rises slowly passes a borderline where the level is not known, and fair,
// unknown, high is still an edge (localhost, 2026-12-11: humidity rose from 41 to 79 % and no edge was told). The
// first look tells nothing.
func (k *Core) levelEdges(now map[string]string, keys []string) []string {
	k.levelMu.Lock()
	was := k.levelWas
	first := was == nil
	if first {
		k.levelWas = map[string]string{}
	}
	if keys == nil {
		for key := range now {
			keys = append(keys, key)
		}
		for key := range was {
			keys = append(keys, key)
		}
	}
	var edges []string
	for _, key := range keys {
		l, w := now[key], k.levelWas[key]
		if l == "" {
			continue // not known now: the last known level is kept
		}
		if !first && w != "" && w != l { // known before and other now: a level that only became known has not changed
			edges = append(edges, "became("+key+","+l+")")
			if k.levelMoved == nil {
				k.levelMoved = map[string]float64{}
			}
			k.levelMoved[key] = k.Cfg.Now()
		}
		k.levelWas[key] = l
	}
	k.levelMu.Unlock()
	sort.Strings(edges)
	return slices.Compact(edges)
}

// levelSeed is her start's look: the levels the world already knows (put back from her log at a restart) are her last
// known ones, and tell nothing. The world sends a do-line only when a level changes, so without it the first change
// after a restart was her first look and was not told (step 5 case 21: the kitchen dried after her restart, and her
// rules were never told; the said "high" stood). A look already taken is kept: this one never replaces it.
func (k *Core) levelSeed() {
	now := k.levels()
	k.levelMu.Lock()
	defer k.levelMu.Unlock()
	if k.levelWas != nil {
		return
	}
	k.levelWas = map[string]string{}
	for key, l := range now {
		if l != "" {
			k.levelWas[key] = l
		}
	}
}

// tellEdges: each edge told to her rules, with the question the loop asks of every change.
func (k *Core) tellEdges(edges []string) {
	g := k.gate
	if g == nil || len(edges) == 0 {
		return
	}
	// Each edge's frame, taken now (the version her rules will see: a newer reading is the next edge): where it moved
	// and the world's own words for it there (the nina-controller's review, 2026-12-11: words travel beside the atoms
	// under the edge's key; the host never makes words back out of atoms).
	frames := map[string]edgeFrame{}
	for _, e := range edges {
		frames[e] = k.edgeFrameOf(e)
	}
	go k.tellFramed(edges, frames) // her rules' beat is not this one's to wait for; each edge told with the home held (stock.go: considerHeld)
}

// tellEdgesNow: tellEdges, answered before it returns (under rules.keep, in one order with a done: member.go).
func (k *Core) tellEdgesNow(edges []string) {
	if k.gate == nil || len(edges) == 0 {
		return
	}
	frames := map[string]edgeFrame{}
	for _, e := range edges {
		frames[e] = k.edgeFrameOf(e)
	}
	k.tellFramed(edges, frames)
}

// tellFramed: each edge told with its frame, in order.
func (k *Core) tellFramed(edges []string, frames map[string]edgeFrame) {
	g := k.gate
	for _, e := range edges {
		// The edge, and with it the question the loop asks of every change (core/loop.go): why is it so here, when
		// it is not fair here; and the end a person wanted for it, when it is not reached. What her rules conclude
		// is hers to offer: nothing of hers is carried out before a yes.
		atoms := []string{e}
		if _, x := atomOf(e); len(x) == 3 && k.wordRules() { // a reading that moved: newer than a person's word about it
			atoms = append(atoms, "read_anew("+x[0]+","+x[1]+")")
		}
		if _, x := atomOf(e); len(x) == 3 {
			q, s, l := x[0], x[1], x[2]
			switch m := k.loopEnd(q); {
			case s != k.herVals().here || m == "":
			case m == l:
				k.loopReached(q, l) // the level a person wanted is read here now
			case l == k.herVals().fair:
				atoms = append(atoms, "below("+q+","+m+")")
			}
		}
		if _, x := atomOf(e); len(x) == 3 && x[1] == k.herVals().here { // a level read anew here: a round of the wish for it
			atoms = append(atoms, k.pursuitEdge(x[0])...)
		}
		atoms = k.knownOnly(k.loopAsks(atoms))
		fr := frames[e]
		var f ontolink.Frame // where the reading moved: her own deed acts there (loopCarry)
		if len(fr.rooms) > 0 {
			f = ontolink.Frame{"room": strings.Join(fr.rooms, ",")}
		}
		out, got, err := k.loopTold(g, k.loopMay(), f, atoms...)
		d := map[string]any{"edge": e, "asked": atoms, "concluded": out}
		if f != nil {
			d["room"], d["words"] = f["room"], fr.words
		}
		if err != nil {
			d["error"] = err.Error()
		}
		k.Log.Append(k.Cfg.Now(), "ontology", "level", "", "", d, 1)
		if err == nil && out != nil {
			t, _ := dagent.ParseTerm(e) // became(Q,S,L): "the Q S L now"
			why := "the " + strings.Join(t.Args, " ") + " now"
			if len(fr.words) > 0 { // the world's words, as it worded the reading (read, not said)
				why = "the home read: " + strings.Join(fr.words, "; ")
			}
			k.loopConcluded(why, atoms, out, got, true)
		}
	}
}

// planWorld: what her planner plans from: what her director holds, the home's levels, the supplies' stock and what is
// planned for today, now.
func (k *Core) planWorld() []string {
	var world []string
	if k.Home != nil {
		world = k.Home.DirectorHolds()
	}
	// the levels with what was said of the place laid over them, and what was said to be coming (core/loop.go)
	for _, a := range append(append(k.loopPlanAtoms(k.levelAtoms()), k.stockAtoms()...), k.comingPlanAtoms()...) {
		if !slices.Contains(world, a) {
			world = append(world, a)
		}
	}
	return world
}

// levelMovedSince: the read level of "quality,sphere" changed after at (a person's word said then is older than it).
func (k *Core) levelMovedSince(key string, at float64) bool {
	k.levelMu.Lock()
	defer k.levelMu.Unlock()
	return k.levelMoved[key] > at
}
