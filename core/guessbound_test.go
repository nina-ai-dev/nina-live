package core

import (
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// The bound on her model's credit is her rules' alone (ontology/pursuit not_on_a_guess: guessed): a deed they held
// back is said as a guess and asked of nobody; a suggestion they made beside an explanation of her model's judgement
// is theirs as made, a person's to decide (step 0, A3: the host's own check for an image without the rule is gone).
func TestOnlyHerRulesHoldADeedBackOnAGuess(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || !r.k.knows("guessed(") {
		t.Skip("no ontology to read, or one without the bound on a guess")
	}
	r.k.loop.mu.Lock()
	var route *loopRoute
	for _, x := range r.k.loop.routes {
		if x.deed != "" && x.class != "" {
			x := x
			route = &x
			break
		}
	}
	r.k.loop.mu.Unlock()
	if route == nil {
		t.Skip("no deed this home can carry out")
	}
	idea := route.deed + "," + route.class
	held := r.k.loopConcluded("", nil, []string{"guessed(" + idea + ")"}, loopGot{}, false)
	if !strings.Contains(held, "rests on your own judgement only") {
		t.Fatalf("a deed her rules held back on a guess is not said as one:\n%s", held)
	}
	asked := r.k.loopConcluded("", nil, []string{"judged(noise,high,cooking)", "suggest(" + idea + ")"}, loopGot{}, false)
	if strings.Contains(asked, "rests on your own judgement only") {
		t.Fatalf("her host held back a suggestion her rules made:\n%s", asked)
	}
}
