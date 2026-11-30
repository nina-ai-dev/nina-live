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

// One sound at a time, through her rules (the music package's yield and resume, the user, 2026-11-29): a video with
// its sound pauses the radio, its end plays the station again after a 2 s pause; with no radio, a video's edges change nothing.
func TestAVideoPausesTheRadioThroughTheRules(t *testing.T) {
	var mu sync.Mutex
	var ops []string
	fake := &music.Host{Backend: music.HA{Call: func(_ context.Context, domain, service string, data map[string]any) error {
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
	rigMusic, rigLog = fake, filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigMusic, rigLog = nil, "" }()
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(ops) == 0 {
			return ""
		}
		return ops[len(ops)-1]
	}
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
	r.k.Music.Video(true) // no radio yet: nothing to pause
	time.Sleep(400 * time.Millisecond)
	r.k.Music.Video(false)
	time.Sleep(400 * time.Millisecond)
	if len(ops) != 0 {
		t.Fatalf("a video with no radio: %q", ops)
	}
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "jazz"})
	waitFor("jazz", func() bool { return last() == "play http://radio/jazz" })
	r.k.Music.Video(true)
	waitFor("paused for the video", func() bool { return last() == "stop" && !r.k.Music.Audible() })
	r.k.Music.Video(false)
	time.Sleep(time.Second) // its pause (music.Host.ResumeAfter, 2 s): still quiet
	if last() != "stop" || r.k.Music.Audible() {
		t.Fatalf("the radio back before the video's pause: %q", ops)
	}
	waitFor("back after it", func() bool { return last() == "play http://radio/jazz" && r.k.Music.Audible() })
	// a second time: the rules' tokens came back to audible
	r.k.Music.Video(true)
	waitFor("paused again", func() bool { return last() == "stop" })
	// a video closed and another opened within the pause: the radio stays quiet
	r.k.Music.Video(false)
	time.Sleep(500 * time.Millisecond)
	r.k.Music.Video(true)
	time.Sleep(2500 * time.Millisecond)
	if last() != "stop" || r.k.Music.Audible() {
		t.Fatalf("a video again within the pause: the radio came back over it: %q", ops)
	}
	homeCall(t, r.k, "home_music", map[string]any{"intent": "STOP"})
	r.k.Music.Video(false)
	time.Sleep(500 * time.Millisecond)
	if last() != "stop" || r.k.Music.Audible() {
		t.Fatalf("stopped during the video, then it ended: %q (audible %v)", ops, r.k.Music.Audible())
	}
	time.Sleep(300 * time.Millisecond)
	if r.v.heard("moved on from jazz") {
		t.Fatal("stopped while paused for a video: counted as a skip")
	}
}
