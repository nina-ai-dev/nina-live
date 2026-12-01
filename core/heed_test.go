package core

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Her name heard: the music goes down at once, by its own rules, not at their next tick (here, half a minute away).
func TestHerNameTurnsTheMusicDownAtOnce(t *testing.T) {
	var mu sync.Mutex
	var vols []float64
	rigMusic = &music.Host{
		Backend: music.HA{Call: func(_ context.Context, _, service string, data map[string]any) error {
			if service == "volume_set" {
				mu.Lock()
				vols = append(vols, data["volume_level"].(float64))
				mu.Unlock()
			}
			return nil
		}},
		Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
			return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
		},
	}
	rigLog = filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigMusic, rigLog = nil, "" }()
	rigBeat = 30 * time.Second
	defer func() { rigBeat = 0 }()
	r := newRig(t, tasks.All)
	stop, stopped := make(chan struct{}), make(chan struct{}) // the request is decided in a beat: these, until it plays
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				r.k.Home.Beat()
			}
		}
	}()
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "jazz"})
	for i := 0; i < 60 && !r.k.Music.Audible(); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	r.k.Floor("FREEu")
	time.Sleep(300 * time.Millisecond)
	close(stop)
	<-stopped // no beat any more but the one her name asks for
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	vols = nil
	mu.Unlock()
	last := func() (float64, int) {
		mu.Lock()
		defer mu.Unlock()
		if len(vols) == 0 {
			return 1, 0
		}
		return vols[len(vols)-1], len(vols)
	}
	full := 0.3 // the host's own volume
	from := time.Now()
	r.k.Heed(true)
	for i := 0; i < 50; i++ {
		if v, n := last(); n > 0 && v < full {
			t.Logf("down to %.2f after %d ms", v, time.Since(from).Milliseconds())
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v, n := last(); n == 0 || v >= full {
		t.Fatalf("the music is not down half a second after her name: %v (%d)", v, n)
	}
}
