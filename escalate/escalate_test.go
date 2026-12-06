package escalate

import (
	"sync"
	"testing"
	"time"
)

// TestTheLoad: free until two run, full when the hour's budget is spent or there is no task runner; the
// start rule's event starts the task with the call's goal.
func TestTheLoad(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	running := 0
	var mu sync.Mutex
	var started []string // Start runs in its own goroutine (OnEvent's go start): kept under mu
	h := &Host{Start: func(g string, _ map[string]any) { mu.Lock(); started = append(started, g); mu.Unlock() }, Running: func() int { return running }, PerHour: 2,
		Now: func() time.Time { return now }}
	nStarted := func() int { mu.Lock(); defer mu.Unlock(); return len(started) }
	if got := h.Tick(map[string]int{}); len(got) != 2 || got[0] != "+load(free)" || got[1] != "+work(resting)" {
		t.Fatalf("free: %v", got)
	}
	running = 2
	if got := h.Tick(map[string]int{"load(free)": 1, "work(resting)": 1}); len(got) != 4 || got[0] != "-load(free)" || got[1] != "+load(busy)" || got[2] != "-work(resting)" || got[3] != "+work(working)" {
		t.Fatalf("busy: %v", got)
	}
	running = 0
	h.OnEvent("start[dyn]", nil, map[string]any{"goal": "check the fans"})
	h.OnEvent("start[dyn]", nil, map[string]any{"goal": "read the list"})
	for end := time.Now().Add(2 * time.Second); nStarted() < 2 && time.Now().Before(end); { // not a fixed 50 ms: CI is slower (2026-11-28)
		time.Sleep(5 * time.Millisecond)
	}
	if h.Load() != "full" || nStarted() != 2 {
		t.Fatalf("after two this hour: %s, %d started", h.Load(), nStarted())
	}
	now = now.Add(61 * time.Minute)
	if h.Load() != "free" {
		t.Fatalf("an hour later: %s", h.Load())
	}
	if (&Host{}).Load() != "full" {
		t.Fatal("no task runner: full")
	}
}

// TestSteerAndStop: the steer rule gives the task that runs the person's further words (with the call's payload:
// "changes: none" is the core's to act on); the stop rule ends it.
func TestSteerAndStop(t *testing.T) {
	var mu sync.Mutex
	var steered []string
	stopped := 0
	h := &Host{Start: func(string, map[string]any) {}, Running: func() int { return 1 },
		Steer: func(w string, p map[string]any) {
			mu.Lock()
			steered = append(steered, w+"|"+p["changes"].(string))
			mu.Unlock()
		},
		Stop: func() { mu.Lock(); stopped++; mu.Unlock() }}
	h.OnEvent("steer[A=escalate]", nil, map[string]any{"goal": "just tell me what you found", "changes": "none"})
	h.OnEvent("stop", nil, nil)
	h.OnEvent("steer_none", nil, map[string]any{"goal": "x", "changes": "none"})
	for i := 0; i < 100; i++ {
		mu.Lock()
		ok := len(steered) == 1 && stopped == 1
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(steered) != 1 || steered[0] != "just tell me what you found|none" || stopped != 1 {
		t.Fatalf("steered %v, stopped %d", steered, stopped)
	}
}
