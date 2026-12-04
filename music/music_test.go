package music

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-live/taste"
)

// One knob: the music at her voice's level (lively), under it by 10 dB while anyone talks, on a
// stream at -19 dBFS at 100 % and her voice at -36 dBFS; the knob up moves both.
func TestLink(t *testing.T) {
	her := -36.0
	h := New(nil)
	h.Link = &Link{Top: -19, Voice: func() float64 { return her }}
	db := func() float64 { return math.Round(MPDLevel(h.volume()) - 19) }
	if d := db(); d != -36 {
		t.Fatalf("music at %v dBFS, want her -36", d)
	}
	h.off = -6
	if d := db(); d != -42 {
		t.Fatalf("calm: %v, want -42", d)
	}
	h.ducked = true
	if d := db(); d != -46 {
		t.Fatalf("ducked: %v, want -46", d)
	}
	h.ducked, h.off = false, 0
	her = -30 // the knob at 2 m... 4 m
	if d := db(); d != -30 {
		t.Fatalf("knob up: %v, want -30", d)
	}
	if v := MPDLevel(MPDVolume(-17)); math.Abs(v+17) > 1e-9 {
		t.Fatalf("round trip: %v", v)
	}
	h.Link = nil
	h.vol, h.ducked = 0.5, true
	if v := h.volume(); v != 0.15 {
		t.Fatalf("unlinked duck: %v", v)
	}
}

// PulseAudio's cubic volume: -12 dB is 0.63, -30 dB 0.32.
func TestPulseCurve(t *testing.T) {
	l := &Link{Curve: "pulse"}
	if v := l.volume(-12); math.Abs(v-0.631) > 0.001 {
		t.Fatalf("-12 dB: %v", v)
	}
	if v := l.volume(-30); math.Abs(v-0.316) > 0.001 {
		t.Fatalf("-30 dB: %v", v)
	}
}

// A place's languages: its stations, any when none is set; Radio Browser's lists ("french,english").
func TestSpeaks(t *testing.T) {
	h := &Host{Languages: []string{"english"}}
	for _, c := range []struct {
		s    Station
		want bool
	}{{Station{Name: "RMC", Language: "french"}, false}, {Station{Name: "BBC", Language: "english"}, true},
		{Station{Name: "both", Language: "French,English"}, true}, {Station{Name: "old"}, false}} {
		if got := h.speaks(c.s); got != c.want {
			t.Errorf("%s: %v, want %v", c.s.Name, got, c.want)
		}
	}
	if !(&Host{}).speaks(Station{Name: "any"}) {
		t.Error("no languages set: any station")
	}
}

// Heeding (her name heard, awake) holds the music down as talking does, through the turns' gaps (the user,
// 2026-11-30: "keep down while Nina is awake").
func TestHeedingIsTalkingForTheDuck(t *testing.T) {
	h := New(nil)
	h.Tick(nil)
	h.Heeding(true)
	if out := h.Tick(nil); !slices.Contains(out, "+talking") || !slices.Contains(out, "-floor_free") {
		t.Fatalf("her name heard, the music not down: %q", out)
	}
	h.Talking(true)
	h.Talking(false) // a gap between turns, she still awake
	if out := h.Tick(nil); slices.Contains(out, "+floor_free") {
		t.Fatalf("up in a gap while she is awake: %q", out)
	}
	h.Heeding(false)
	if out := h.Tick(nil); !slices.Contains(out, "+floor_free") {
		t.Fatalf("asleep, the music not back: %q", out)
	}
}

// Her Radio card's stations (the user, 2026-12-03): the four played last, the latest first, then the others the taste
// knows, the likeliest wanted now first; the one playing marked; each once.
func TestStationsRecentThenPreferred(t *testing.T) {
	st := func(n string) Station { return Station{Name: n, URL: "http://radio/" + n, Tags: []string{"jazz"}} }
	var past []Event
	for _, n := range []string{"A", "B", "C", "D", "E", "B"} { // B played again last
		past = append(past, Event{Kind: "tuned", Genre: "jazz", Part: "evening", Station: st(n)})
	}
	h := New(past)
	now := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	h.Now = func() time.Time { return now }
	mem := taste.NewMemory()
	h.Taste = mem
	for _, n := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		s := st(n)
		mem.Register(sw.Item{ID: s.ID(), Kind: "station", Name: s.Name, Ref: s.URL, Tags: s.Tags})
	}
	c := h.context()
	mem.Prefer(st("G").ID(), c, 3)  // loved, never played lately
	mem.Prefer(st("A").ID(), c, 1)  // liked
	mem.Prefer(st("F").ID(), c, -2) // skipped
	h.cur = &current{station: st("E")}
	got := h.Stations(12)
	var names []string
	for _, x := range got {
		names = append(names, x.Name)
	}
	if strings.Join(names, " ") != "B E D C G A F" {
		t.Fatalf("order: %v", names)
	}
	if !got[0].Recent || got[4].Recent || got[4].P <= got[5].P || got[5].P <= got[6].P {
		t.Fatalf("recent and preferred: %+v", got)
	}
	for _, x := range got {
		if x.Playing != (x.Name == "E") {
			t.Fatalf("playing: %+v", x)
		}
	}
	if len(h.Stations(3)) != 3 {
		t.Fatal("n not kept")
	}
}

// A station's own name (her card's tile, or said): that station plays, not the taste's pick for the words.
func TestAStationsNameIsThatStation(t *testing.T) {
	h := New([]Event{{Kind: "tuned", Part: "evening", Station: Station{Name: "Radio Paradise", URL: "http://rp"}},
		{Kind: "tuned", Part: "evening", Station: Station{Name: "Paradise Lost FM", URL: "http://plfm"}}})
	h.Taste = taste.NewMemory()
	h.tune("gx", "radio paradise", Station{})
	if h.cur == nil || h.cur.station.URL != "http://rp" {
		t.Fatalf("played %+v", h.cur)
	}
}

// MPDLevel (test only) is the dB (relative to 100 %) of MPD's software volume v (0..1).
func MPDLevel(v float64) float64 {
	if v <= 0 {
		return -120
	}
	return 20 * math.Log10((math.Exp(4*v)-1)/(math.Exp(4)-1))
}
