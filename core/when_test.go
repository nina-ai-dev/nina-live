package core

import (
	"context"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// An alarm without its when is refused and nothing is set, and the person's words do not turn it into one that comes
// back: that hint is a REPEAT's.
func TestAnAlarmWithoutItsWhenSetsNothingAndIsNotMadeARepeat(t *testing.T) {
	r := newRig(t, tasks.Mechanisms{})
	if _, err := r.k.Log.Append(1, "dialog", "turn", "", "", map[string]any{"text": "Wake me up every day at seven."}, 1); err != nil {
		t.Fatal(err)
	}
	set := func() (n int) {
		_ = r.k.Log.Read(context.Background(), 0, func(nlog.Event) error { n++; return nil }, "timers")
		return n
	}
	call := func(args map[string]any) (string, string) {
		o := r.k.Call(context.Background(), "home_timers", args)
		return o.Status, o.Text
	}
	status, text := call(map[string]any{"intent": "REPEAT", "subject": "wake me"})
	if status != "error" || !strings.Contains(text, "with intent REPEAT, at \"07:00\"") {
		t.Fatalf("CONTROL: a REPEAT without its when has the hint: %s %q", status, text)
	}
	for _, args := range []map[string]any{
		{"intent": "ALARM", "subject": "wake me"},
		{"intent": "ALARM", "at": "in the morning"},
		{"intent": "SET"},
	} {
		if status, text = call(args); status != "error" || !strings.Contains(text, "Nothing was set") || strings.Contains(text, "REPEAT") {
			t.Errorf("%v: %s %q", args, status, text)
		}
	}
	if n := set(); n != 0 {
		t.Errorf("%d timers were set", n)
	}
	if status, text = call(map[string]any{"intent": "SET", "minutes": 30.0}); status != "done" || set() != 1 {
		t.Errorf("CONTROL: a timer of 30 minutes: %s %q, %d set", status, text, set())
	}
}
