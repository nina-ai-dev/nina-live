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
		{"withdrawal", "refused", "took it back"},
		{"report", "refused", "somebody else"},
		{"farewell", "refused", "ended the conversation"},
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

// TestWithNoOntologyOnlyARequestAsks: a Nina without the ontology's gate still does nothing on a turn that was no
// request, and still answers a read (the package's own bridge says which verbs only read).
func TestWithNoOntologyOnlyARequestAsks(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate != nil {
		t.Skip("this rig has the ontology's gate")
	}
	var timers *tasks.Tool
	for _, h := range r.k.HomeTools() {
		if h.Name == "home_timers" {
			timers = &h
		}
	}
	if timers == nil {
		t.Skip("no timers card")
	}
	q := dialoguegate.WithForce(context.Background(), "question")
	if status, text := timers.Call(q, map[string]any{"intent": "SET", "minutes": 3, "subject": "tea"}); status != "refused" || !strings.Contains(text, "asked about it") {
		t.Errorf("a question's deed: %s %q", status, text)
	}
	if status, text := timers.Call(q, map[string]any{"intent": "QUERY"}); status != "done" {
		t.Errorf("a question's read: %s %q", status, text)
	}
	if status, text := timers.Call(dialoguegate.WithForce(context.Background(), "request"), map[string]any{"intent": "SET", "minutes": 3, "subject": "tea"}); status != "done" {
		t.Errorf("a request: %s %q", status, text)
	}
}
