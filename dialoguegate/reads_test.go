package dialoguegate

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A question's call that comes back refused names the voice's reads, so she calls the one that answers it and never
// answers from nothing (G5, Pocket 180: "what's on my calendar tomorrow?" went to the agenda's card, was refused as
// a question, and she said "you have nothing scheduled" with nothing read; "what's in the news?" went to escalate
// twice, and she said "a duplicate call was blocked"). The repeat is hers alone, never told to the person.
// CONTROL: a request refused names no reads; a question's call that is done is untouched; no reads known, none named.
func TestARefusedQuestionNamesHerReads(t *testing.T) {
	g, _, _ := setup(true)
	g.Reads = func() []string { return []string{"calendar", "news", "home_agenda"} }
	refusedCard := func(context.Context, map[string]any) map[string]any {
		return map[string]any{"status": "refused", "text": "Not done: nobody asked for it. The person asked about it."}
	}
	agenda := g.Wrap("home_agenda", refusedCard)
	turn(g, "u1", "What's on my calendar tomorrow?", false)
	r := call(g, agenda, map[string]any{"intent": "EVENT", "act": "question"})
	rs, _ := r[ReadsField].([]string)
	if !slices.Equal(rs, []string{"calendar", "news"}) {
		t.Fatalf("a refused question names her reads, its own tool not among them: %v", r)
	}
	if use, _ := r["use"].(string); !strings.Contains(use, "Never answer from what you did not read") {
		t.Fatalf("the reads come with what they are for: %v", r)
	}

	escalate := g.Wrap("home_escalate", refusedCard)
	turn(g, "u2", "What's in the news today?", false)
	q := map[string]any{"intent": "ESCALATE", "goal": "read the news", "act": "question"}
	call(g, escalate, q)
	again := call(g, escalate, q)
	if text, _ := again["text"].(string); !strings.Contains(text, "never tell the person of it") {
		t.Fatalf("a repeat is hers alone: %v", again)
	}
	if _, ok := again[ReadsField]; !ok {
		t.Fatalf("a repeated question's refusal names her reads too: %v", again)
	}

	turn(g, "u3", "Put the dentist in my calendar tomorrow", false)
	if r := call(g, agenda, map[string]any{"intent": "EVENT", "act": "request"}); r[ReadsField] != nil {
		t.Fatalf("CONTROL: a request refused names no reads: %v", r)
	}
	done := g.Wrap("home_read", func(context.Context, map[string]any) map[string]any {
		return map[string]any{"status": "done", "text": "21 degrees"}
	})
	turn(g, "u4", "How warm is it?", false)
	if r := call(g, done, map[string]any{"act": "question"}); r[ReadsField] != nil {
		t.Fatalf("CONTROL: a question's call that is done is untouched: %v", r)
	}
	g.Reads = nil
	turn(g, "u5", "What's on my calendar on Monday?", false)
	if r := call(g, agenda, map[string]any{"intent": "EVENT", "act": "question"}); r[ReadsField] != nil {
		t.Fatalf("CONTROL: no reads known, none named: %v", r)
	}
}
