package core

// Her again-guards under rules.keep (wave B; nina-controller's steps/waveb-guards-answers.md): what she says once in a
// span is her rules' (nina-narratives ontology/behavior/again), not a map of her host's. Her rules keep a token for
// what was said (alerted(C, Q, L)); her host stamps when it first saw the token, in the same store as the member's
// receipts (her world's statements about the place, by her rules), and when its span is over tells the edge that ends
// it (again_alert(C, Q, L)), in a question of its own. A token found with no stamp (after an upgrade, or a stamp
// lost) is stamped then: a guard lengthens, never shortens. Off the switch, the host's maps guard as before
// (loop.go loopAlert).

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// againDefault: the minutes of each again-span her rules name (behavior/again facts.llp again_after), when rules.spans
// gives none: as her host's maps had them (alertAgain 10 min, ideaAgain 2 h).
var againDefault = map[string]float64{"ten_minutes": 10, "two_hours": 120}

const againStamp = "again_" // a stamp's relation: again_alert_Q_L_C (the class last: a class's name may hold "_")

type againHost struct {
	beat  sync.Mutex
	mu    sync.Mutex
	spans map[string]string // a guard (alerts, ideas) → its span word
}

// againRules: her rules guard what is said again (rules.keep, and an ontology with the again unit).
func (k *Core) againRules() bool { return k.Cfg.RulesKeep && k.knows("alerted(") }

var againAfter = regexp.MustCompile(`again_after\((\w+), *(\w+)\)`)

// againSpan: a guard's span in seconds (0: her ontology names none).
func (k *Core) againSpan(guard string) float64 {
	k.again.mu.Lock()
	if k.again.spans == nil {
		k.again.spans = map[string]string{}
		if o := ontologyOf(k.Cfg); o != "" {
			b, _ := os.ReadFile(unitDir(o, "again") + "/facts.llp")
			for _, m := range againAfter.FindAllStringSubmatch(string(b), -1) {
				k.again.spans[m[1]] = m[2]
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

// againStamps: her host's stamps of the guards' tokens: "alert C,Q,L" → when first seen.
func (k *Core) againStamps() map[string]float64 {
	out := map[string]float64{}
	if k.World == nil {
		return out
	}
	w := k.World.Home
	w.W.Lock()
	defer w.W.Unlock()
	for _, s := range w.W.Tolds(k.Cfg.Now()) {
		rest, ok := strings.CutPrefix(s.Relation, againStamp+"alert_")
		if s.About != Place || !ok || s.Value == "" {
			continue
		}
		x := strings.SplitN(rest, "_", 3) // Q, L, C
		at, err := strconv.ParseFloat(s.Value, 64)
		if len(x) == 3 && err == nil {
			out["alert "+x[2]+","+x[0]+","+x[1]] = at
		}
	}
	return out
}

func againRelation(key string) string {
	x := strings.Split(strings.TrimPrefix(key, "alert "), ",") // C, Q, L
	return againStamp + "alert_" + x[1] + "_" + x[2] + "_" + x[0]
}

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
			held["alert "+strings.Join(x, ",")] = true
		}
	}
	now := k.Cfg.Now()
	span := k.againSpan("alerts")
	stamps := k.againStamps()
	for key, at := range stamps {
		switch {
		case !held[key]: // ended meanwhile (or her director has it no longer)
			k.loopTellAs(herRules, againRelation(key), "", 0)
		case span > 0 && now-at >= span:
			k.loopTellAs(herRules, againRelation(key), "", 0)
			k.memberTold("again_alert(" + strings.TrimPrefix(key, "alert ") + ")")
		}
	}
	for key := range held {
		if _, ok := stamps[key]; !ok {
			k.loopTellAs(herRules, againRelation(key), strconv.FormatFloat(now, 'f', 0, 64), receiptStands)
		}
	}
}
