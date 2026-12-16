package agenda

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// cardLefts: the constants of the agenda card's closed type left_why (its rules' left_event(left_why, target)).
func cardLefts(t *testing.T) []Left {
	d, err := filepath.EvalSymlinks("../catalog/domains/agenda")
	if err != nil {
		t.Fatalf("the agenda card: %v (catalog/domains is nina-narratives devices/, its sibling)", err)
	}
	b, err := os.ReadFile(filepath.Join(d, "agenda.llp"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^type left_why \{([^}]*)\}\.`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("%s: no type left_why", d)
	}
	var out []Left
	for _, w := range strings.Fields(string(m[1])) {
		out = append(out, Left(w))
	}
	return out
}

// differ: the reasons one side has and the other has not.
func differ(host, card []Left) (unstated, unhandled []Left) {
	for _, l := range host {
		if !slices.Contains(card, l) {
			unstated = append(unstated, l)
		}
	}
	for _, l := range card {
		if !slices.Contains(host, l) {
			unhandled = append(unhandled, l)
		}
	}
	return
}

// The reasons her host says an event was left are the card's left_why, no more and no fewer: each is asserted as
// left_event(REASON, TARGET), and a reason a backend gives that the card has not is unclear (nothing taken off).
// CONTROL: a host with a reason the card lacks, or lacking one it has, is found either way.
func TestTheReasonsAreTheCardsLeftWhy(t *testing.T) {
	card := cardLefts(t)
	if u, h := differ(Lefts, card); len(u)+len(h) != 0 {
		t.Fatalf("the host's reasons and the card's left_why differ: the host only %v, the card only %v", u, h)
	}
	if got := LeftShared.Atom("nina_cal"); got != "+left_event(shared,nina_cal)" {
		t.Errorf("the line: %q", got)
	}
	if got := Left("cancelled").Known(); got != LeftUnclear {
		t.Errorf("a reason the card has not: %q, want unclear", got)
	}
	if u, _ := differ(append(slices.Clone(Lefts), "cancelled"), card); !slices.Equal(u, []Left{"cancelled"}) {
		t.Errorf("CONTROL: a reason the card lacks is not found: %v", u)
	}
	if _, h := differ(Lefts[1:], card); !slices.Equal(h, []Left{LeftTheirs}) {
		t.Errorf("CONTROL: a reason the host lacks is not found: %v", h)
	}
}
