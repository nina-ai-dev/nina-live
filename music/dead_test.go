package music

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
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

// "Just start next station" (the maintainer, 2026-12-05): a station of her list that will not play gives way at once
// to the genre's next station she knows, with no search between, and nobody is told; it is marked and not picked
// again. CONTROL: when her list is used up, a search finds the next; only when nothing plays at all is she told.
func TestTheNextKnownStationStartsAtOnce(t *testing.T) {
	gone := Station{Name: "Opus FM", URL: "http://opus", Tags: []string{"jazz"}, Codec: "OPUS"}
	smooth := Station{Name: "Smooth", URL: "http://smooth", Tags: []string{"jazz"}, Codec: "MP3"}
	be := &deadBackend{dead: map[string]bool{"http://opus": true}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: gone, At: 1}, {Kind: "tuned", Genre: "jazz", Station: smooth, At: 2}})
	h.Backend = be
	searches := 0
	h.Search = func(context.Context, string, string) ([]Station, error) { searches++; return nil, nil }
	var told []string
	h.OnGone = func(url string) { told = append(told, url) }
	h.tune("jazz", "", gone) // her rules chose it (their favourite)
	if !slices.Equal(be.ops, []string{"play http://opus", "play http://smooth"}) {
		t.Fatalf("the player saw %q", be.ops)
	}
	if st, _, _, ok := h.Playing(); !ok || st.URL != "http://smooth" || searches != 0 || len(told) != 0 {
		t.Fatalf("playing %v %v, %d searches, told %q, the player saw %q", st.URL, ok, searches, told, be.ops)
	}
	be.ops = nil
	h.tune("jazz", "", Station{})
	if slices.Contains(be.ops, "play http://opus") {
		t.Fatalf("the failed station picked again: %q", be.ops)
	}

	// CONTROL: her list used up: a search, then she is told only when nothing plays
	be2 := &deadBackend{dead: map[string]bool{"http://opus": true, "http://found": true}}
	h2 := New([]Event{{Kind: "tuned", Genre: "jazz", Station: gone, At: 1}})
	h2.Backend = be2
	s2 := 0
	h2.Search = func(context.Context, string, string) ([]Station, error) {
		s2++
		return []Station{{Name: "Found", URL: "http://found", Tags: []string{"jazz"}}}, nil
	}
	var told2 []string
	h2.OnGone = func(url string) { told2 = append(told2, url) }
	h2.tune("jazz", "", gone)
	if s2 != 1 || len(told2) != 1 {
		t.Fatalf("CONTROL: %d searches, told %q, the player saw %q", s2, told2, be2.ops)
	}
}

// Her Radio card's "another station" (the maintainer, 2026-12-05: directly, not through her voice): the genre's next
// station she knows plays; one that will not play gives way to the next, silently. CONTROL: with nothing playing, Next
// is an error and nothing plays.
func TestNextPlaysTheGenresNextStation(t *testing.T) {
	a := Station{Name: "A Jazz", URL: "http://a", Tags: []string{"jazz"}, Codec: "MP3"}
	b := Station{Name: "B Jazz", URL: "http://b", Tags: []string{"jazz"}, Codec: "OPUS"}
	c := Station{Name: "C Jazz", URL: "http://c", Tags: []string{"jazz"}, Codec: "MP3"}
	be := &deadBackend{dead: map[string]bool{"http://b": true}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: a, At: 1}, {Kind: "tuned", Genre: "jazz", Station: b, At: 2}, {Kind: "tuned", Genre: "jazz", Station: c, At: 3}})
	h.Backend = be
	h.Search = func(context.Context, string, string) ([]Station, error) {
		t.Error("searched with stations known")
		return nil, nil
	}
	if err := h.Next(); err == nil {
		t.Fatal("CONTROL: Next with nothing playing")
	}
	if len(be.ops) != 0 {
		t.Fatalf("CONTROL: played %q", be.ops)
	}
	h.tune("jazz", "", a)
	be.ops = nil
	if err := h.Next(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if st, _, _, ok := h.Playing(); ok && st.URL != "http://a" && st.URL != "http://b" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	be.mu.Lock()
	ops := append([]string(nil), be.ops...)
	be.mu.Unlock()
	if st, _, _, ok := h.Playing(); !ok || st.URL != "http://c" || slices.Contains(ops, "play http://a") {
		t.Fatalf("playing %v, the player saw %q", st.URL, ops)
	}
}

