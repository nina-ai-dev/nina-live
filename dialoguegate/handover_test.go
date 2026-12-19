package dialoguegate

import (
	"context"
	"testing"
)

// A call that came back refused did nothing: the call its refusal points to may take the same words (nina-controller,
// Pocket 185, K7: keep_in_mind refused, naming memory; memory with the same words was refused "the same words for two
// deeds"). And the same call with another act is no repeat (claudia, Pocket 185, S8c: "Remind me next time…" labelled
// a statement, refused; the request then is a call of its own). CONTROL: a call done keeps its quote; the same call
// with the same act is a repeat.
func TestARefusedCallsWordsAreFreeForTheCallItPointsTo(t *testing.T) {
	g, _, _ := setup(true)
	keep := g.Wrap("keep_in_mind", func(_ context.Context, a map[string]any) map[string]any {
		return map[string]any{"status": "refused", "text": "Not done: call memory with ask KEEP."}
	})
	memCalls := 0
	memory := g.Wrap("memory", func(context.Context, map[string]any) map[string]any {
		memCalls++
		return map[string]any{"status": "done", "text": "kept"}
	})
	turn(g, "u1", "Keep in mind that Ana prefers tea.", false)
	ev := "Keep in mind that Ana prefers tea."
	call(g, keep, map[string]any{"verb": "KEEP", "words": "Ana prefers tea", "act": "statement", "evidence": ev})
	if r := call(g, memory, map[string]any{"ask": "KEEP", "fact": "Ana prefers tea", "act": "statement", "evidence": ev}); r["status"] != "done" || memCalls != 1 {
		t.Fatalf("memory after keep_in_mind's refusal: %v", r)
	}
	done := g.Wrap("home_timers", func(context.Context, map[string]any) map[string]any { return map[string]any{"status": "done"} })
	if r := call(g, done, map[string]any{"intent": "SET", "act": "request", "evidence": ev}); r["gate"] != Clarify {
		t.Fatalf("CONTROL: memory was done, its words carry its deed: %v", r)
	}

	asked := 0
	remind := g.Wrap("keep_in_mind", func(_ context.Context, a map[string]any) map[string]any {
		asked++
		if a["verb"] == "KEEP" && asked == 1 {
			return map[string]any{"status": "refused", "text": "Not done: if their words did ask you for it, it was a request."}
		}
		return map[string]any{"status": "done", "text": "kept in mind"}
	})
	turn(g, "u2", "Remind me next time to call the plumber.", false)
	r2 := "Remind me next time to call the plumber."
	call(g, remind, map[string]any{"verb": "KEEP", "words": "call the plumber", "act": "statement", "evidence": r2})
	if r := call(g, remind, map[string]any{"verb": "KEEP", "words": "call the plumber", "act": "request", "evidence": r2}); r["status"] != "done" || asked != 2 {
		t.Fatalf("the request after the statement's refusal: %v (asked %d)", r, asked)
	}
	if r := call(g, remind, map[string]any{"verb": "KEEP", "words": "call the plumber", "act": "request", "evidence": r2}); r["gate"] != Duplicate || asked != 2 {
		t.Fatalf("CONTROL: the same call with the same act is a repeat: %v (asked %d)", r, asked)
	}
}
