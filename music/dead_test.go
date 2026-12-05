package music

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// deadBackend: a player that cannot open the streams in dead (MPD's 404, found as it opens them).
type deadBackend struct {
	recBackend
	dead map[string]bool
}

func (b *deadBackend) Play(_ context.Context, url string) error {
	b.add("play " + url)
	if b.dead[url] {
		return errors.New("got HTTP status 404")
	}
	return nil
}

// A station gone dead is no silence she calls music (pero, 2026-12-04): the next one found plays, the dead one is not
// chosen again (her taste had picked it each time), and when none plays her rules are told it stopped. CONTROL: a
// station that plays is played once, nobody told.
func TestADeadStationGivesWayToTheNext(t *testing.T) {
	be := &deadBackend{dead: map[string]bool{"http://gone": true}}
	gone := Station{Name: "Gone FM", URL: "http://gone", Tags: []string{"ambient"}}
	calm := Station{Name: "Calm FM", URL: "http://calm", Tags: []string{"ambient"}}
	h := New([]Event{{Kind: "tuned", Genre: "ambient", Station: gone, At: 1}}) // played before it died (pero's)
	h.Backend = be
	searches := 0
	h.Search = func(context.Context, string, string) ([]Station, error) {
		searches++
		return []Station{gone, calm}, nil
	}
	var told []string
	h.OnGone = func(url string) { told = append(told, url) }

	h.tune("ambient", "", Station{})
	if st, _, _, ok := h.Playing(); !ok || st.URL != "http://calm" {
		t.Fatalf("playing %v %v; the player saw %q", st, ok, be.ops)
	}
	if !slices.Equal(be.ops, []string{"play http://gone", "play http://calm"}) || len(told) != 0 {
		t.Fatalf("the player saw %q, told %q", be.ops, told)
	}
	be.ops = nil
	h.tune("ambient", "", Station{}) // her taste remembers both: the dead one is left out
	if slices.Contains(be.ops, "play http://gone") || !slices.Contains(be.ops, "play http://calm") {
		t.Fatalf("the dead station again: %q", be.ops)
	}

	for _, l := range h.Stations(12) { // her Radio card's tiles: no dead one
		if l.Name == "Gone FM" {
			t.Fatalf("a dead station's tile: %+v", h.Stations(12))
		}
	}
	h.Tick(nil) // her rules' favourite and runner-up: never the dead one
	if h.bindFav.URL == "http://gone" || h.bindAlt.URL == "http://gone" {
		t.Fatalf("her rules offered the dead station: fav %q alt %q", h.bindFav.URL, h.bindAlt.URL)
	}

	be.dead["http://calm"] = true // nothing plays: the search's stations dead too
	be.ops = nil
	h.tune("ambient", "", calm)
	if len(told) != 1 || told[0] != "http://calm" {
		t.Fatalf("her rules not told it stopped: %q (the player saw %q)", told, be.ops)
	}

	// her taste's only ambient station is a dead one: it is not chosen; a search finds one that plays
	be3 := &deadBackend{dead: map[string]bool{"http://gone": true}}
	h3 := New(nil)
	h3.Backend = be3
	h3.Search = func(context.Context, string, string) ([]Station, error) { return []Station{gone}, nil }
	h3.tune("ambient", "", Station{})
	h3.Search = func(context.Context, string, string) ([]Station, error) { return []Station{calm}, nil }
	be3.ops = nil
	h3.tune("ambient", "", Station{})
	if !slices.Equal(be3.ops, []string{"play http://calm"}) {
		t.Fatalf("her taste chose the dead station: %q", be3.ops)
	}

	ok := &deadBackend{}
	h2 := New(nil)
	h2.Backend = ok
	h2.OnGone = func(url string) { told = append(told, "CONTROL "+url) }
	h2.tune("jazz", "", Station{Name: "Jazz", URL: "http://jazz"})
	if strings.Join(ok.ops, "|") != "play http://jazz" || len(told) != 1 {
		t.Errorf("CONTROL: a station that plays: %q, told %q", ok.ops, told)
	}
}

// The directory's stations are tried MP3 and AAC first (Android's player opens those over HTTP; an Opus stream failed
// after 34 s on the Pixel, 2026-12-05), in its order within each kind. CONTROL: the order of stations of one kind is
// kept, and an unknown codec comes before Opus and Ogg.
func TestPlayableStationsFirst(t *testing.T) {
	sts := []Station{
		{Name: "Classic Vinyl HD Opus", Codec: "OPUS"},
		{Name: "Unknown", Codec: ""},
		{Name: "Smooth AAC", Codec: "AAC+"},
		{Name: "Jazz MP3", Codec: "MP3"},
		{Name: "Jazz HLS", Codec: "AAC", HLS: true},
		{Name: "Ogg", Codec: "OGG"},
	}
	preferPlayable(sts)
	var got []string
	for _, s := range sts {
		got = append(got, s.Name)
	}
	want := []string{"Smooth AAC", "Jazz MP3", "Unknown", "Jazz HLS", "Classic Vinyl HD Opus", "Ogg"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}
