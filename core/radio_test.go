package core

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// The app's player stopped without her (its stop button, a station that fails): her music rules and her voice know
// that nothing plays (the user's tablet, 2026-12-01: stopped by its button, and she slept after each reply as while
// it plays). What an older station's player tells late changes nothing; a failure is no skip of the person's.
func TestTheRadioStoppedWithoutHer(t *testing.T) {
	for _, person := range []bool{true, false} {
		var mu sync.Mutex
		var heard []bool
		rigMusic = &music.Host{
			Backend: music.HA{Call: func(context.Context, string, string, map[string]any) error { return nil }},
			Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
				return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
			},
		}
		rigLog = filepath.Join(t.TempDir(), "nina.db")
		r := newRig(t, tasks.All)
		r.k.Music.OnAudible = func(on bool) { mu.Lock(); heard = append(heard, on); mu.Unlock() }
		told := func() []bool { mu.Lock(); defer mu.Unlock(); return slices.Clone(heard) }
		play := func(genre string) {
			t.Helper()
			homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": genre})
			for i := 0; i < 60; i++ {
				if st, _, _, ok := r.k.Music.Playing(); ok && st.URL == "http://radio/"+genre {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatalf("%s never played", genre)
		}
		play("jazz")
		play("rock")
		if s, ok := r.k.RadioStopped("http://radio/jazz", person); ok || !r.k.Music.Audible() {
			t.Fatalf("CONTROL: the station before was reported, and rock stopped: %q", s)
		}
		if _, ok := r.k.RadioStopped("", person); ok {
			t.Fatal("CONTROL: no station was reported, and rock stopped")
		}
		s, ok := r.k.RadioStopped("http://radio/rock", person)
		for i := 0; i < 40 && r.k.Music.Audible(); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		if got := told(); !ok || s != "done" || r.k.Music.Audible() || !slices.Equal(got, []bool{true, false}) {
			t.Fatalf("person %v: %q %v, audible %v, her voice was told %v", person, s, ok, r.k.Music.Audible(), got)
		}
		if _, ok := r.k.RadioStopped("http://radio/rock", person); ok {
			t.Fatal("told twice")
		}
		time.Sleep(1500 * time.Millisecond) // the next beats
		if skipped := r.v.heard("moved on from rock"); skipped != person {
			t.Errorf("person %v: counted as their skip: %v", person, skipped)
		}
		play("jazz") // her rules play again
		r.stop()
		rigMusic, rigLog = nil, ""
	}
}
