package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// Asked what is set, her timers' answer names each timer with its time left, and a cancel's answer says what is left
// (F3, the screen-tools exploration, 2026-12-18: "How long is left on the tea timer?" was answered "Here is what is
// set." with no timer in it). CONTROL: the cancelled one is gone from it (another tool's: timers' TestToldIsHerTimersToolsAlone).
func TestHerTimersAnswerSaysWhatIsSetWithItsTimeLeft(t *testing.T) {
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, set := range []map[string]any{{"intent": "SET", "minutes": 4.0, "subject": "the tea"}, {"intent": "SET", "minutes": 9.0, "subject": "the pasta"}} {
		if o := r.k.Call(ctx, "home_timers", set); o.Status != "done" {
			t.Fatalf("set: %+v", o)
		}
	}
	o := r.k.Call(ctx, "home_timers", map[string]any{"intent": "QUERY"})
	if o.Status != "done" || !strings.Contains(o.Text, "the tea") || !strings.Contains(o.Text, "the pasta") || !strings.Contains(o.Text, "from now") {
		t.Fatalf("the question: %+v", o)
	}
	tea := r.k.Timers.Items()[0].Number
	o = r.k.Call(ctx, "home_timers", map[string]any{"intent": "CANCEL", "number": float64(tea)})
	if o.Status != "done" || !strings.Contains(o.Text, "the pasta") || strings.Contains(o.Text, "the tea at") {
		t.Fatalf("the cancel: %+v", o)
	}
}
