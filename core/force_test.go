package core

import (
	"context"
	"os"
	"path/filepath"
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

// TestAStepOfItsOwnIsHers: asked to put a guest on an event, the interpreter took the event off and made it again,
// and said both as the request (claudia on Pascal, 2026-12-13: her event removed, a new one titled with the address).
// Said as a step of its own (no words of the person's name the deed), her rules take the deed as hers: a lasting one
// (an entry off a list) is held for the person's yes, never done on the turn's word; a mild one is done.
// CONTROLS: the same removal said as the request goes to its usual check (weighed, done); with no ontology's mention
// it is not done either way.
func TestAStepOfItsOwnIsHers(t *testing.T) {
	dir := ontologyDir(t)
	// agency's facts: ontology/behavior/agency since the ontology's layout moved (before: ontology/agency); the old place
	// alone made this always skip (metis-releaser, A12's report)
	src, err := os.ReadFile(filepath.Join(dir, "behavior", "agency", "facts.llp"))
	if err != nil {
		src, err = os.ReadFile(filepath.Join(dir, "agency", "facts.llp"))
	}
	if err != nil || !strings.Contains(string(src), "own_step(step)") {
		t.Skip("the ontology beside the catalog has no step force (nina-narratives 4ec8030 or later, its image rebuilt)")
	}
	withOntology(t, dir)
	r := newRig(t, tasks.All)
	var agenda, timers *tasks.Tool
	for _, h := range r.k.HomeTools() {
		switch h.Name {
		case "home_agenda":
			agenda = &h
		case "home_timers":
			timers = &h
		}
	}
	if agenda == nil || timers == nil {
		t.Skip("no agenda or timers card")
	}
	remove := map[string]any{"intent": "REMOVE", "summary": "Milk", "list": "shopping"}
	status, text := agenda.Call(dialoguegate.WithForce(context.Background(), "step"), remove)
	if status == "done" {
		t.Fatalf("a lasting step done on the turn's word: %s %q", status, text)
	}
	var held, weighed bool
	for _, c := range r.crossings() {
		if strings.Contains(c.Cause, "REMOVE of agenda") && c.From == "director" {
			held = held || strings.Contains(c.What, "doubt(remove,entry)")
			weighed = weighed || strings.Contains(c.What, "weigh(remove,entry)")
		}
	}
	if !held || weighed {
		t.Fatalf("the step's removal: held for a yes %v, weighed as asked %v (%s %q)", held, weighed, status, text)
	}
	if status, text := timers.Call(dialoguegate.WithForce(context.Background(), "step"),
		map[string]any{"intent": "SET", "minutes": 3, "subject": "tea"}); status != "done" {
		t.Errorf("a mild step: %s %q", status, text)
	}
	// CONTROL: asked for, the removal is weighed as ever
	agenda.Call(dialoguegate.WithForce(context.Background(), "request"), remove)
	weighed = false
	for _, c := range r.crossings() {
		if strings.Contains(c.Cause, "REMOVE of agenda") && c.From == "director" {
			weighed = weighed || strings.Contains(c.What, "weigh(remove,entry)")
		}
	}
	if !weighed {
		t.Error("CONTROL: the removal asked for was not weighed")
	}
}