// A station that stops by itself while it plays (the stream ended, the player's error) gives way to the genre's next,
// silently, and is marked. CONTROL: another station's end (not the one playing) changes nothing.
func TestAStationThatFailsWhilePlayingIsReplaced(t *testing.T) {
	a := Station{Name: "A Jazz", URL: "http://a", Tags: []string{"jazz"}}
	c := Station{Name: "C Jazz", URL: "http://c", Tags: []string{"jazz"}}
	be := &deadBackend{dead: map[string]bool{}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: a, At: 1}, {Kind: "tuned", Genre: "jazz", Station: c, At: 2}})
	h.Backend = be
	h.tune("jazz", "", a)
	if h.Replace("http://other") {
		t.Fatal("CONTROL: replaced for another station's end")
	}
	if !h.Replace("http://a") {
		t.Fatal("not replaced")
	}
	for i := 0; i < 200; i++ {
		if st, _, _, ok := h.Playing(); ok && st.URL == "http://c" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.mu.Lock()
	_, marked := h.dead[a.ID()]
	h.mu.Unlock()
	if st, _, _, _ := h.Playing(); st.URL != "http://c" || !marked {
		t.Fatalf("playing %q, marked %v", st.URL, marked)
	}
}

// A player that opens nothing (down for a while): her tune tries at most its six, her rules are told once, and the
// station it reports gone is not replaced again by a second round that would mark the whole list dead (review,
// 2026-12-05). CONTROL: a station failing while playing, not marked yet, is replaced.
func TestADownPlayerIsOneRoundNotTheWholeList(t *testing.T) {
	var known []Event
	for i := 0; i < 8; i++ {
		known = append(known, Event{Kind: "tuned", Genre: "jazz", Station: Station{Name: fmt.Sprintf("J%d", i), URL: fmt.Sprintf("http://j%d", i), Tags: []string{"jazz"}}, At: float64(i + 1)})
	}
	be := &failAll{}
	h := New(known)
	h.Backend = be
	h.Search = func(context.Context, string, string) ([]Station, error) {
		var out []Station
		for i := 0; i < 30; i++ {
			out = append(out, Station{Name: fmt.Sprintf("S%d", i), URL: fmt.Sprintf("http://s%d", i), Tags: []string{"jazz"}})
		}
		return out, nil
	}
	var mu sync.Mutex
	told := 0
	h.OnGone = func(url string) { // as core's RadioStopped: replaced, else her rules told
		if !h.Replace(url) {
			mu.Lock()
			told++
			mu.Unlock()
		}
	}
	h.tune("jazz", "", known[0].Station)
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if n := be.count(); n > 6 || told != 1 {
		t.Fatalf("%d plays, told %d", n, told)
	}
}

type failAll struct {
	mu sync.Mutex
	n  int
}

func (b *failAll) Play(context.Context, string) error {
	b.mu.Lock()
	b.n++
	b.mu.Unlock()
	return errors.New("down")
}
func (b *failAll) Stop(context.Context) error { return nil }
func (b *failAll) Volume(context.Context, float64) error {
	return nil
}
func (b *failAll) count() int { b.mu.Lock(); defer b.mu.Unlock(); return b.n }

// "Another station" never brings back the station just left: its next, when that will not play, is another (a
// search), not the skipped one (review, 2026-12-05). CONTROL: the station that will play is played.
func TestNextNeverBringsBackTheOneLeft(t *testing.T) {
	a := Station{Name: "A Jazz", URL: "http://a", Tags: []string{"jazz"}}
	c := Station{Name: "C Jazz", URL: "http://c", Tags: []string{"jazz"}}
	d := Station{Name: "D Jazz", URL: "http://d", Tags: []string{"jazz"}}
	be := &deadBackend{dead: map[string]bool{"http://c": true}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: a, At: 1}, {Kind: "tuned", Genre: "jazz", Station: c, At: 2}})
	h.Backend = be
	h.Search = func(context.Context, string, string) ([]Station, error) { return []Station{a, d}, nil }
	h.tune("jazz", "", a)
	be.ops = nil
	if err := h.Next(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if st, _, _, ok := h.Playing(); ok && st.URL == "http://d" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	be.mu.Lock()
	ops := append([]string(nil), be.ops...)
	be.mu.Unlock()
	if slices.Contains(ops, "play http://a") {
		t.Fatalf("the station left came back: %q", ops)
	}
	if st, _, _, _ := h.Playing(); st.URL != "http://d" {
		t.Fatalf("CONTROL: playing %q, the player saw %q", st.URL, ops)
	}
}
