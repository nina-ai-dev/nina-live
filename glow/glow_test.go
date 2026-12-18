package glow

import (
	"slices"
	"testing"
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
