package music

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// typedBackend: MPD's kind of player: a station's failure is a StationError, a down player any other error; it says
// whether the station is still heard (Sounder).
type typedBackend struct {
	recBackend
	silent map[string]bool // these give no sound
	down   bool            // the player itself is not reachable
	mu2    sync.Mutex
	quiet  bool // Sounding: the station playing went quiet
}

func (b *typedBackend) TypedStationErrors() {}
func (b *typedBackend) Play(_ context.Context, url string) error {
	b.add("play " + url)
	if b.down {
		return errors.New("mpd 127.0.0.1:6600: dial tcp: connection refused")
	}
	if b.silent[url] {
		return &StationError{Why: "gave no sound in 8 s"}
	}
	return nil
}
func (b *typedBackend) Sounding(context.Context) (bool, string, error) {
	b.mu2.Lock()
	defer b.mu2.Unlock()
	if b.quiet {
		return false, "the stream stalled", nil
	}
	return true, "", nil
}

type warnings struct {
	mu  sync.Mutex
	got []string
}

func (w *warnings) add(st Station, why string) {
	w.mu.Lock()
	w.got = append(w.got, st.Name+": "+why)
	w.mu.Unlock()
}
func (w *warnings) list() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.got...)
}

// The person's own station (its name, a tile, a favourite) that gives no sound is not swapped for another of its kind:
// she warns (the user, 2026-12-06: "when a station doesn't deliver music after a few seconds, the user or Nina should
// get a warning to switch to another station"), her rules are told it stopped, and her Radio card keeps the warning.
// CONTROL: a station she chose herself for a genre gives way to the next of its kind, as before, with no warning.
func TestThePersonsSilentStationIsWarnedNotSwapped(t *testing.T) {
	jazz1 := Station{Name: "Silent Jazz", URL: "http://silent", Tags: []string{"jazz"}}
	jazz2 := Station{Name: "Live Jazz", URL: "http://live", Tags: []string{"jazz"}}
	be := &typedBackend{silent: map[string]bool{"http://silent": true}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: jazz1, At: 1}, {Kind: "tuned", Genre: "jazz", Station: jazz2, At: 2}})
	h.Backend = be
	h.Search = func(context.Context, string, string) ([]Station, error) { return nil, nil }
	w := &warnings{}
	h.OnWarn = w.add
	var gone []string
	h.OnGone = func(url string) { gone = append(gone, url) }

	h.tune("gx", "Silent Jazz", Station{})
	if be.saw("play http://live") {
		t.Fatalf("the person's pick was swapped for another station: %q", be.ops)
	}
	if g := w.list(); len(g) != 1 || !strings.Contains(g[0], "Silent Jazz: gave no sound") {
		t.Fatalf("warning: %q", g)
	}
	if len(gone) != 1 || gone[0] != "http://silent" {
		t.Fatalf("her rules not told it stopped: %q", gone)
	}
	if n := h.Radio(); n.Warn == nil || n.Warn.Station != "Silent Jazz" {
		t.Fatalf("her card's warning: %+v", n)
	}

	// CONTROL: her own choice of a genre: the next of its kind, silently
	be2 := &typedBackend{silent: map[string]bool{"http://silent": true}}
	h2 := New([]Event{{Kind: "tuned", Genre: "jazz", Station: jazz1, At: 1}, {Kind: "tuned", Genre: "jazz", Station: jazz2, At: 2}})
	h2.Backend = be2
	h2.Search = func(context.Context, string, string) ([]Station, error) { return nil, nil }
	w2 := &warnings{}
	h2.OnWarn = w2.add
	h2.tuneTo("jazz", "", jazz1, nil, false)
	if !be2.saw("play http://live") || len(w2.list()) != 0 {
		t.Fatalf("CONTROL: her genre choice: ops %q, warnings %q", be2.ops, w2.list())
	}
	if n := h2.Radio(); n.Station != "Live Jazz" || n.State != "playing" || n.Warn != nil {
		t.Fatalf("CONTROL: now playing: %+v", n)
	}
}

