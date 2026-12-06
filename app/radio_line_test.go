package app

import (
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/music"
)

// Her radio's line changes with what her Radio card shows from its items (the user, 2026-12-06: a search found 12
// and the card never listed them: the line read "radio: off" before and after, so its items were not sent again).
func TestTheRadioLineChangesWithItsSearch(t *testing.T) {
	off := radioLine(music.NowPlaying{State: "off"})
	if off != "" {
		t.Fatalf("off, nothing to warn of: %q", off)
	}
	a := lineOf(music.NowPlaying{State: "off"})
	b := lineOf(music.NowPlaying{State: "off", Query: "swiss", Found: []music.Listed{{Name: "Radio Swiss Jazz"}}})
	c := lineOf(music.NowPlaying{State: "playing", Station: "Radio Swiss Jazz", Fav: true})
	if a == b || !strings.Contains(b, "swiss") || !strings.Contains(c, "★") {
		t.Fatalf("lines: %q %q %q", a, b, c)
	}
}
