package glow

import (
	"slices"
	"sync"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/taste"
)

// The light's own state as her rules read it: her world's reading when it knows (lit: going; not: still), whatever
// Lit said; when her world does not know, Lit's reading. Exactly one of going | still at every beat.
func TestTheLightsOwnStateIsHerWorldsReading(t *testing.T) {
	lit, known := true, true
	h := &Host{LitNow: func() (bool, bool) { return lit, known }}
	if out := h.Tick(nil); !slices.Contains(out, "+going") || slices.Contains(out, "+still") {
		t.Errorf("lit in her world: %v", out)
	}
	lit = false
	h.Lit(true) // an older reading of the host's own: her world's wins
	if out := h.Tick(nil); !slices.Contains(out, "+still") || !slices.Contains(out, "-going") {
		t.Errorf("still in her world: %v", out)
	}
	known = false // her world does not know: the host's reading
	if out := h.Tick(nil); !slices.Contains(out, "+going") || !slices.Contains(out, "-still") {
		t.Errorf("CONTROL: unknown in her world, lit by its reading: %v", out)
	}
}

// Her mood waits for the light's own state while her world has not read it yet (revisor's Pascal check, 2026-12-18:
// at each start "The light is off: my mood stays in my voice" was said while the light was on, her mood given at the
// second beat, before the light's first reading), a minute at most. CONTROL: known, it is given at once; with no
// world to wait for (LitNow nil), it is never held.
func TestHerMoodWaitsForTheLightsState(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 16, 44, 0, time.UTC)
	lit, known := true, false
	h := &Host{LitNow: func() (bool, bool) { return lit, known }, Now: func() time.Time { return now }}
	h.HerMood("cozy")
	if out := h.Tick(nil); slices.Contains(out, "+her_mood(cozy)") {
		t.Errorf("her mood given before the light was read: %v", out)
	}
	now = now.Add(5 * time.Second)
	known = true
	if out := h.Tick(nil); !slices.Contains(out, "+her_mood(cozy)") || !slices.Contains(out, "+going") {
		t.Errorf("read lit, her mood not given with it: %v", out)
	}
	h.HerMood("calm") // CONTROL: known, at once
	if out := h.Tick(nil); !slices.Contains(out, "+her_mood(calm)") {
		t.Errorf("CONTROL: known, her mood held: %v", out)
	}
	known = false // never read: a minute at most
	h.HerMood("sleep")
	h.Tick(nil)
	now = now.Add(61 * time.Second)
	if out := h.Tick(nil); !slices.Contains(out, "+her_mood(sleep)") {
		t.Errorf("held past a minute: %v", out)
	}
	free := &Host{} // CONTROL: no world to wait for
	free.HerMood("cozy")
	if out := free.Tick(nil); !slices.Contains(out, "+her_mood(cozy)") {
		t.Errorf("CONTROL: with no world, her mood held: %v", out)
	}
}

// prefs is a taste that also says which items were scored down, in order.
type prefs struct {
	taste.Client
	mu   sync.Mutex
	down []string
}

func (p *prefs) Prefer(id string, c sw.Context, delta float64) {
	if delta < 0 {
		p.mu.Lock()
		p.down = append(p.down, id)
		p.mu.Unlock()
	}
	p.Client.Prefer(id, c, delta)
}

// Two colours left one after the other, the second before the first one's unlearn has fired (her rules fire in any
// order within a beat: the light turned off and the skip of the colour before it arrive together): each unlearn
// scores its own colour (from nina-ha-plugin's test of the same, 2026-12-12). CONTROL: with one slot for "the colour
// just left" the amber's unlearn scored the sunset and the sunset's scored nothing.
func TestEachSkippedColourIsScoredByItsOwnUnlearn(t *testing.T) {
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)
	rec := &prefs{Client: taste.NewMemory()}
	h := &Host{Taste: rec, Now: func() time.Time { return now }}
	did := func(effects ...string) { h.OnConcluded("", effects, nil) }
	beat := func(want string) {
		t.Helper()
		if lines := h.Tick(nil); !slices.Contains(lines, want) {
			t.Fatalf("not told %s: %q", want, lines)
		}
	}
	h.Tick(nil)
	did("engage(amber,asked)")
	now = now.Add(time.Minute)
	did("engage(sunset,favoured)") // the amber is left within SkipWithin
	now = now.Add(30 * time.Second)
	beat("+skipped(amber)") // the beat: the amber's skip is told her rules ...
	did("release")          // ... and in it the light is turned off before that skip's unlearn fires
	did("forgot(amber)")
	beat("+skipped(sunset)")
	did("forgot(sunset)")
	if want := []string{"colour:bedroom:amber", "colour:bedroom:sunset"}; !slices.Equal(rec.down, want) {
		t.Fatalf("scored down %q, the colours left were %q", rec.down, want)
	}
}
