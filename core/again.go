package core

// Her again-guards under rules.keep (wave B; nina-controller's steps/waveb-guards-answers.md): what she says or offers
// once in a span is her rules' (nina-narratives ontology/behavior/again), not a map of her host's. Her rules keep a
// token for what was said or done (alerted(C, Q, L); idea_offered(D, K), idea_carried(D, K), which her host marks:
// offer_made, carried_own); her host stamps when it first saw the token, in the same store as the member's receipts
// (her world's statements about the place, by her rules), and when its span is over tells the edge that ends it
// (again_alert, again_offer, again_carried), in a question of its own. A token found with no stamp (after an upgrade,
// or a stamp lost) is stamped then: a guard lengthens, never shortens. Off the switch, the host's maps guard as before
// (loop.go loopAlert, loopOffer, loopAskPerson, loopConsider's carry).

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// againDefault: the minutes of each again-span her rules name (behavior/again facts.llp again_after), when rules.spans
// gives none: as her host's maps had them (alertAgain 10 min, ideaAgain 2 h).
var againDefault = map[string]float64{"ten_minutes": 10, "two_hours": 120}

const againStamp = "again_" // a stamp's relation: again_<stamp>_<args in order> (the class last: its name may hold "_")

// againGuard: a kept token of her rules, the edge that ends it, its span (again_after's guard) and the order its
// arguments are stamped in.
type againGuard struct {
	pred, edge, span, stamp string
	order                   []int
}

var againGuards = []againGuard{
	{pred: "alerted", edge: "again_alert", span: "alerts", stamp: "alert", order: []int{1, 2, 0}}, // Q, L, C
	{pred: "idea_offered", edge: "again_offer", span: "ideas", stamp: "offered", order: []int{0, 1}},
	{pred: "idea_carried", edge: "again_carried", span: "ideas", stamp: "carried", order: []int{0, 1}},
}

func (g againGuard) relation(args []string) string {
	o := make([]string, len(g.order))
	for i, j := range g.order {
		o[i] = args[j]
	}
	return againStamp + g.stamp + "_" + strings.Join(o, "_")
}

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

// againStamps: her host's stamps of the guards' tokens: "pred a,b,…" → when first seen.
func (k *Core) againStamps() map[string]float64 {
	out := map[string]float64{}
	if k.World == nil {
		return out
	}
	w := k.World.Home
	w.W.Lock()
	defer w.W.Unlock()
	for _, s := range w.W.Tolds(k.Cfg.Now()) {
		if s.About != Place || s.Value == "" {
			continue
		}
		for _, g := range againGuards {
			rest, ok := strings.CutPrefix(s.Relation, againStamp+g.stamp+"_")
			if !ok {
				continue
			}
			x := strings.SplitN(rest, "_", len(g.order))
			at, err := strconv.ParseFloat(s.Value, 64)
			if len(x) != len(g.order) || err != nil {
				continue
			}
			args := make([]string, len(x))
			for i, j := range g.order {
				args[j] = x[i]
			}
			out[g.pred+" "+strings.Join(args, ",")] = at
		}
	}
	return out
}

// againOf: a stamp key's guard and arguments.
func againOf(key string) (againGuard, []string) {
	pred, args, _ := strings.Cut(key, " ")
	for _, g := range againGuards {
		if g.pred == pred {
			return g, strings.Split(args, ",")
		}
	}
	return againGuard{}, nil
}

func againRelation(key string) string {
	g, args := againOf(key)
	return g.relation(args)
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
		n, x := atomOf(a)
		for _, g := range againGuards {
			if n == g.pred && len(x) == len(g.order) {
				held[n+" "+strings.Join(x, ",")] = true
			}
		}
	}
	now := k.Cfg.Now()
	stamps := k.againStamps()
	for key, at := range stamps {
		g, args := againOf(key)
		span := k.againSpan(g.span)
		switch {
		case !held[key]: // ended meanwhile (or her director has it no longer)
			k.loopTellAs(herRules, g.relation(args), "", 0)
		case span > 0 && now-at >= span:
			k.loopTellAs(herRules, g.relation(args), "", 0)
			k.memberTold(g.edge + "(" + strings.Join(args, ",") + ")")
		}
	}
	for key := range held {
		if _, ok := stamps[key]; !ok {
			k.loopTellAs(herRules, againRelation(key), strconv.FormatFloat(now, 'f', 0, 64), receiptStands)
		}
	}
}

// againMark: her host tells her rules what it did with an idea of hers (offered it to a person: offer_made; carried it
// out as her own: carried_own), unless they keep it so already: they keep one token of each for its span.
func (k *Core) againMark(offered bool, deed, class string) {
	if !k.againRules() || k.Home == nil {
		return
	}
	pred, edge := "idea_carried", "carried_own"
	if offered {
		pred, edge = "idea_offered", "offer_made"
	}
	if slices.Contains(k.Home.DirectorHolds(), fmt.Sprintf("%s(%s,%s)", pred, deed, class)) {
		return
	}
	k.memberTold(fmt.Sprintf("%s(%s,%s)", edge, deed, class))
}