// A player that is not reachable says nothing of the station: none set aside (the user, 2026-12-06: every station tried
// while Home Assistant's player was away vanished from her Radio card for a day), no other tried, and the warning names
// the player. CONTROL: a station that gives no sound is set aside, as before.
func TestADownPlayerSetsNoStationAside(t *testing.T) {
	st := Station{Name: "France Inter", URL: "http://fi", Tags: []string{"news"}}
	be := &typedBackend{down: true}
	h := New([]Event{{Kind: "tuned", Genre: "news", Station: st, At: 1}})
	h.Backend = be
	w := &warnings{}
	h.OnWarn = w.add
	h.tune("gx", "France Inter", Station{})
	if g := w.list(); len(g) != 1 || !strings.Contains(g[0], "the player is not reachable") {
		t.Fatalf("warning: %q", g)
	}
	if ls := h.Stations(12); len(ls) != 1 || ls[0].Name != "France Inter" {
		t.Fatalf("the station was set aside for the player's fault: %+v", ls)
	}
	be.down, be.silent = false, map[string]bool{"http://fi": true}
	h.tune("gx", "France Inter", Station{})
	if ls := h.Stations(12); len(ls) != 0 {
		t.Fatalf("CONTROL: a silent station still listed: %+v", ls)
	}
}

