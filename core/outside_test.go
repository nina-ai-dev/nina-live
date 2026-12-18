package core

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// ownPlayer: a player that says whether it plays, whoever started it (music.Goer, music.Sounder): the test starts it
// "outside her" by setting playing, as another app on her MPD would.
type ownPlayer struct {
	mu      sync.Mutex
	playing bool
	ops     []string
}

func (p *ownPlayer) Play(_ context.Context, url string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playing, p.ops = true, append(p.ops, "play "+url)
	return nil
}
func (p *ownPlayer) Stop(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playing, p.ops = false, append(p.ops, "stop")
	return nil
}
func (p *ownPlayer) Volume(context.Context, float64) error { return nil }
func (p *ownPlayer) Going(context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing, nil
}
func (p *ownPlayer) Sounding(context.Context) (bool, string, error) {
	on, _ := p.Going(context.Background())
	return on, "the player stopped", nil
}
func (p *ownPlayer) set(on bool) { p.mu.Lock(); p.playing = on; p.mu.Unlock() }
func (p *ownPlayer) on() bool    { on, _ := p.Going(context.Background()); return on }

// The radio started outside her (another app on her player, a station from before her restart) is stopped when the
// person asks her to: her world's "is on" is the player's own state (taste_domain.llp's going | still, off_outside),
// not only what her rules started. CONTROL: with the player still, stop is refused, "Nothing is on.", and nothing is
// sent to the player.
func TestTheRadioStartedOutsideHerIsStoppedByHer(t *testing.T) {
	p := &ownPlayer{}
	h := &music.Host{Backend: p, Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}}
	rigMusic, rigLog = h, filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigMusic, rigLog = nil, "" }()
	r := newRig(t, tasks.All)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go r.k.Music.Watch(ctx, 100*time.Millisecond) // her own host (core rebuilds it from her log)
	stopNow := func() (string, string) {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		o := r.k.Call(c, "home_music", map[string]any{"intent": "STOP"})
		return o.Status, o.Text
	}
	// CONTROL: nothing plays, her rules nor the player
	time.Sleep(600 * time.Millisecond) // the watch's readings and her beats: still
	if st, text := stopNow(); st != "refused" || !strings.Contains(text, "Nothing is on") {
		t.Fatalf("stop with the player still: %s %q", st, text)
	}
	// started outside her: her rules have nothing on, the player plays
	p.set(true)
	time.Sleep(600 * time.Millisecond) // read by the watch, going at her next beat
	if st, text := stopNow(); st != "done" || !strings.Contains(text, "I turn it off") {
		t.Fatalf("stop with the player started outside her: %s %q", st, text)
	}
	for i := 0; i < 30 && p.on(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if p.on() {
		t.Fatalf("the player still plays after her stop: %q", p.ops)
	}
	// and still again: her next stop is refused
	time.Sleep(600 * time.Millisecond)
	if st, text := stopNow(); st != "refused" || !strings.Contains(text, "Nothing is on") {
		t.Fatalf("stop after the player stopped: %s %q", st, text)
	}
}
