package core

// Her again-guards under rules.keep (wave B; nina-controller's steps/waveb-guards-answers.md): what she says once in a
// span is her rules' (nina-narratives ontology/behavior/again), not a map of her host's. Her rules keep a token for
// what was said (alerted(C, Q, L)); her host stamps when it first saw the token, in the same store as the member's
// receipts (her world's statements about the place, by her rules), and when its span is over tells the edge that ends
// it (again_alert(C, Q, L)), in a question of its own. A token found with no stamp (after an upgrade, or a stamp
// lost) is stamped then: a guard lengthens, never shortens. Off the switch, the host's maps guard as before
// (loop.go loopAlert).

import (
	"strconv"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
)

// againDefault: the minutes of each again-span her rules name (behavior/again facts.llp again_after), when rules.spans
// gives none: as her host's maps had them (alertAgain 10 min, ideaAgain 2 h).
var againDefault = map[string]float64{"ten_minutes": 10, "two_hours": 120}

// againEdge: the edge her host tells when an alert's span is over, again_alert(C, Q, L); its stamp is told of the place
// under the same term, its value when the token was first seen.
const againEdge = "again_alert"

type againHost struct {
	beat  sync.Mutex
	mu    sync.Mutex
	spans map[string]string // a guard (alerts, ideas) → its span word
}

// againRules: her rules guard what is said again (rules.keep, and an ontology with the again unit).
func (k *Core) againRules() bool { return k.Cfg.RulesKeep && k.knows("alerted(") }

// againSpan: a guard's span in seconds (0: her ontology names none).
func (k *Core) againSpan(guard string) float64 {
	k.again.mu.Lock()
	if k.again.spans == nil {
		k.again.spans = map[string]string{}
		for _, r := range k.herRows().Row("again_after") { // guard, span (her port)
			if len(r) == 2 {
				k.again.spans[r[0]] = r[1]
			}
		}
	}
	word := k.again.spans[guard]
	k.again.mu.Unlock()
	m, ok := k.Cfg.Spans[word]
	if !ok {
		m = againDefault[word]
	}
	return m * 60
}

// againStamps: her host's stamps of the guards' tokens: again_alert(C,Q,L) → when first seen.
func (k *Core) againStamps() map[string]float64 {
	out := map[string]float64{}
	if k.World == nil {
		return out
	}
	w := k.World.Dom
	w.World().Lock()
	defer w.World().Unlock()
	for _, s := range w.World().Tolds(k.Cfg.Now()) {
		t, ok := dagent.ParseTerm(s.Relation)
		if s.About != Place || !ok || t.Pred != againEdge || len(t.Args) != 3 || s.Value == "" {
			continue
		}
		if at, err := strconv.ParseFloat(s.Value, 64); err == nil {
			out[s.Relation] = at
		}
	}
	return out
}

// againRelation: the stamp's relation, and the edge, of an alert alerted(C, Q, L).
func againRelation(alert []string) string { return dagent.Term{Pred: againEdge, Args: alert}.String() }

// againBeat: each kept token stamped when first seen; a stamp whose token her rules no longer keep goes; a token whose
// span is over is ended by its edge, each in a question of its own.
func (k *Core) againBeat() {
	if !k.againRules() || k.Home == nil || !k.again.beat.TryLock() {
		return
	}
	defer k.again.beat.Unlock()
	k.againStep()
}

// againStep: againBeat's work, under k.again.beat (a test waits for the lock: her beat may hold it).
func (k *Core) againStep() {
	held := map[string]bool{}
	for _, a := range k.Home.DirectorHolds() {
		if n, x := atomOf(a); n == "alerted" && len(x) == 3 {
			held[againRelation(x)] = true
		}
	}
	now := k.Cfg.Now()
	span := k.againSpan("alerts")
	stamps := k.againStamps()
	for key, at := range stamps {
		switch {
		case !held[key]: // ended meanwhile (or her director has it no longer)
			k.loopTellAs(herRules, key, "", 0)
		case span > 0 && now-at >= span:
			k.loopTellAs(herRules, key, "", 0)
			k.memberTold(key)
		}
	}
	for key := range held {
		if _, ok := stamps[key]; !ok {
			k.loopTellAs(herRules, key, strconv.FormatFloat(now, 'f', 0, 64), receiptStands)
		}
	}
}