// Her Radio card as a car radio's (the user, 2026-12-06): ⏮ the station before, ⭐ a favourite kept for good (in her
// log: a new host from it has it, first on the card), 🔇 the player at 0 with its volume kept.
func TestPrevFavouriteAndMute(t *testing.T) {
	a := Station{Name: "Alpha", URL: "http://a", Tags: []string{"pop"}}
	b := Station{Name: "Beta", URL: "http://b", Tags: []string{"pop"}}
	be := &typedBackend{}
	h := New([]Event{{Kind: "tuned", Genre: "pop", Station: a, At: 1}, {Kind: "tuned", Genre: "pop", Station: b, At: 2}})
	h.Backend = be
	var saved []Event
	h.Save = func(e Event) { saved = append(saved, e) }
	if err := h.Prev(); err == nil {
		t.Fatal("a station before, with nothing played yet")
	}
	h.tune("gx", "Alpha", Station{})
	h.tune("gx", "Beta", Station{})
	if n := h.Radio(); n.Station != "Beta" || n.Prev != "Alpha" {
		t.Fatalf("now: %+v", n)
	}
	if err := h.Prev(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && h.Radio().Station != "Alpha"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n := h.Radio(); n.Station != "Alpha" || n.Prev != "Beta" {
		t.Fatalf("⏮: %+v", n)
	}

	if err := h.Fav("Beta", true); err != nil {
		t.Fatal(err)
	}
	if err := h.Fav("Nobody FM", true); err == nil {
		t.Fatal("CONTROL: a favourite of no station")
	}
	h2 := New(append([]Event{{Kind: "tuned", Genre: "pop", Station: a, At: 1}, {Kind: "tuned", Genre: "pop", Station: b, At: 2}}, saved...))
	if ls := h2.Stations(12); len(ls) == 0 || ls[0].Name != "Beta" || !ls[0].Fav {
		t.Fatalf("the favourite, kept and first: %+v", ls)
	}
	if err := h2.Fav("Beta", false); err != nil {
		t.Fatal(err)
	}
	if ls := h2.Stations(12); ls[0].Fav && ls[0].Name == "Beta" {
		t.Fatalf("taken away, still a favourite: %+v", ls)
	}

	h.Mute(true)
	if n := h.Radio(); !n.Muted {
		t.Fatalf("🔇: %+v", n)
	}
	h.Mute(false)
	if n := h.Radio(); n.Muted {
		t.Fatalf("🔇 off: %+v", n)
	}
}

// A station that goes quiet while playing (the user, 2026-12-06): the watch's second reading without sound. The
// person's pick: a warning and her rules told it stopped. Her own choice: OnSilent (the next of its kind). CONTROL: a
// pause for the person and her (Hush) is no silence.
func TestTheWatchHearsAStationGoQuiet(t *testing.T) {
	st := Station{Name: "Radio X", URL: "http://x", Tags: []string{"rock"}}
	mk := func() (*Host, *typedBackend, *warnings, *[]string, *[]string) {
		be := &typedBackend{}
		h := New([]Event{{Kind: "tuned", Genre: "rock", Station: st, At: 1}})
		h.Backend = be
		w := &warnings{}
		h.OnWarn = w.add
		var gone, silent []string
		h.OnGone = func(u string) { gone = append(gone, u) }
		h.OnSilent = func(u string) { silent = append(silent, u) }
		return h, be, w, &gone, &silent
	}
	read := func(h *Host, be *typedBackend, n int) {
		h.mu.Lock()
		h.grace = time.Time{}
		h.mu.Unlock()
		for i := 0; i < n; i++ {
			h.watchOnce(context.Background(), be)
		}
	}

	h, be, w, gone, silent := mk()
	h.tune("gx", "Radio X", Station{})
	read(h, be, 3)
	if len(w.list())+len(*gone)+len(*silent) != 0 {
		t.Fatalf("a station heard was taken for quiet: %q %q %q", w.list(), *gone, *silent)
	}
	be.mu2.Lock()
	be.quiet = true
	be.mu2.Unlock()
	read(h, be, 1)
	if len(*gone) != 0 {
		t.Fatal("one reading without sound is not yet quiet")
	}
	read(h, be, 1)
	if g := w.list(); len(g) != 1 || !strings.Contains(g[0], "stalled") || len(*gone) != 1 || len(*silent) != 0 {
		t.Fatalf("the person's pick gone quiet: warnings %q gone %q silent %q", g, *gone, *silent)
	}

	h, be, w, gone, silent = mk()
	h.tuneTo("rock", "", st, nil, false)
	be.quiet = true
	read(h, be, 2)
	if len(*silent) != 1 || len(w.list()) != 0 {
		t.Fatalf("her own choice gone quiet: silent %q warnings %q", *silent, w.list())
	}

	h, be, w, gone, silent = mk()
	h.tune("gx", "Radio X", Station{})
	be.quiet = true
	h.Hush()
	read(h, be, 3)
	if len(w.list())+len(*gone)+len(*silent) != 0 {
		t.Fatalf("CONTROL: a pause taken for quiet: %q %q %q", w.list(), *gone, *silent)
	}
}

// A station's name typed (or said) is looked up by its name: not answered by her taste with any station of hers (the
// user, 2026-12-06: "Radio Swiss Jazz" played BBC Radio 6 Music); the search's stations called so first; none called so:
// she warns it was not found and nothing else plays. CONTROL: a genre is still her taste's choice.
func TestANameTypedIsLookedUpByItsName(t *testing.T) {
	bbc := Station{Name: "BBC Radio 6 Music", URL: "http://bbc6", Tags: []string{"jazz", "electronic"}}
	swiss := Station{Name: "Radio Swiss Jazz", URL: "http://swiss", Tags: []string{"jazz"}}
	other := Station{Name: "Jazz FM", URL: "http://jazzfm", Tags: []string{"jazz"}}
	charts := Station{Name: "# TOP 100 DJ CHARTS - DJ REMIX & CHARTS RADIO", URL: "http://charts", Tags: []string{"edm"}}
	be := &typedBackend{}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: bbc, At: 1}})
	h.Backend = be
	var asked string
	h.Search = func(_ context.Context, tag, q string) ([]Station, error) {
		asked = tag + "|" + q
		if q == "Nowhere Radio" {
			return []Station{other}, nil
		}
		return []Station{charts, other, swiss}, nil // one shared word ("radio", "jazz") is no match
	}
	w := &warnings{}
	h.OnWarn = w.add
	h.Named("Radio Swiss Jazz")
	h.tune("gx", "Radio Swiss Jazz", Station{})
	if asked != "|Radio Swiss Jazz" || !be.saw("play http://swiss") || be.saw("play http://bbc6") || be.saw("play http://charts") {
		t.Fatalf("searched %q, played %q", asked, be.ops)
	}
	h.Named("Nowhere Radio")
	h.tune("gx", "Nowhere Radio", Station{})
	if g := w.list(); len(g) != 1 || !strings.Contains(g[0], "Nowhere Radio: was not found") {
		t.Fatalf("not found: %q (played %q)", g, be.ops)
	}
	if be.saw("play http://jazzfm") {
		t.Fatalf("a station of another name played for it: %q", be.ops)
	}
	be2 := &typedBackend{}
	h2 := New(nil)
	h2.Backend = be2
	h2.Search = func(context.Context, string, string) ([]Station, error) { return []Station{bbc}, nil } // no "jazz" in its name
	w2 := &warnings{}
	h2.OnWarn = w2.add
	h2.tune("jazz", "", Station{})
	if !be2.saw("play http://bbc6") || len(w2.list()) != 0 {
		t.Fatalf("CONTROL: a genre is not looked up by name: played %q, warnings %q", be2.ops, w2.list())
	}
}

