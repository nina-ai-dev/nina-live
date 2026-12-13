package dialoguegate

import (
	"context"
	"strings"
	"testing"
)

// The same call twice in one turn: the second is told the first one's answer, never only "already submitted"
// (Pascal, 2026-12-13: her escalation refused, "nobody asked for it"; the same call again heard "already submitted in
// this turn", and she promised the person a note that no task would bring). CONTROL: a first call is not touched,
// and a repeat of a call that gave no words is told as before.
func TestARepeatedCallIsToldTheFirstAnswer(t *testing.T) {
	g, _, _ := setup(true)
	calls := 0
	f := g.Wrap("home_escalate", func(context.Context, map[string]any) map[string]any {
		calls++
		return map[string]any{"status": "refused", "text": "Not done: nobody asked for it."}
	})
	turn(g, "u1", "Nina, what is the news today?", false)
	a := map[string]any{"goal": "read the news", "intent": "ESCALATE", "act": "request"}
	if r := call(g, f, a); r["text"] != "Not done: nobody asked for it." {
		t.Fatalf("CONTROL: the first call's own answer: %v", r)
	}
	r := call(g, f, a)
	if calls != 1 || r["status"] != "refused" {
		t.Fatalf("a repeat is not called again: calls=%d %v", calls, r)
	}
	if text := r["text"].(string); !strings.Contains(text, "refused: Not done: nobody asked for it.") ||
		!strings.Contains(text, "started nothing more") || strings.Contains(text, "already submitted") {
		t.Fatalf("a repeat told the first answer: %q", text)
	}

	silent := g.Wrap("home_air", func(context.Context, map[string]any) map[string]any { return map[string]any{} })
	b := map[string]any{"intent": "BOOST", "act": "request"}
	call(g, silent, b)
	if r := call(g, silent, b); r["text"] != "already submitted in this turn" {
		t.Fatalf("CONTROL: no answer kept, told as before: %v", r)
	}
}
