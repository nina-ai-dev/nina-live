package dialoguegate

import (
	"context"
	"testing"
	"time"
)

// The turn is spent the moment its words are known to be the answer, and what became of it comes once her rules are
// told: a call made between is refused with it all the same, waited for (claudia, G6 on Pascal: her call on "Yes."
// was refused with no answer, what became of it known six events later). CONTROL: when she sleeps before it is known,
// the refusal comes without it, not held.
func TestARefusalOnASpentTurnWaitsForWhatBecameOfIt(t *testing.T) {
	g, _, _ := setup(true)
	f := g.Wrap("home_agenda", func(context.Context, map[string]any) map[string]any {
		return map[string]any{"status": "done"}
	})
	turn(g, "u1", "Yes.", false)
	g.Spend("")
	go func() { time.Sleep(30 * time.Millisecond); g.Spend("Done on the yes: remove the entry.") }()
	r := call(g, f, map[string]any{"intent": "REMOVE", "act": "request", "evidence": "Yes."})
	if r[AnswerField] != "Done on the yes: remove the entry." {
		t.Fatalf("what became of it, waited for: %v", r)
	}

	turn(g, "u2", "Yes.", false)
	g.Spend("")
	go func() { time.Sleep(30 * time.Millisecond); g.Observe(map[string]any{"ev": "program_sleep"}) }()
	done := make(chan map[string]any, 1)
	go func() { done <- g.Wrap("home_timers", func(context.Context, map[string]any) map[string]any { return nil })(context.Background(), map[string]any{"intent": "CANCEL", "act": "request", "evidence": "Yes."}) }()
	select {
	case r := <-done:
		if r[AnswerField] != nil {
			t.Fatalf("CONTROL: nothing known, nothing said: %v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CONTROL: the refusal was held past her sleep")
	}
}
