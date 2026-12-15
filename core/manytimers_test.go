package core

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// TestAsManyTimersAsAsked: there were six timers, the seventh refused; their type is open now. Twelve asked for at
// once are all set, one past the card's numbers is cancelled by its number, a number no timer has is refused, and
// after a restart she has the same ones.
func TestAsManyTimersAsAsked(t *testing.T) {
	rigLog = filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigLog = "" }()
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 1; i <= 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if o := r.k.Call(ctx, "home_timers", map[string]any{"intent": "SET", "minutes": 60 + i, "subject": fmt.Sprintf("pan %c", 'a'+i-1)}); o.Status != "done" {
				t.Errorf("timer %d: %+v", i, o)
			}
		}()
	}
	wg.Wait()
	items := r.k.Timers.Items()
	if len(items) != 12 {
		t.Fatalf("%d set: %+v", len(items), items)
	}
	last := items[11]
	if last.Number < 7 {
		t.Fatalf("CONTROL: the last one's number is %d, one the card lists", last.Number)
	}
	if o := r.k.Call(ctx, "home_timers", map[string]any{"intent": "CANCEL", "number": 99}); o.Status == "done" {
		t.Errorf("a number no timer has: %+v", o)
	}
	if out := homeCall(t, r.k, "home_timers", map[string]any{"intent": "CANCEL", "number": last.Number}); !strings.Contains(out, last.Text) {
		t.Errorf("cancelled %q, not %s", out, last.Text)
	}
	if r.k.Timers.IsSet(fmt.Sprintf("k%d", last.Number)) || len(r.k.Timers.Items()) != 11 {
		t.Errorf("after the cancel: %+v", r.k.Timers.Items())
	}
	r.stop()
	time.Sleep(300 * time.Millisecond)
	again := newRig(t, tasks.All)
	if n := len(again.k.Timers.Items()); n != 11 {
		t.Fatalf("after a restart %d", n)
	}
	if out := homeCall(t, again.k, "home_timers", map[string]any{"intent": "CANCEL", "number": items[10].Number}); !strings.Contains(out, items[10].Text) {
		t.Errorf("after a restart, cancelled %q, not %s", out, items[10].Text)
	}
}
