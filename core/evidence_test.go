package core

import (
	"path/filepath"
	"slices"
	"testing"
)

// Newer evidence wins, under rules.keep, by her rules (ledger X9; nina-narratives ontology/behavior/qualities): a
// person's word about a level is kept by her director, and a reading of it that moves after it takes it away. Two
// unrelated qualities (humidity: "it's damp", the kitchen read dry after it, step 5 case 3; temperature: "it's cold",
// read warm after it). CONTROLS: a reading that does not move, and a move of another quality, leave the word; her
// host's clock is not asked (a move it recorded, not told her rules, takes nothing away); the word outlives a restart.
func TestANewerReadingTakesThePersonsWordByHerRules(t *testing.T) {
	for _, c := range []struct{ q, said, read string }{{"humidity", "high", "fair"}, {"temperature", "low", "fair"}} {
		t.Run(c.q, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "nina.db")
			r := keptRig(t, path, true)
			if !r.k.wordRules() {
				t.Skip("her ontology keeps no level_word (nina-narratives x9/newer-evidence)")
			}
			word := "level_is(" + c.q + ",here," + c.said + ")"
			stands := func(r *rig) bool { a, _ := r.k.loopStanding(); return slices.Contains(a, word) }
			say := func() {
				r.k.tellLevel(thePerson, c.q, "here", c.said, levelStands)
				if _, _, err := r.k.loopTold(r.k.gate, false, nil, "became("+c.q+",here,"+c.said+")"); err != nil {
					t.Fatal(err)
				}
			}
			say()
			if !stands(r) || !holdsAtom(r, "level_word("+c.q+",here,"+c.said+")") {
				t.Fatalf("said %s %s: standing %v, her director holds %v", c.q, c.said, stands(r), r.k.Home.DirectorHolds())
			}
			// CONTROL: a reading that does not move tells nothing; a move of another quality is not about it
			r.k.tellEdgesNow(nil)
			r.k.tellEdgesNow([]string{"became(noise,here,high)"})
			if !stands(r) {
				t.Fatalf("CONTROL: the word went without a reading of %s moving", c.q)
			}
			// CONTROL: her host's clock is not asked under rules.keep: a move it recorded later, not told her rules
			r.k.levelMu.Lock()
			if r.k.levelMoved == nil {
				r.k.levelMoved = map[string]float64{}
			}
			r.k.levelMoved[c.q+",here"] = r.k.Cfg.Now() + 60
			r.k.levelMu.Unlock()
			if !stands(r) {
				t.Fatalf("CONTROL: her host's clock took the word away (levelMovedSince decided)")
			}
			// the word outlives a restart: the world holds it, and her director's memory comes back from her log
			stopped(r)
			r = keptRig(t, path, true)
			if !stands(r) {
				t.Fatalf("the word did not outlive a restart: her director holds %v", r.k.Home.DirectorHolds())
			}
			// the reading moves after the word: it is the newer, and the word goes
			r.k.tellEdgesNow([]string{"became(" + c.q + ",here," + c.read + ")"})
			if stands(r) || holdsAtom(r, "level_word("+c.q+",here,"+c.said+")") {
				t.Fatalf("read %s %s after the word: it still stands (%v)", c.q, c.read, r.k.Home.DirectorHolds())
			}
			// said again after the reading: the word is the newer now, and stands
			say()
			if !stands(r) {
				t.Fatalf("said again after the reading: the word does not stand")
			}
		})
	}
}
