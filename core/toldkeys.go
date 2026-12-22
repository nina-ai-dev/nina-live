package core

import (
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"strings"
)

// migrateToldKeys is X2's one migration (and the pursuits' keys since: pursuit_A_Q is pursuit(A,Q), and so budget_,
// patience_, awaits_, asker_; serves_Q is serves(Q)) (nina-narratives s-30d5fdc4, nina-controller 2026-12-16): three relations her
// host tells of the place were keyed by words joined with "_", and are keyed by their terms now: receipt_D_C is
// receipt(D,C), supposed_C_Q is supposed(C,Q), again_alert_Q_L_C is again_alert(C,Q,L). When the world opens, each
// statement under an old key is told again under its term, with its value, its teller, its source and its end, and
// the old one is taken back: both are events of the world, so a rebuild sees the same. Nothing else reads an old key:
// a store that has opened once holds none, and a second open rewrites nothing. Each old key is read as its reader read
// it before (a class's name may hold "_": it stood where the reader looked for it). → how many it rewrote.
func (k *Core) migrateToldKeys() int {
	if k.World == nil {
		return 0
	}
	now := k.Cfg.Now()
	h := k.World.Dom
	h.World().Lock()
	told := h.World().Tolds(now)
	h.World().Unlock()
	type move struct {
		from, to, who, value, ref string
		until                     float64
	}
	var moves []move
	for _, s := range told {
		if s.About != Place || s.Value == "" {
			continue
		}
		to := oldToldKey(s.Relation)
		if to == "" {
			continue
		}
		moves = append(moves, move{s.Relation, to, s.Who, s.Value, s.Ref, s.Until})
	}
	for _, m := range moves {
		k.World.Apply(sw.Event{At: now, Kind: "tell", Person: m.who, ID: Place, Var: m.to, Value: m.value, Ref: m.ref, Until: m.until})
		k.World.Apply(sw.Event{At: now, Kind: "tell", Person: m.who, ID: Place, Var: m.from})
	}
	if len(moves) > 0 && k.Log != nil {
		from := make([]string, len(moves))
		for i, m := range moves {
			from[i] = m.from + " -> " + m.to
		}
		k.Log.Append(now, "sys", "told_keys_migrated", "", "", map[string]any{"n": len(moves), "moved": from}, 1)
	}
	return len(moves)
}

// oldToldKey: the term an old key stands for ("" for any other relation), read as its reader read it: receipts()
// cut D at the first "_", supposedAtom took Q after the last, againStamps split Q, L and then C.
func oldToldKey(rel string) string {
	if rest, ok := strings.CutPrefix(rel, "receipt_"); ok {
		if d, c, ok := strings.Cut(rest, "_"); ok && d != "" && c != "" {
			return receiptRel(d, c)
		}
	}
	if rest, ok := strings.CutPrefix(rel, "supposed_"); ok {
		if i := strings.LastIndex(rest, "_"); i > 0 && i < len(rest)-1 {
			return supposedRel(rest[:i], rest[i+1:])
		}
	}
	for _, kind := range pursuitKinds { // pursuits() cut the aim at the first "_" after its kind
		if rest, ok := strings.CutPrefix(rel, kind+"_"); ok {
			if aim, q, ok := strings.Cut(rest, "_"); ok && aim != "" && q != "" {
				return pursuitRel(kind, aim, q)
			}
		}
	}
	if q, ok := strings.CutPrefix(rel, keyServes+"_"); ok && q != "" { // serves_<quality>, whole
		return pursuitRel(keyServes, q)
	}
	if rest, ok := strings.CutPrefix(rel, "again_alert_"); ok {
		if x := strings.SplitN(rest, "_", 3); len(x) == 3 && x[0] != "" && x[1] != "" && x[2] != "" {
			return againRelation([]string{x[2], x[0], x[1]})
		}
	}
	return ""
}