// The person's station gone quiet is told to her rules through OnStopped, which puts nothing in its place (the user,
// 2026-12-06: a warning, not Heart 80s instead of BBC Radio 6 Music). CONTROL: with no OnStopped, OnGone as before.
func TestAQuietPickIsStoppedNotReplaced(t *testing.T) {
	st := Station{Name: "Radio X", URL: "http://x", Tags: []string{"rock"}}
	be := &typedBackend{silent: map[string]bool{"http://x": true}}
	h := New([]Event{{Kind: "tuned", Genre: "rock", Station: st, At: 1}})
	h.Backend = be
	var stopped, gone []string
	h.OnStopped = func(u string) { stopped = append(stopped, u) }
	h.OnGone = func(u string) { gone = append(gone, u) }
	h.tune("gx", "Radio X", Station{})
	if len(stopped) != 1 || len(gone) != 0 {
		t.Fatalf("stopped %q, gone %q", stopped, gone)
	}
	h.OnStopped = nil
	h.tune("gx", "Radio X", Station{})
	if len(gone) != 1 {
		t.Fatalf("CONTROL: no OnStopped: gone %q", gone)
	}
}

// Why in plain words (the user, 2026-12-06): no URL, code or decoder in what she says.
func TestPlainWhy(t *testing.T) {
	for in, want := range map[string]string{
		"did not play: Failed to decode https://x.fm/?a; CURL failed: The requested URL returned error: 404": "is off the air",
		"gave no sound in 8 s":        "gave no sound",
		"the stream stalled":          "went silent",
		"the player is not reachable": "could not play: the player is not answering",
		"was not found":               "was not found",
	} {
		if got := PlainWhy(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Her Radio card's search (the user, 2026-12-06): several stations called so are kept as its list until the search is
// cleared, each played by its id (that very stream); cleared, her list again. CONTROL: a name with none: an error, no list.
func TestTheSearchListsItsStationsUntilCleared(t *testing.T) {
	a := Station{Name: "Radio Swiss Jazz", URL: "http://rsj/aac", Tags: []string{"jazz"}}
	b := Station{Name: "Radio Swiss Jazz", URL: "http://rsj/mp3", Tags: []string{"jazz"}}
	c := Station{Name: "Radio Swiss Pop", URL: "http://rsp", Tags: []string{"pop"}}
	be := &typedBackend{}
	h := New(nil)
	h.Backend = be
	h.Search = func(context.Context, string, string) ([]Station, error) { return []Station{a, c, b, a}, nil }
	found, err := h.Find(context.Background(), "swiss jazz")
	if err != nil || len(found) != 2 {
		t.Fatalf("found %+v %v", found, err)
	}
	if n := h.Radio(); n.Query != "swiss jazz" || len(n.Found) != 2 {
		t.Fatalf("her card's list: %+v", n)
	}
	if err := h.PlayID(b.ID()); err != nil {
		t.Fatal(err)
	}
	be.wait(t, "play http://rsj/mp3")
	if _, err := h.Find(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if n := h.Radio(); n.Query != "" || len(n.Found) != 0 {
		t.Fatalf("cleared: %+v", n)
	}
	h.Search = func(context.Context, string, string) ([]Station, error) { return []Station{c}, nil }
	if _, err := h.Find(context.Background(), "swiss jazz"); err == nil || h.Radio().Query != "" {
		t.Fatalf("CONTROL: none called so: %v %+v", err, h.Radio())
	}
}

// The phone's player reports a station gone mid-play (its error, the stream ended) with no watch (the user, 2026-12-06:
// the radio on Android as on Pascal): the person's pick is warned (FailedPick true); her own choice is not (false: the
// next of its kind, Replace).
func TestAPhonesStoppedPickIsWarned(t *testing.T) {
	st := Station{Name: "Radio X", URL: "http://x", Tags: []string{"rock"}}
	h := New([]Event{{Kind: "tuned", Genre: "rock", Station: st, At: 1}})
	h.Backend = &recBackend{}
	w := &warnings{}
	h.OnWarn = w.add
	h.tune("gx", "Radio X", Station{})
	if !h.FailedPick("http://x") || len(w.list()) != 1 {
		t.Fatalf("the person's pick: %q", w.list())
	}
	h.tuneTo("rock", "", st, nil, false)
	if h.FailedPick("http://x") || len(w.list()) != 1 {
		t.Fatalf("CONTROL: her own choice warned: %q", w.list())
	}
	if h.FailedPick("http://other") {
		t.Fatal("CONTROL: another station")
	}
}

type volBackend struct {
	recBackend
	set func(float64)
}

func (b *volBackend) Volume(_ context.Context, v float64) error { b.set(v); return nil }

// The radio's volume is the person's own (the user, 2026-12-06: apart from her voice's, a preference): + and - step it
// by 0.1, it is kept (a new host from her log has it) and it is what a station plays at, over the mood's level.
func TestTheRadiosVolumeIsThePersons(t *testing.T) {
	var mu sync.Mutex
	var vols []float64
	be := &volBackend{set: func(v float64) { mu.Lock(); vols = append(vols, v); mu.Unlock() }}
	st := Station{Name: "J", URL: "http://j", Tags: []string{"jazz"}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: st, At: 1}})
	h.Backend = be
	var saved []Event
	h.Save = func(e Event) { saved = append(saved, e) }
	h.OnEvent("up", nil, nil)
	h.OnEvent("up", nil, nil)
	time.Sleep(30 * time.Millisecond)
	h.mu.Lock()
	v := h.volume()
	h.mu.Unlock()
	if v < 0.49 || v > 0.51 { // 0.3 to start, two steps
		t.Fatalf("volume %.2f, want 0.5", v)
	}
	h2 := New(append([]Event{{Kind: "tuned", Genre: "jazz", Station: st, At: 1}}, saved...))
	h2.mu.Lock()
	v2 := h2.volume()
	h2.mu.Unlock()
	if v2 != v {
		t.Fatalf("not kept: %.2f", v2)
	}
	h2.OnConcluded("mood_play[M=sleep,X=none,O=ambient]", []string{"engage(ambient,of_mood)", "moody(sleep)"}, nil) // the mood's level does not override it
	time.Sleep(10 * time.Millisecond)
	h2.mu.Lock()
	v3 := h2.volume()
	h2.mu.Unlock()
	if v3 != v {
		t.Fatalf("the mood took it: %.2f", v3)
	}
}

// Her Radio card's + and - step the volume whoever started the station: one picked on the card (PlayID) plays without
// her music rules, which then do not step it (the maintainer, 2026-12-06: on the tablet the buttons did nothing).
func TestTheCardsButtonsStepTheVolume(t *testing.T) {
	var mu sync.Mutex
	var vols []float64
	be := &volBackend{set: func(v float64) { mu.Lock(); vols = append(vols, v); mu.Unlock() }}
	st := Station{Name: "J", URL: "http://j", Tags: []string{"jazz"}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: st, At: 1}})
	h.Backend = be
	var saved []Event
	h.Save = func(e Event) { saved = append(saved, e) }
	if v := h.Step(true); v < 0.39 || v > 0.41 { // 0.3 to start
		t.Fatalf("a step up: %.2f, want 0.4", v)
	}
	if v := h.Step(false); v < 0.29 || v > 0.31 {
		t.Fatalf("a step down: %.2f, want 0.3", v)
	}
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	n := len(vols)
	mu.Unlock()
	if n != 2 || len(saved) != 2 || saved[1].Kind != "volume" {
		t.Fatalf("the player set %d times, %d kept: %+v", n, len(saved), saved)
	}
}

