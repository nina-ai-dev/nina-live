package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A REFUSED DEED NEVER WENT OUT (A2, rules-run-on step 4): the bedroom is cold with its unit's fans stopped, and the
// unit's card refuses the heater ("only with the fans"). Nothing went out, so nothing was learned: her rules are told
// unreachable(begin,heating), the way closes as unreachable, no round is spent and no receipt is written (CONTROL, main
// before: a receipt at 0, done at the next beat, closed as no_effect, a round spent).
func TestARefusedDeedIsUnreachableNotNoEffect(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	for c := 21.0; c >= 15; c -= 1 { // the fans stay off
		h.reads(t, r, "sensor.test_bedroom_temperature", c)
	}
	waitFor(t, "the temperature read low here", func() bool { return r.k.loopLevel("temperature", "here") == "low" })
	r.k.lift(thePerson, "wanted", "temperature", "fair", "here", "", "")
	waitFor(t, "the heating tried for the wish", func() bool {
		return len(carried(r, "begin", "heating")) > 0 || len(unreachableFor(r, "begin", "heating")) > 0
	})
	if got := unreachableFor(r, "begin", "heating"); len(got) == 0 || !strings.HasPrefix(got[0], "refused: ") {
		t.Fatalf("unreachable %v (want: refused by the device); carried %v", got, carried(r, "begin", "heating"))
	}
	waitFor(t, "the way closed as unreachable", func() bool {
		return len(concludedHer(r, "closed(begin,heating,temperature,unreachable)")) > 0
	})
	if at, ok := r.k.receipts()["begin,heating"]; ok {
		t.Errorf("a receipt written (%v)", at)
	}
	h.clock.pass(31)
	time.Sleep(300 * time.Millisecond)
	if n := len(toldHer(r, "done(begin,heating)")); n != 0 {
		t.Errorf("done told %d times for a deed that never went out", n)
	}
	if got := concludedHer(r, "closed(begin,heating,temperature,no_effect)"); len(got) > 0 {
		t.Errorf("closed as no_effect: %v", got)
	}
}

// A CANNOT NOBODY CARRIED: the stale air is said, not read, so the airing has no unit (a cannot for the person's word).
// Its span over and nobody's word carried it, it never went out: unreachable(begin,airing), not done (A2). CONTROL:
// the same with the person's word carried through (her voice called the unit on their yes) is done at its span's end.
func TestACannotNobodyCarriedIsUnreachableAtItsSpan(t *testing.T) {
	for _, word := range []bool{false, true} {
		t.Run(map[bool]string{false: "nobody's word", true: "the person's word carried it"}[word], func(t *testing.T) {
			h := newMemberHome(t)
			r := h.open(t)
			r.k.lift(thePerson, "is", "freshness", "fair", "outside", "", "")
			r.k.lift(thePerson, "is", "freshness", "low", "here", "", "")
			r.k.lift(thePerson, "wanted", "freshness", "fair", "here", "", "")
			waitFor(t, "the airing tried for the wish", func() bool { return len(carried(r, "begin", "airing")) > 0 })
			if word { // the person said which unit; her voice called it (a call row, as Call logs a done call)
				r.k.Log.Append(h.clock.now(), "call", "air", "", "", map[string]any{"tool": "home_air", "args": map[string]any{"intent": unsentVerb(t, r, "begin,airing")}, "at": h.clock.now()}, 1)
			}
			h.clock.pass(16)
			waitFor(t, "the airing's span ended", func() bool {
				return len(toldHer(r, "done(begin,airing)")) > 0 || len(unreachableFor(r, "begin", "airing")) > 0
			})
			done, unreachable := len(toldHer(r, "done(begin,airing)")), len(unreachableFor(r, "begin", "airing"))
			if word && (done != 1 || unreachable != 0) || !word && (done != 0 || unreachable != 1) {
				t.Errorf("done %d, unreachable %d", done, unreachable)
			}
		})
	}
}

// unsentVerb: the verb of the route a cannot waits on.
func unsentVerb(t *testing.T, r *rig, key string) string {
	t.Helper()
	r.k.mbr.mu.Lock()
	defer r.k.mbr.mu.Unlock()
	u, ok := r.k.mbr.unsent[key]
	if !ok {
		t.Fatalf("no cannot waits on %s", key)
	}
	return u.route.verb
}

// WHAT HER VOICE IS TOLD IS THE LATEST (A1, rules-run-on step 4): the damp is wished away and the dehumidifier is
// unreachable. consider's result ends with what the member answered meanwhile, so her voice never says it was done
// (claudia's case 11 ON: "I turned on the dehumidifier" when it never went out).
func TestConsidersResultEndsWithWhatTheMemberAnswered(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.damp(t, r)
	waitFor(t, "the dehumidifier told unreachable", func() bool { return len(unreachableFor(r, "begin", "dehumidifying")) > 0 })
	var texts []string
	for _, row := range rows(r, "lift") {
		if row["what"] == "wanted" {
			texts = append(texts, row["text"].(string))
		}
	}
	if !slices.ContainsFunc(texts, func(s string) bool {
		return strings.Contains(s, "Since it was asked, what came of it: to begin the dehumidifying cannot be done here, so it was not done")
	}) {
		t.Errorf("the wish's result: %q", texts)
	}
}

// CONTROL for A1's taking back (unsaid): a deed that went out keeps her rules' sentences for it in consider's result
// (the cold bedroom's heater: agency's "I begin a heating: none goes on here.", the way's "I will begin the
// heating."), with what came of
// it after them. Only a deed the member answered as not done loses them (TestHerVoiceIsNotToldAnUnreachableDeedIsDone).
func TestADeedThatWentOutKeepsItsRulesSentences(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.cold(t, r)
	_, text := r.k.lift(thePerson, "wanted", "temperature", "fair", "here", "", "")
	for _, s := range []string{"I begin a heating: none goes on here.", "I will begin the heating.", "to begin the heating was done"} {
		if !strings.Contains(text, s) {
			t.Errorf("consider's result lost %q: %s", s, text)
		}
	}
}
