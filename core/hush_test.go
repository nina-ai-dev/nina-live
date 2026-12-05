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

// The radio through her rules while the person and she talk (the maintainer, 2026-12-05): her name stops it (the
// dialogue's Hush, a player that cannot pause: Home Assistant's), her sleep plays it again (Continue). CONTROL: the
// person's "stop" while she listens: her sleep plays nothing; nothing playing: nothing played.
func TestHushAndContinueThroughTheRules(t *testing.T) {
	var mu sync.Mutex
	var ops []string
	rigMusic = &music.Host{Backend: haMusic{Call: func(_ context.Context, _, service string, data map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		switch service {
		case "play_media":
			ops = append(ops, "play "+data["media_content_id"].(string))
		case "media_stop":
			ops = append(ops, "stop")
		}
		return nil
	}},
		Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
			return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
		}}
	rigLog = filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigMusic, rigLog = nil, "" }()
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(ops) == 0 {
			return ""
		}
		return ops[len(ops)-1]
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(ops) }
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 60 && !ok(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !ok() {
			t.Fatalf("never: %s (%q)", what, ops)
		}
	}
	r := newRig(t, tasks.All)
	r.k.Music.Hush() // CONTROL: nothing playing
	r.k.Music.Continue()
	if count() != 0 {
		t.Fatalf("nothing playing: %q", ops)
	}
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "jazz"})
	waitFor("jazz", func() bool { return last() == "play http://radio/jazz" })
	r.k.Music.Hush()
	if last() != "stop" {
		t.Fatalf("her name: %q", ops)
	}
	time.Sleep(1500 * time.Millisecond) // the rules' beats: nothing brings it back while she listens
	if last() != "stop" {
		t.Fatalf("back before her sleep: %q", ops)
	}
	r.k.Music.Continue()
	if last() != "play http://radio/jazz" {
		t.Fatalf("her sleep: %q", ops)
	}
	r.k.Music.Hush()
	homeCall(t, r.k, "home_music", map[string]any{"intent": "STOP"}) // "stop the radio" while she listens
	time.Sleep(500 * time.Millisecond)
	n := count()
	r.k.Music.Continue()
	time.Sleep(300 * time.Millisecond)
	if count() != n || last() != "stop" {
		t.Fatalf("CONTROL: stopped by the person, played again at her sleep: %q", ops)
	}
}
