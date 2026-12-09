package core

import (
	"context"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// TestWhatWasOnlyMentionedIsNotDone: with the ontology's gate, a card's call is done only when the turn it rides on
// was a request. The interpreter names the turn's force; the agency's rules (ontology/agency: leave, defer) say what
// becomes of a deed its words only name. No words are read here: the same call with another force ends otherwise.
func TestWhatWasOnlyMentionedIsNotDone(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	var timers *tasks.Tool
	for _, h := range r.k.HomeTools() {
		if h.Name == "home_timers" {
			timers = &h
		}
	}
	if timers == nil {
		t.Skip("no timers card")
	}
	set := map[string]any{"intent": "SET", "minutes": 3, "subject": "tea"}
	for _, tt := range []struct{ force, status, says string }{
		{"question", "refused", "asked about it"},
		{"supposition", "refused", "what would happen"},
		{"withdrawal", "refused", "still stands"}, // nothing was done before it: nothing to take back (withdrawal_test.go: after the deed)
		{"report", "refused", "somebody else"},
		{"farewell", "refused", "ended the conversation"},
		{"statement", "refused", "asked for nothing"}, // "I've just started cooking pasta": no timer (the live gate, 2026-12-10)
		{"condition", "refused", "depends on something"},
		{"request", "done", ""},
		{"", "done", ""}, // no interpreter named a force: a button, a test
	} {
		ctx := context.Background()
		if tt.force != "" {
			ctx = dialoguegate.WithForce(ctx, tt.force)
		}
		status, text := timers.Call(ctx, set)
		if status != tt.status || !strings.Contains(text, tt.says) {
			t.Errorf("%q: %s %q; want %s … %q", tt.force, status, text, tt.status, tt.says)
		}
	}
	// a read is no deed: asked about, it answers
	if status, text := timers.Call(dialoguegate.WithForce(context.Background(), "question"), map[string]any{"intent": "QUERY"}); status != "done" {
		t.Errorf("a question's read: %s %q", status, text)
	}
}
