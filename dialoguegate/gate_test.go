package dialoguegate

import (
	"context"
	"testing"
	"time"
)

type sink struct{ verdicts []map[string]any }

func (s *sink) rec(kind, _ string, data any) {
	if kind == "verdict" {
		s.verdicts = append(s.verdicts, data.(map[string]any))
	}
}

func setup(enforce bool) (*Gate, *sink, *int) {
	s := &sink{}
	g := New(enforce, s.rec)
	g.Wait = 10 * time.Millisecond
	calls := new(int)
	return g, s, calls
}

func tool(calls *int) ToolFunc {
	return func(context.Context, map[string]any) map[string]any {
		*calls++
		return map[string]any{"status": "done", "task": "t1"}
	}
}

func turn(g *Gate, id, words string, note bool) {
	g.Observe(map[string]any{"ev": "turn", "turn": id, "text": words, "note": note})
}

func call(g *Gate, f ToolFunc, args map[string]any) map[string]any {
	return f(context.Background(), args)
}

func last(s *sink) string { return s.verdicts[len(s.verdicts)-1]["outcome"].(string) }

// The unasked deed (DIALOGUE-CONTRACT, steering story): "fresh air sounds perfect" carried
// the airing and, with the same quote, a temperament call nobody asked for.
func TestTheSameWordsForTwoDeedsAreNotBothCommitted(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "u1", "Fresh air sounds perfect.", false)
	call(g, f, map[string]any{"card": "climate", "intent": "air", "evidence": "fresh air sounds perfect"})
	if last(s) != Committed {
		t.Fatalf("airing: %v", s.verdicts)
	}
	r := call(g, f, map[string]any{"card": "temperament", "intent": "moment", "slots": map[string]any{"moment": "casual"}, "evidence": "fresh air sounds perfect"})
	if last(s) != Clarify || r["status"] != "refused" || *calls != 1 {
		t.Fatalf("the second deed went through: %v %v calls=%d", s.verdicts, r, *calls)
	}
}

// A quote the person did not say is not evidence.
func TestAQuoteNotSaidIsRejected(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "u1", "It's warm in here.", false)
	call(g, f, map[string]any{"card": "music", "intent": "play", "evidence": "play some jazz"})
	if last(s) != Rejected || *calls != 0 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
}

// The wrong-step yes: the words also name another step than the one the call does.
func TestAnAnswerNamingAnotherStepAsksWhichStep(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "u1", "Yes, add the substitute ingredient to the prep list.", false)
	call(g, f, map[string]any{"card": "dinner", "intent": "drop", "evidence": "yes", "also": []any{"add the substitute ingredient"}})
	if last(s) != Clarify || *calls != 0 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
}

// News is nobody's turn: a call made while she answers a NOTE is not the person's request.
func TestNewsIsNobodysTurn(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "n1", "NOTE (info): the kitchen is 27°", true)
	call(g, f, map[string]any{"card": "climate", "intent": "cool", "evidence": "the kitchen is 27"})
	if last(s) != Rejected || *calls != 0 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
}

// One clear request goes through once; the same request again in the turn is a duplicate.
func TestOnceAndShadow(t *testing.T) {
	g, s, calls := setup(false) // shadow: verdicts recorded, nothing blocked
	f := g.Wrap("delegate", tool(calls))
	turn(g, "u1", "Could you find out when the bakery opens tomorrow?", false)
	a := map[string]any{"goal": "find when the bakery opens tomorrow", "evidence": "when the bakery opens tomorrow"}
	call(g, f, a)
	if last(s) != Committed {
		t.Fatal(s.verdicts)
	}
	call(g, f, a)
	if last(s) != Duplicate || *calls != 2 {
		t.Fatalf("shadow must not block: %v calls=%d", s.verdicts, *calls)
	}
	if blk, _ := g.TaskCall("t1", "home_lights", nil); blk {
		t.Fatal("a task's step is a proposal for agency, not blocked by the gate")
	}
}

// Without the turn's event (the race lost, or no turn at all) the call has no person's turn.
func TestNoTurn(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	call(g, f, map[string]any{"card": "lights", "intent": "on", "evidence": "lights on"})
	if last(s) != Rejected || *calls != 0 {
		t.Fatal(s.verdicts)
	}
}

func TestSaidToleratesTranscription(t *testing.T) {
	if !said("uh, could you, um, turn the lights on in the kitchen?", "turn the lights on in the kitchen") {
		t.Fatal("a quote with fillers removed is what was said")
	}
	if said("open the window", "close the blinds") {
		t.Fatal("other words are not what was said")
	}
}