// Words that are a known station's name but for its generic words ("radio", "the", "fm", "station") name that station
// (revisor's Pascal check, 2026-12-18: with Radio Swiss Jazz playing, "Play Radio Swiss Jazz" came as the words "Swiss
// Jazz", which her taste answered with BBC Radio 6 Music; she then said "Already playing", and the rules unlearned
// Swiss Jazz). CONTROL: a genre's word ("jazz") is no station's name, and stays her taste's.
func TestAStationsNameWithoutItsGenericWordsNamesIt(t *testing.T) {
	bbc := Station{Name: "BBC Radio 6 Music", URL: "http://bbc6", Tags: []string{"jazz", "electronic"}}
	swiss := Station{Name: "Radio Swiss Jazz", URL: "http://swiss", Tags: []string{"jazz"}}
	h := New([]Event{{Kind: "tuned", Genre: "jazz", Station: bbc, At: 1}, {Kind: "tuned", Genre: "gx", Words: "quiet jazz", Station: swiss, At: 2}})
	for _, words := range []string{"Swiss Jazz", "radio swiss jazz", "the Swiss Jazz station"} {
		h.mu.Lock()
		c := h.choose("gx", words, Station{})
		h.mu.Unlock()
		if c.st.URL != swiss.URL || !c.picked {
			t.Errorf("%q: %q (picked %v)", words, c.st.Name, c.picked)
		}
	}
	for _, words := range []string{"jazz", "radio", "swiss jazz music"} {
		h.mu.Lock()
		c := h.choose("gx", words, Station{})
		h.mu.Unlock()
		if c.picked {
			t.Errorf("CONTROL: %q named %q", words, c.st.Name)
		}
	}
}
