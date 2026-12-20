package core

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// "Cancel all the timers." said as a withdrawal, the timers set before she started again and still running (Pocket
// 193, 2026-12-19: declined "left", five times that day; a plugin's install starts her again). What a person had
// done is in her log (ontology done-deeds) and her new link is given it, so the withdrawal takes the timers back
// as it would have with no restart, and one set since is taken back as well. CONTROL: before the restart a question
// cancels nothing.
func TestAWithdrawalAfterARestartTakesBackWhatWasDoneBefore(t *testing.T) {
	rigLog = filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigLog = "" }()
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, s := range []string{"tea", "eggs"} {
		if o := r.k.Call(ctx, "home_timers", map[string]any{"intent": "SET", "minutes": 30, "subject": s, "force": "request", "quote": "heard"}); o.Status != "done" {
			t.Fatalf("set %s: %+v", s, o)
		}
	}
	if o := r.k.Call(ctx, "home_timers", map[string]any{"intent": "CANCEL_ALL", "force": "question"}); o.Status == "done" || len(r.k.Timers.Items()) != 2 {
		t.Fatalf("CONTROL: a question cancelled the timers: %+v", o)
	}
	r.stop()
	time.Sleep(300 * time.Millisecond)
	again := newRig(t, tasks.All)
	if n := len(again.k.Timers.Items()); n != 2 {
		t.Fatalf("after the restart %d timers", n)
	}
	withdrawn := map[string]any{"intent": "CANCEL_ALL", "force": "withdrawal"}
	if o := again.k.Call(ctx, "home_timers", withdrawn); o.Status != "done" || len(again.k.Timers.Items()) != 0 {
		t.Fatalf("after the restart, the withdrawal of the timers set before it: %+v; %d left", o, len(again.k.Timers.Items()))
	}
	if o := again.k.Call(ctx, "home_timers", map[string]any{"intent": "SET", "minutes": 5, "subject": "rice", "force": "request", "quote": "heard"}); o.Status != "done" {
		t.Fatalf("set rice: %+v", o)
	}
	if o := again.k.Call(ctx, "home_timers", withdrawn); o.Status != "done" {
		t.Fatalf("the rice, set since the restart, withdrawn: %+v", o)
	}
}
