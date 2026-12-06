package world

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// The persona's standalone members read place_mode and place_mood: the world offers them, so it opens (v0.6.0-rc1's
// image stopped here), and the home's own mode (home, known from its start) reads as the place's present.
func TestTheWorldOffersThePlacePorts(t *testing.T) {
	l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := cfg("test-place")
	c.Members = append(c.Members, Member{"timers", "testdata/place.domain.yaml"})
	w, _, err := Open(context.Background(), l, c)
	if err != nil {
		t.Fatal(err)
	}
	if p := strings.Join(w.Home.B.Ports(), " "); !strings.Contains(p, "place_mode") || !strings.Contains(p, "place_mood") {
		t.Fatalf("the ports: %s", p)
	}
	w.Home.B.Settle()
	got := w.Home.B.LevelAtoms("timers")
	if !got["place_mode(yes,present)"] || got["place_mode(yes,absent)"] || got["place_mode(yes,quiet)"] {
		t.Fatalf("the place's mode: %v", got)
	}
	for a, on := range got {
		if on && strings.HasPrefix(a, "place_mood(") {
			t.Fatalf("a mood nobody set: %v", got)
		}
	}
}
