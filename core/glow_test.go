package core

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// lights: her device layer as a plugin's lights answer it: each light op recorded (slot op value); a light without
// colour or white (noColour) does not take kelvin or hs.
type lights struct {
	mu       sync.Mutex
	ops      []string
	noColour bool
}

func (l *lights) Do(kind, role, op string, value any) bool {
	if kind != "light" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.noColour && (op == "kelvin" || op == "hs") {
		return false
	}
	l.ops = append(l.ops, fmt.Sprintf("%s %s %v", role, op, value))
	return true
}

func (l *lights) said() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.ops, "; ")
}

func (l *lights) wait(t *testing.T, sub string) {
	t.Helper()
	for i := 0; i < 40 && !strings.Contains(l.said(), sub); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(l.said(), sub) {
		t.Fatalf("her light never took %q: %s", sub, l.said())
	}
}

// The glow's rules drive her map's light in its room through her device layer, whichever plugin provides it, as
// Home Assistant's light vocabulary: amber is on, its hue and saturation, its brightness; off is off. The light in
// another room is never touched. Her own words for it come from her rules (the output's lifted rule). CONTROL: with
// glow_room set to the living room, the living room's light takes it instead.
func TestTheGlowDrivesHerMapsLightInItsRoom(t *testing.T) {
	l := &lights{}
	rigDevice = l
	defer func() { rigDevice = nil }()
	r := newRig(t, tasks.All)
	if r.k.Glow == nil {
		t.Fatal("no glow host of her own")
	}
	homeCall(t, r.k, "home_glow", map[string]any{"intent": "COLOUR", "colour": "amber", "words": "amber"})
	l.wait(t, "l2 on <nil>; l2 hs [40 100]; l2 brightness 35") // the catalog's map: l2 is the bedroom's light
	waitHeard(t, r.v, "On: amber, 35%")
	homeCall(t, r.k, "home_glow", map[string]any{"intent": "OFF"})
	l.wait(t, "l2 off <nil>")
	if strings.Contains(l.said(), "l1 ") {
		t.Errorf("the living room's light touched: %s", l.said())
	}

	m := &lights{}
	rigDevice, rigConfig = m, func(c *Config) { c.GlowRoom = "living room" }
	defer func() { rigConfig = nil }()
	r2 := newRig(t, tasks.All)
	homeCall(t, r2.k, "home_glow", map[string]any{"intent": "COLOUR", "colour": "amber", "words": "amber"})
	m.wait(t, "l1 on <nil>; l1 hs [40 100]; l1 brightness 35")
	if strings.Contains(m.said(), "l2 ") {
		t.Errorf("CONTROL: glow_room the living room, the bedroom's light touched: %s", m.said())
	}
}

// A light with on, off and brightness only (no colour, no white) takes what it can: on and the colour's brightness.
func TestALightWithoutColourGlowsByItsBrightness(t *testing.T) {
	l := &lights{noColour: true}
	rigDevice = l
	defer func() { rigDevice = nil }()
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_glow", map[string]any{"intent": "COLOUR", "colour": "warm", "words": "something warm"})
	l.wait(t, "l2 on <nil>; l2 brightness")
	if s := l.said(); strings.Contains(s, "hs") || strings.Contains(s, "kelvin") {
		t.Errorf("CONTROL: a colour taken by a light without one: %s", s)
	}
}

// The light lit outside her (its switch, another app: her world reads it lit) is turned off when the person asks her:
// the glow's going | still is the light's own state, not only her colours (taste_domain.llp's off_outside). CONTROL:
// with the light still, off is refused, "Nothing is on.", and nothing is sent to it.
func TestTheLightLitOutsideHerIsTurnedOffByHer(t *testing.T) {
	l := &lights{}
	rigDevice = l
	defer func() { rigDevice = nil }()
	r := newRig(t, tasks.All)
	off := func() (string, string) {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		o := r.k.Call(c, "home_glow", map[string]any{"intent": "OFF"})
		return o.Status, o.Text
	}
	time.Sleep(400 * time.Millisecond) // her beats: still
	if st, text := off(); st != "refused" || !strings.Contains(text, "Nothing is on") || l.said() != "" {
		t.Fatalf("off with the light still: %s %q (sent %q)", st, text, l.said())
	}
	r.k.Glow.Lit(true) // a reading of it, lit (her world has no state of it here: the host's own reading counts)
	time.Sleep(400 * time.Millisecond)
	if st, text := off(); st != "done" || !strings.Contains(text, "I turn it off") {
		t.Fatalf("off with the light lit outside her: %s %q", st, text)
	}
	l.wait(t, "l2 off <nil>")
}
