package core

import (
	"strings"
	"testing"
)

// What one question gives her voice is chosen, never patched (narration-design.md, s-30d5fdc4: P7, P14, N1, A1):
// the question no cause answers is framed for who asked (the person; hers: read on, ask no person), and not at all for
// the wish her rules took up; an idea is offered by its branch, not by its words; a deed answered as not to be done is
// not announced. CONTROLs: the same parts with the other choice.
func TestAFrameIsChosenNotPatched(t *testing.T) {
	ts := []told{
		{line: "The air here is stale.", produce: []string{"why(freshness,low)"}},
		{line: "I begin an airing.", produce: []string{"propose(begin,airing)"}},
	}
	lift := func() *liftSaid {
		return &liftSaid{ts: ts, said: []bool{true, true}, whys: [][2]string{{"freshness", "low"}},
			ideas: []liftIdea{
				{head: "to begin the airing", chain: []int{0}, tail: ". It is easily taken back; on the person's yes, home_air ON", offer: true},
				// its words name a yes, its branch does not wait for one: no offer (N1's CONTROL)
				{head: "to begin the heating", tail: ". You did it just now yourself, as on the person's yes before"},
			}}
	}
	person := lift().render(nil, nil)
	for _, want := range []string{"The air here is stale. I begin an airing.", "ask the person what is going on",
		"to begin the airing, because: The air here is stale. It is easily taken back; on the person's yes, home_air ON. Offer it"} {
		if !strings.Contains(person, want) {
			t.Errorf("the person's: %q lacks %q", person, want)
		}
	}
	if strings.Count(person, "Offer it to the person") != 1 {
		t.Errorf("an idea offered by its words, not its branch: %q", person)
	}
	l := lift()
	l.offer = true
	if hers := l.render(nil, nil); !strings.Contains(hers, "read on, and ask no person") || strings.Contains(hers, "ask the person what") {
		t.Errorf("hers (P14): %q", hers)
	}
	l = lift()
	l.takenUp = "freshness"
	if up := l.render(nil, nil); !strings.Contains(up, "They know no cause for the freshness being low here") || strings.Contains(up, "It is yours to find out") {
		t.Errorf("taken up (P7): %q", up)
	}
	l = lift()
	l.takenUp = "humidity" // CONTROL: another quality's wish taken up leaves this question as it is
	if other := l.render(nil, nil); !strings.Contains(other, "It is yours to find out") {
		t.Errorf("another wish taken up (CONTROL): %q", other)
	}
	if gone := lift().render(nil, []string{"begin,airing"}); strings.Contains(gone, "I begin an airing.") || !strings.Contains(gone, "The air here is stale.") {
		t.Errorf("a deed answered as not to be done (A1): %q", gone)
	}
	for _, c := range []struct {
		by      takenBy
		notDone bool
		on      bool
	}{{byUnit, false, true}, {byUnit, true, false}, {byTask, false, true}, {byTask, true, false}} {
		f := takenUpFrame(c.by, c.notDone)
		if strings.Contains(f, "that you are on it") != c.on || !strings.Contains(f, "call no device for it yourself") {
			t.Errorf("%v notDone %v: %q", c.by, c.notDone, f)
		}
	}
	if takenUpFrame(notTaken, false) != "" {
		t.Error("a frame for a wish not taken up")
	}
}
