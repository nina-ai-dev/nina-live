package core

import (
	"strings"
	"testing"
	"time"
)

// QUIET HOLDS ONLY WHAT SHE TAKES UP ON HER OWN (O6, rules-run-on step5-answers.md; claudia's cases 22a and 22b):
// with her narration off, and with do-not-disturb alike, a wish the person has just said is carried (the cold
// bedroom's heater is begun), and its news is held to be said later. CONTROL: a wish nobody asked for (her own search's
// word) is held while quiet, deed and news.
func TestQuietCarriesThePersonsOwnWishAndHoldsItsNews(t *testing.T) {
	for _, c := range []struct {
		name  string
		quiet func(r *rig)
		who   string
		begun bool
	}{
		{"22a: narration off", func(r *rig) { r.k.Narration("off", "test") }, thePerson, true},
		{"22b: do-not-disturb", func(r *rig) { r.k.DND(true, "test") }, thePerson, true},
		{"CONTROL: a wish nobody asked for, narration off", func(r *rig) { r.k.Narration("off", "test") }, herSearch, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newMemberHome(t)
			r := h.open(t)
			h.cold(t, r)
			c.quiet(r)
			waitFor(t, "quiet asked", r.k.quietNow)
			r.k.liftWith(c.who, "wanted", "temperature", "fair", "here", "", "", "", "", "", "")
			begun := false
			for deadline := time.After(4 * time.Second); !begun; {
				select {
				case call := <-h.calls.calls:
					begun = strings.HasPrefix(call, "unit u1 ") && strings.Contains(call, "heat")
				case <-deadline:
					goto waited
				}
			}
		waited:
			if begun != c.begun {
				t.Fatalf("the heater begun: %v, want %v", begun, c.begun)
			}
			r.k.mbr.mu.Lock()
			held := r.k.mbr.held[heldKey{"doing", "begin,heating"}]
			r.k.mbr.mu.Unlock()
			if held == c.begun {
				t.Errorf("the deed held: %v", held)
			}
			if !c.begun {
				return
			}
			kept := false
			waitFor(t, "its news kept to be said", func() bool {
				r.k.loop.mu.Lock()
				defer r.k.loop.mu.Unlock()
				for _, n := range r.k.loop.kept {
					kept = kept || strings.HasPrefix(n.key, "done ") && strings.Contains(n.note, "heating")
				}
				return kept
			})
		})
	}
}
