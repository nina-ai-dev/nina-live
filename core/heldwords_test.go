package core

import (
	"strings"
	"testing"
)

// A doubted request is asked in words (choice-cards explore run 1, defect 5: the card read "May I remove entry
// (agenda REMOVE, calendar nina, force request, quote heard, summary water the plants)?"): the deed and the class, then
// what the person named. CONTROLS: never the domain's verb, nor the gate's own arguments; with nothing named, the deed
// and the class alone.
func TestADoubtedRequestIsAskedInWords(t *testing.T) {
	args := map[string]any{"intent": "REMOVE", "calendar": "nina", "force": "request", "quote": "heard", "act": "request",
		"summary": "water the plants", "due": ""}
	got := heldWords("remove", "entry", args)
	if got != "remove the entry: calendar “nina”, summary “water the plants”" {
		t.Errorf("words: %q", got)
	}
	if q := sentence("may I " + got); q != "May I remove the entry: calendar “nina”, summary “water the plants”?" {
		t.Errorf("the card's question: %q", q)
	}
	for _, not := range []string{"REMOVE", "force", "request", "quote", "heard", "agenda", "due"} {
		if strings.Contains(got, not) {
			t.Errorf("CONTROL: %q in %q", not, got)
		}
	}
	if got := heldWords("turn_off", "light_source", map[string]any{"force": "request"}); got != "turn off the light source" {
		t.Errorf("CONTROL: nothing named: %q", got)
	}
}
