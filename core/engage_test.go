package core

import (
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// waking is a voice that wakes and sleeps, and publishes her events as the dialogue does (synchronously).
type waking struct {
	voice
	mu     sync.Mutex
	awake  bool
	sleeps int
	subs   map[chan map[string]any]bool
}

func (w *waking) Subscribe() (<-chan map[string]any, func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.subs == nil {
		w.subs = map[chan map[string]any]bool{}
	}
	c := make(chan map[string]any, 16)
	w.subs[c] = true
	return c, func() { w.mu.Lock(); delete(w.subs, c); w.mu.Unlock() }
}

func (w *waking) publish(kind string, f map[string]any) {
	m := map[string]any{"ev": kind}
	for k, v := range f {
		m[k] = v
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for c := range w.subs {
		select {
		case c <- m:
		default:
		}
	}
}

func (w *waking) Log(kind string, f map[string]any) {}

func (w *waking) Do(action, arg string) error {
	w.mu.Lock()
	was := w.awake
	switch action {
	case "wake":
		w.awake = true
	case "sleep":
		w.awake = false
		w.sleeps++
	}
	now := w.awake
	w.mu.Unlock()
	if now != was {
		w.publish("attention", map[string]any{"awake": now})
	}
	return nil
}

func (w *waking) state() (bool, int) { w.mu.Lock(); defer w.mu.Unlock(); return w.awake, w.sleeps }

var stepsUp = Presence{Present: true, Near: true, InReach: true, Distance: 0.8, Trend: "approaching"}

// Someone steps up and says nothing: she wakes, and sleeps again after Engage. CONTROL: without Engage she stays awake.
func TestSheSleepsAgainWhenNobodySpeaksToHer(t *testing.T) {
	r := newRig(t, tasks.Mechanisms{})
	for _, engage := range []time.Duration{0, 150 * time.Millisecond} {
		w := &waking{}
		r.k.mu.Lock()
		r.k.voice, r.k.presence = w, Presence{}
		r.k.mu.Unlock()
		r.k.Cfg.Engage = engage
		r.k.Presence(stepsUp)
		if a, _ := w.state(); !a {
			t.Fatalf("engage %v: not woken", engage)
		}
		time.Sleep(400 * time.Millisecond)
		a, sleeps := w.state()
		if engage == 0 && (!a || sleeps != 0) {
			t.Errorf("CONTROL: no engage window: awake %v, sleeps %d", a, sleeps)
		}
		if engage > 0 && (a || sleeps != 1) {
			t.Errorf("engage %v, nobody spoke: awake %v, sleeps %d; want asleep once", engage, a, sleeps)
		}
	}
}

// Someone steps up and starts to speak within Engage: she stays awake. CONTROL: the same silence puts her to sleep.
func TestSheStaysAwakeWhenSpokenTo(t *testing.T) {
	r := newRig(t, tasks.Mechanisms{})
	r.k.Cfg.Engage = 150 * time.Millisecond
	for _, speaks := range []bool{false, true} {
		w := &waking{}
		r.k.mu.Lock()
		r.k.voice, r.k.presence = w, Presence{}
		r.k.mu.Unlock()
		r.k.Presence(stepsUp)
		if speaks {
			time.Sleep(50 * time.Millisecond)
			w.publish("vad_start", nil)
		}
		time.Sleep(400 * time.Millisecond)
		a, sleeps := w.state()
		if speaks && (!a || sleeps != 0) {
			t.Errorf("spoken to: awake %v, sleeps %d; want awake", a, sleeps)
		}
		if !speaks && (a || sleeps != 1) {
			t.Errorf("CONTROL: silence: awake %v, sleeps %d; want asleep", a, sleeps)
		}
	}
}

// Awake already (in a conversation) when someone steps up: the window does not apply. CONTROL: asleep, it does.
func TestAnAwakeConversationIsNotCutByPresence(t *testing.T) {
	r := newRig(t, tasks.Mechanisms{})
	r.k.Cfg.Engage = 150 * time.Millisecond
	for _, awake := range []bool{false, true} {
		w := &waking{awake: awake}
		r.k.mu.Lock()
		r.k.voice, r.k.presence = w, Presence{}
		r.k.mu.Unlock()
		r.k.Presence(stepsUp)
		time.Sleep(400 * time.Millisecond)
		_, sleeps := w.state()
		if awake && sleeps != 0 {
			t.Errorf("awake before: slept %d times", sleeps)
		}
		if !awake && sleeps != 1 {
			t.Errorf("CONTROL: asleep before: slept %d times, want 1", sleeps)
		}
	}
}
