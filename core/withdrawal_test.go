package core

import (
	"context"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// "I've just started cooking pasta" set a timer; "no timer needed" is a withdrawal, and her voice names the deed
// that ends it. Said after the deed, the withdrawal takes it back: the timer is gone (the live gate, 2026-12-10: her
// rules left it, she said "I've withdrawn the timer", and it rang). CONTROL: with no timer set at anybody's
// request the same call changes nothing, and she is told that what was done still stands, never that it was undone.
func TestAWithdrawalAfterTheDeedTakesTheTimerBack(t *testing.T) {
	r := newRig(t, tasks.All)
	var timers tasks.Tool
	for _, tool := range r.k.HomeToolsFrom(FromVoice) {
		if tool.Name == "home_timers" {
			timers = tool
		}
	}
	if timers.Call == nil {
		t.Fatal("no timers tool for her voice")
	}
	back := dialoguegate.WithForce(context.Background(), "withdrawal")
	ask := dialoguegate.WithForce(context.Background(), dialoguegate.Request)
	if status, text := timers.Call(back, map[string]any{"intent": "CANCEL"}); status == "done" || !strings.Contains(text, "still stands") {
		t.Fatalf("CONTROL: nothing was set, and a withdrawal: %s %q", status, text)
	}
	if status, text := timers.Call(ask, map[string]any{"intent": "SET", "minutes": 5.0, "subject": "the pasta"}); status != "done" {
		t.Fatalf("a timer set on a request: %s %s", status, text)
	}
	if status, text := timers.Call(back, map[string]any{"intent": "CANCEL"}); status != "done" || !strings.Contains(text, "the pasta") {
		t.Fatalf("the withdrawal after the deed: %s %q", status, text)
	}
	if status, text := timers.Call(ask, map[string]any{"intent": "CANCEL"}); status == "done" && strings.Contains(text, "the pasta") {
		t.Errorf("the timer still stood after it was taken back: %q", text)
	}
}
