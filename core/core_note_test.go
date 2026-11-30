package core

import "testing"

// the model's note apart from the text her screens show (the user, 2026-11-30: the popup showed it)
func TestToolResultKeepsTheNoteFromTheScreens(t *testing.T) {
	r := ToolResult("done", "I turn the floor lamp on. ("+SentNote+")")
	if r["text"] != "I turn the floor lamp on." || r["note"] != SentNote || r["status"] != "done" {
		t.Fatalf("%q", r)
	}
	if r := ToolResult("done", "Playing jazz."); r["text"] != "Playing jazz." || r["note"] != nil {
		t.Fatalf("no note: %q", r)
	}
}
