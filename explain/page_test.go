package explain

import (
	"strings"
	"testing"
	"time"
)

// The house's card (the user, 2026-12-19): one sentence each, the same moment once with a count, a week and a tap
// close them, only her world's. CONTROL: a world surprise of today is shown, worded.
func TestHerSurprisesPage(t *testing.T) {
	w := &Workspace{Dir: t.TempDir()}
	now := time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC)
	drop := func(member string, r map[string]any, words string, at time.Time) string {
		id, err := w.Drop(member, r, words, at)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	light := map[string]any{"key": "the bedroom light (power)", "kind": "probabilistic", "why": "commanded off, no reading after 15 s"}
	a := drop("world", light, "", now.Add(-time.Hour))
	b := drop("world", light, "", now.Add(-time.Hour+time.Second))
	drop("world", light, "", now.Add(-8*24*time.Hour))                                                                                                                                 // past a week
	drop("conversation", map[string]any{"kind": "heard", "heard": "barge_in, surprises waiting", "believed": "nothing in my record about that", "key": ""}, "", now.Add(-time.Minute)) // about nothing of hers
	tv := drop("conversation", map[string]any{"kind": "heard", "heard": "the person says the TV is on", "believed": "the TV is off", "key": "tv"}, "", now.Add(-2*time.Minute))
	drop("air", map[string]any{"kind": "unexpected"}, "", now.Add(-3*time.Minute))

	p := w.Page(now)
	var words []string
	for _, e := range p {
		words = append(words, e.Words)
	}
	all := strings.Join(words, " | ")
	if len(p) != 3 {
		t.Fatalf("entries: %d: %s", len(p), all)
	}
	if strings.Contains(all, "barge_in") {
		t.Errorf("talk about nothing of her home shown: %s", all)
	}
	if !strings.Contains(all, "Told: the person says the TV is on; she believed the TV is off.") {
		t.Errorf("the TV's: %s", all)
	}
	if !strings.Contains(all, "no detail was recorded") {
		t.Errorf("a bare surprise not said as one: %s", all)
	}
	var lamp Entry
	for _, e := range p {
		if strings.HasPrefix(e.Words, "the bedroom light") {
			lamp = e
		}
	}
	if lamp.Count != 2 || len(lamp.IDs) != 2 || lamp.Words != "the bedroom light (power): commanded off, no reading after 15 s." {
		t.Errorf("the same moment not folded: %+v", lamp)
	}
	// a tap closes it, all its folded ones
	if err := w.Seen([]string{a, b, "../x"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range w.Page(now) {
		if strings.HasPrefix(e.Words, "the bedroom light") {
			t.Errorf("seen, still shown: %+v", e)
		}
		if e.IDs[0] == tv && e.Count != 1 {
			t.Errorf("CONTROL: the TV's: %+v", e)
		}
	}
	if len(w.Page(now)) != 2 {
		t.Errorf("CONTROL: the unseen ones gone: %+v", w.Page(now))
	}
}
