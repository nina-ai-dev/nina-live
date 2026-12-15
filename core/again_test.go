package core

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Under rules.keep, an alert is said once in its span by her rules (wave B R3: behavior/again), not by her host's map:
// a warning is said and kept as said (alerted); the same warning while it is kept is not said again; her host stamps
// the token when it first sees it, and after the span (again_after(alerts, ten_minutes)) tells again_alert, which ends
// it, and the next warning is said. A token found with no stamp (her host's stamp lost: an upgrade) is stamped then:
// its guard lengthens, never shortens. CONTROL, on rules without the again unit: the test fails at the first kept
// token (her host's map would still say it once, but nothing of it would be her rules').
func TestAnAlertIsSaidOnceInItsSpanByHerRules(t *testing.T) {
	r := keptRig(t, filepath.Join(t.TempDir(), "nina.db"), true)
	var now atomic.Int64
	now.Store(1_000_000)
	r.k.Cfg.Now = func() float64 { return float64(now.Load()) }
	if !r.k.againRules() {
		t.Fatal("rules.keep on, and her director keeps no alerted(..): the again unit is not in her rules")
	}
	const warn, kept = "warning(cooking,presence,low)", "alerted(cooking,presence,low)"
	said := func() int {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		n := 0
		for _, x := range r.v.notes {
			if strings.Contains(x, "raise an alert") {
				n++
			}
		}
		return n
	}
	beat := func() { // as her beat does, after any beat of hers that holds it (her ticker runs beside the test)
		r.k.again.beat.Lock()
		defer r.k.again.beat.Unlock()
		r.k.againStep()
	}
	tellHer(t, r, warn)
	if said() != 1 || !holdsAtom(r, kept) {
		t.Fatalf("a first warning: said %d times, kept %v", said(), holdsAtom(r, kept))
	}
	beat() // stamped at 1,000,000
	tellHer(t, r, warn)
	if said() != 1 {
		t.Fatalf("the same warning within its span was said again (%d)", said())
	}
	// her host's stamp lost (an upgrade): stamped again when next seen, five minutes on
	r.k.loopTellAs(herRules, againRelation("alerted cooking,presence,low"), "", 0)
	now.Add(5 * 60)
	beat()
	now.Add(6 * 60) // eleven minutes after it was said, six after the new stamp: not over
	beat()
	if !holdsAtom(r, kept) {
		t.Fatal("a token stamped late was ended by the first stamp's time: the guard shortened")
	}
	now.Add(5 * 60)
	beat()
	if holdsAtom(r, kept) {
		t.Fatal("its span over, her host did not end the token")
	}
	tellHer(t, r, warn)
	if said() != 2 || !holdsAtom(r, kept) {
		t.Fatalf("after its span, the warning: said %d times, kept %v", said(), holdsAtom(r, kept))
	}
}

// Under rules.keep, an idea of hers is offered once in its span by her rules (wave B R2: behavior/again), whichever
// rule made it: offered (her host marks offer_made), the same idea is left (idea_left), not proposed nor offered; its
// span over (again_offer, after again_after(ideas, two_hours)), it is fresh again and agency proposes it. Done by her
// own hand (carried_own), the same idea wanted again is asked, not done (suggest): something undid it.
// BEHAVIOUR CHANGE (waveb-guards-answers.md 1, one window): her host's map let an idea she had asked about be offered
// again within two hours once the person had answered (no longer open); now an idea offered is not offered again
// within its span, whatever came of the offer (nina-narratives again/sim 08).
// CONTROL: on rules without the unit's idea guard the offered idea is proposed again.
func TestAnIdeaIsOfferedOnceInItsSpanByHerRules(t *testing.T) {
	r := keptRig(t, filepath.Join(t.TempDir(), "nina.db"), true)
	var now atomic.Int64
	now.Store(1_000_000)
	r.k.Cfg.Now = func() float64 { return float64(now.Load()) }
	if !r.k.againRules() || !r.k.knows("idea_offered(") {
		t.Fatal("rules.keep on, and her director keeps no idea_offered(..): the again unit's idea guard is not in her rules")
	}
	has := func(out []string, a string) bool {
		for _, x := range out {
			if strings.ReplaceAll(x, " ", "") == a {
				return true
			}
		}
		return false
	}
	if out := ask(t, r, "idea(begin,airing)"); !has(out, "propose(begin,airing)") {
		t.Fatalf("a first idea, nothing against it: %v", out)
	}
	r.k.loopOfferIdea("begin", "airing", "begin,airing", "to begin the airing", "a test")
	if !holdsAtom(r, "idea_offered(begin,airing)") {
		t.Fatal("offered, and her rules keep no mark of it")
	}
	if out := ask(t, r, "idea(begin,airing)"); has(out, "propose(begin,airing)") || !has(out, "idea_left(begin,airing)") {
		t.Fatalf("CONTROL: the same idea while its offer is kept was not left: %v", out)
	}
	r.k.againBeat() // stamped
	now.Add(2*3600 - 60)
	r.k.againBeat()
	if !holdsAtom(r, "idea_offered(begin,airing)") {
		t.Fatal("its offer ended before its span")
	}
	now.Add(60)
	r.k.againBeat()
	if holdsAtom(r, "idea_offered(begin,airing)") {
		t.Fatal("its span over, her host did not end the offer")
	}
	if out := ask(t, r, "idea(begin,airing)"); !has(out, "propose(begin,airing)") {
		t.Fatalf("after its span the idea is not fresh: %v", out)
	}
	r.k.againMark(false, "end", "cooking") // she did it herself
	if out := ask(t, r, "idea(end,cooking)"); !has(out, "suggest(end,cooking)") || has(out, "propose(end,cooking)") {
		t.Fatalf("done by her own hand and wanted again: asked, not done: %v", out)
	}
}
