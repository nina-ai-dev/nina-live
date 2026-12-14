package core

import (
	"context"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// Something coming, said of no place, is where her rules place it (influence placed_outside, placed_here): a
// phenomenon comes from outside, anything else is here (step 0, M8, s-2d98c0b9: the host's own default is gone).
// CONTROL: the same said of a place keeps that place.
func TestWhatIsComingSaidOfNoPlaceIsWhereHerRulesPlaceIt(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("ahead_unsaid(") {
		t.Skip("no ontology to read, or one that places nothing said of no place")
	}
	call := func(a map[string]any) {
		t.Helper()
		if st, txt := tool.Call(context.Background(), a); st != "done" {
			t.Fatalf("%v: %s %s", a, st, txt)
		}
	}
	for _, c := range []struct{ occurrence, where, want string }{
		{"rain", "", "outside"},
		{"cooking", "", "here"},
		{"rain", "beside", "beside"}, // CONTROL: said of a place
	} {
		call(map[string]any{"what": "coming", "occurrence": c.occurrence, "where": c.where})
		if got := r.k.placeSaid("coming_" + c.occurrence); got != c.want {
			t.Errorf("%s coming, said of %q: kept %q, want %q", c.occurrence, c.where, got, c.want)
		}
	}
}
