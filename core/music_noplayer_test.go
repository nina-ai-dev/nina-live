package core

import (
	"context"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

type takesAll struct{}

func (takesAll) Play(context.Context, string) error { return nil }
func (takesAll) Stop(context.Context) error         { return nil }
func (takesAll) Volume(context.Context, float64) error {
	return nil
}

// No player on this machine: her music card's rules say so, and no station is named over silence (nina-home,
// 2026-12-09: "I switch to jazz (Anon.FM)", nothing played), from the first call on. CONTROL: with a player the same
// card plays.
func TestMusicWithoutAPlayerSaysSo(t *testing.T) {
	defer func() { rigMusic = nil }()
	call := func(r *rig, args map[string]any) (string, string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		o := r.k.Call(ctx, "home_music", args)
		return o.Status, o.Text
	}
	rigMusic = &music.Host{}
	r := newRig(t, tasks.All)
	for _, args := range []map[string]any{{"intent": "SOMETHING"}, {"intent": "PLAY", "genre": "jazz"}, {"intent": "PLAY", "genre": "something for reading"},
		{"intent": "AGAIN"}, {"intent": "LOUDER"}, {"intent": "QUIETER"}, {"intent": "STOP"}} {
		if st, text := call(r, args); st != "refused" || text != music.NoPlayer {
			t.Errorf("%v without a player: %s %q", args, st, text)
		}
	}
	// nothing is said of it unasked: she had it as an info note at every start while a rule did this (2026-12-14)
	_ = r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "event" && e.Key == "music" {
			t.Errorf("said of itself: %s", e.Data)
		}
		return nil
	}, "reasoning")
	// a player comes while she runs: the card plays
	r.k.Music.Backend = takesAll{}
	r.k.Music.Search = func(_ context.Context, tag, _ string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}
	if st, text := call(r, map[string]any{"intent": "PLAY", "genre": "jazz"}); st != "done" {
		t.Errorf("once there is a player: %s %q", st, text)
	}
	rigMusic = &music.Host{Backend: takesAll{}, Search: func(_ context.Context, tag, _ string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}}
	if st, text := call(newRig(t, tasks.All), map[string]any{"intent": "PLAY", "genre": "jazz"}); st != "done" {
		t.Errorf("CONTROL: with a player: %s %q", st, text)
	}
	if (&music.Host{}).HasPlayer() || !(&music.Host{Backend: takesAll{}}).HasPlayer() || (*music.Host)(nil).HasPlayer() {
		t.Fatal("HasPlayer: a player is a Backend")
	}
}
