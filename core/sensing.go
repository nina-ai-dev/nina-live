package core

// Sensing: the semantic world tells her rules what changed; nobody looks (design/ontology/sensing-and-query.md, the
// user, 2026-12-11). The world's board quantizes each member's beliefs into level atoms and, at each settle, gives
// the do-lines that bring them to now (semworld Board.Lines, spec 16 §4: "-damp(low, r3) 1", "+damp(high, r3) 1";
// none when nothing changed). Those lines are the way in: they are applied to a copy of the members' atoms kept here,
// only the qualities a changed member carries are read again (the ontology's carriers), and a level that moved is an
// edge for her rules. The edges go through a port of one slot per key: the world's update never waits for her rules,
// a burst is coalesced to the newest level per key, and her rules are told on their own goroutine.
//
// Non-functional (the user, 2026-12-11: "imagine that network is down, but rules and automation still have to fire"):
// nothing on this path asks a model. The world, the port and her rules are local; what needs a model (a pursuit's
// body, the voice) waits for it (pursuit.go: suspended, not charged).

import (
	"context"
	"sort"
	"strings"
	"sync"
)

// sensing is the port from the world's settle to her rules.
type sensing struct {
	mu      sync.Mutex
	atoms   map[string]map[string]bool // member → its level atoms now (canonical: no spaces), as the do-lines brought them
	primed  bool                       // the members' atoms were read once at the start (the first settle)
	pending map[string]string          // "quality,sphere" → its level, not yet told (the newest wins)
	signal  chan struct{}              // one slot: something is pending
	byMem   map[string][]int           // member → the carriers it feeds (indexes into k.carriers)
	told    int                        // edges told to her rules (a test's count)
	settles int                        // settles that changed something she carries (a test's count)
}

// canonical: an atom as the runtime spells it ("damp(high, r3)" → "damp(high,r3)").
func canonical(a string) string { return strings.ReplaceAll(a, " ", "") }

// senseInit: the port, ready before the world's first settle. Under no lock of the world.
func (k *Core) senseInit() {
	k.sense.mu.Lock()
	defer k.sense.mu.Unlock()
	k.sense.atoms = map[string]map[string]bool{}
	k.sense.pending = map[string]string{}
	k.sense.signal = make(chan struct{}, 1)
	k.sense.byMem = map[string][]int{}
	for i, c := range k.carriers {
		k.sense.byMem[c.Reads.Member] = append(k.sense.byMem[c.Reads.Member], i)
	}
}

// senseLines: a settle's do-lines (Out.Lines), from the world's update (its OnOut, under the world's own lock: this
// reads nothing of the world and never blocks). The changed qualities are put in the port.
//
// Lock order: the world's w.mu (OnOut) → k.sense.mu → the home's h.W (the prime's one read, through read). Nothing
// may take k.sense.mu while holding h.W.
func (k *Core) senseLines(lines map[string][]string, read func(member string) map[string]bool) {
	if len(k.carriers) == 0 || k.sense.signal == nil {
		return
	}
	k.sense.mu.Lock()
	if !k.sense.primed { // once: what each member holds before its first change (a do-line brings only changes)
		for m := range k.sense.byMem {
			got := map[string]bool{}
			for a, ok := range read(m) {
				if ok {
					got[canonical(a)] = true
				}
			}
			k.sense.atoms[m] = got
		}
		k.sense.primed = true
	}
	var touched []string
	for m, ls := range lines {
		if len(ls) == 0 || k.sense.byMem[m] == nil {
			continue
		}
		atoms := k.sense.atoms[m]
		if atoms == nil {
			atoms = map[string]bool{}
			k.sense.atoms[m] = atoms
		}
		for _, l := range ls {
			l = strings.TrimSuffix(strings.TrimSpace(l), " 1")
			switch {
			case strings.HasPrefix(l, "+"):
				atoms[canonical(l[1:])] = true
			case strings.HasPrefix(l, "-"):
				delete(atoms, canonical(l[1:]))
			}
		}
		touched = append(touched, m)
	}
	if len(touched) == 0 {
		k.sense.mu.Unlock()
		return
	}
	k.sense.settles++
	keys := map[string]bool{}
	for _, m := range touched {
		for _, i := range k.sense.byMem[m] {
			keys[k.carriers[i].Quality+","+k.carriers[i].Sphere] = true
		}
	}
	for key := range keys {
		if l := k.senseLevel(key); l != "" {
			k.sense.pending[key] = l
		} // not known now: nothing pending; the last known level is kept (levelEdges)
	}
	k.sense.mu.Unlock()
	select {
	case k.sense.signal <- struct{}{}:
	default: // already signalled: what is pending is told together
	}
}

// senseLevel: one quality's level from the members' atoms kept here, as levels() reads it from the world (two rows
// for one quality: high, then low, wins). Under k.sense.mu.
func (k *Core) senseLevel(key string) string {
	out := ""
	for _, c := range k.carriers {
		if c.Quality+","+c.Sphere != key {
			continue
		}
		if l := levelOf(c, k.sense.atoms[c.Reads.Member]); l != "" && (out == "" || l == "high" || out == "fair") {
			out = l
		}
	}
	return out
}

// senseRun tells her rules what the port holds, on its own goroutine, until ctx ends. Her rules' beat is theirs: the
// world's update has gone on meanwhile, and what came in the meantime is told with it.
func (k *Core) senseRun(ctx context.Context) {
	if k.sense.signal == nil {
		return
	}
	k.levelSeed()
	for {
		select {
		case <-ctx.Done():
			return
		case <-k.sense.signal:
		}
		if k.member() { // under rules.keep a reading and a done are told in one order (member.go memberDue)
			k.mbr.edgeMu.Lock()
			k.tellEdgesNow(k.senseTake())
			k.mbr.edgeMu.Unlock()
			continue
		}
		k.tellEdges(k.senseTake())
	}
}

// senseTake: the edges of what the port holds now, taken from it.
func (k *Core) senseTake() []string {
	k.sense.mu.Lock()
	now := k.sense.pending
	k.sense.pending = map[string]string{}
	k.sense.mu.Unlock()
	keys := make([]string, 0, len(now))
	for key := range now {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	edges := k.levelEdges(now, keys)
	k.sense.mu.Lock()
	k.sense.told += len(edges)
	k.sense.mu.Unlock()
	return edges
}
