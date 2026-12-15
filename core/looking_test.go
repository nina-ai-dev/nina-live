package core

import (
	"fmt"
	"slices"
	"testing"
)

// A WHY HER HOST TELLS HAS ITS LOOK: a person says it is humid here while the cooking goes on. Her host tells the why
// with its looking (whyAtoms), her influence rules' walk over what drives the humidity high starts from it, and the
// cooking is found as the cause (CONTROL: the same question with the why and no looking finds none). A person's why
// that stands, told again with a later question, has its looking again (loopAsks).
func TestAWhyHerHostTellsHasItsLook(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	if !r.k.knows("looking(humidity,high)") {
		t.Skip("an ontology without the why's walk")
	}
	r.k.lift(thePerson, "going", "", "", "here", "cooking", "")
	r.k.lift(thePerson, "is", "humidity", "high", "here", "", "")
	lifts := rows(r, "lift")
	if len(lifts) == 0 {
		t.Fatal("nothing lifted")
	}
	last := lifts[len(lifts)-1]
	var told, concluded []string
	for k, into := range map[string]*[]string{"atoms": &told, "concluded": &concluded} {
		xs, _ := last[k].([]any)
		for _, x := range xs {
			*into = append(*into, fmt.Sprint(x))
		}
	}
	if !slices.Contains(told, "why(humidity,high)") || !slices.Contains(told, "looking(humidity,high)") {
		t.Fatalf("told %v (want the why with its looking)", told)
	}
	if !slices.Contains(concluded, "cause(humidity,high,cooking,here)") {
		t.Errorf("no cause found through the walk: %v", concluded)
	}
	// CONTROL: the same question, the why without its looking: no walk, no cause
	if out := ask(t, r, "why(humidity,high)", "at(cooking,here)", "level_is(humidity,here,high)"); slices.Contains(out, "cause(humidity,high,cooking,here)") {
		t.Errorf("a why without its looking found its cause: %v", out)
	}
	if out := ask(t, r, whyAtoms("humidity", "high")[0], whyAtoms("humidity", "high")[1], "at(cooking,here)", "level_is(humidity,here,high)"); !slices.Contains(out, "cause(humidity,high,cooking,here)") {
		t.Errorf("the why with its looking found no cause: %v", out)
	}
	// a person's why that stands is told again with the next question, its looking with it
	r.k.loop.mu.Lock()
	r.k.loop.asks = map[string]float64{"why(humidity,high)": r.k.Cfg.Now() + 600}
	r.k.loop.mu.Unlock()
	if again := r.k.loopAsks(nil); !slices.Contains(again, "why(humidity,high)") || !slices.Contains(again, "looking(humidity,high)") {
		t.Errorf("told again %v (want the why with its looking)", again)
	}
}
