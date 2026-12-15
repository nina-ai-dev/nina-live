package core

// Newer evidence wins (ledger X9; nina-narratives ontology/behavior/qualities): under rules.keep a person's word about a
// level is her rules' to keep. Her host tells it once (level_said); her director keeps it (level_word); a reading of
// the same quality and sphere that moves after it takes it away (read_anew, told beside the reading's became). The order
// of the questions is the order of the evidence: no time is compared. A word stands while the world still holds it
// (its stand of some minutes) and her director keeps it.
// Off (rules.keep false, the default): her host's levelMovedSince decides, as before; it goes when keep is the
// default (nina-controller, 2026-12-15: one decision for the member, again and evidence units).

import "fmt"

// levelKey: a quality in a sphere, the subject of a person's word about its level.
type levelKey struct{ q, s string }

// wordRules: her rules keep a person's level words (rules.keep, and an ontology with level_word).
func (k *Core) wordRules() bool { return k.Cfg.RulesKeep && k.knows("level_word(") }

// tellLevel: a person's word that q is l in sphere s ("" taken back), told the world as before, and under rules.keep
// due to her director's next question.
func (k *Core) tellLevel(who, q, s, l string, long float64) {
	k.loopTellAs(who, "level_"+q+"_"+s, l, long)
	if !k.wordRules() {
		return
	}
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	if k.loop.wordsDue == nil {
		k.loop.wordsDue = map[levelKey]string{}
	}
	if l == "" {
		delete(k.loop.wordsDue, levelKey{q, s})
	} else {
		k.loop.wordsDue[levelKey{q, s}] = l
	}
}

// wordsNow: the words due, for the question asked now, and their atoms. They stay due, and so stand, until that
// question has told them (wordsTold): while it is asked her world for it holds them, and one that fails leaves them due.
func (k *Core) wordsNow() (map[levelKey]string, []string) {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	due := make(map[levelKey]string, len(k.loop.wordsDue))
	var atoms []string
	for key, l := range k.loop.wordsDue {
		due[key] = l
		atoms = append(atoms, fmt.Sprintf("level_said(%s,%s,%s)", key.q, key.s, l))
	}
	return due, atoms
}

// wordsTold: the words a question told, no longer due (her director keeps them now). A word said again meanwhile, to
// another level, is the newer and stays due.
func (k *Core) wordsTold(told map[levelKey]string) {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	for key, l := range told {
		if k.loop.wordsDue[key] == l {
			delete(k.loop.wordsDue, key)
		}
	}
}

// wordKept: her director keeps the person's word that q is l in sphere s (or it is due to be told it).
func (k *Core) wordKept(q, s, l string) bool {
	k.loop.mu.Lock()
	due := k.loop.wordsDue[levelKey{q, s}] == l
	k.loop.mu.Unlock()
	if due {
		return true
	}
	k.keep.mu.Lock()
	defer k.keep.mu.Unlock()
	return k.keep.part != nil && k.keep.part.Kept[fmt.Sprintf("level_word(%s,%s,%s)", q, s, l)] > 0
}
