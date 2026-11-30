package music

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

type recBackend struct {
	mu  sync.Mutex
	ops []string
}

func (b *recBackend) add(s string)                             { b.mu.Lock(); b.ops = append(b.ops, s); b.mu.Unlock() }
func (b *recBackend) Play(_ context.Context, url string) error { b.add("play " + url); return nil }
func (b *recBackend) Stop(context.Context) error               { b.add("stop"); return nil }
func (b *recBackend) Volume(context.Context, float64) error    { return nil }
func (b *recBackend) saw(s string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.ops, s)
}
func (b *recBackend) wait(t *testing.T, s string) {
	t.Helper()
	for i := 0; i < 100 && !b.saw(s); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !b.saw(s) {
		t.Fatalf("no %q: %q", s, b.ops)
	}
}

// One sound at a time, the host's side: a video's edges go to the rules once each; their yield stops the stream
// and resume plays the station again live after a pause; the radio's being heard is told; a station chosen over a video closes it.
func TestAVideoPausesTheRadio(t *testing.T) {
	be := &recBackend{}
	h := New(nil)
	h.Backend = be
	var heard []bool
	closed := 0
	h.OnAudible = func(on bool) { heard = append(heard, on) }
	h.OnVideoOver = func() { closed++ }
	jazz := Station{Name: "Jazz FM", URL: "http://jazz", Tags: []string{"jazz"}}

	h.tune("jazz", "", jazz)
	if !h.Audible() || !slices.Equal(heard, []bool{true}) {
		t.Fatalf("playing: audible %v, told %v", h.Audible(), heard)
	}
	h.Video(true)
	h.Video(true) // a second screen: no second edge
	if out := h.Tick(nil); slices.Index(out, "+video_started") < 0 || slices.Index(out, "+video_ended") >= 0 {
		t.Fatalf("the start's edge: %q", out)
	}
	if out := h.Tick(nil); slices.Index(out, "+video_started") >= 0 {
		t.Fatalf("the edge twice: %q", out)
	}
	h.OnEvent("yield", nil, nil)
	be.wait(t, "stop")
	if h.Audible() || !slices.Equal(heard, []bool{true, false}) {
		t.Fatalf("paused: audible %v, told %v", h.Audible(), heard)
	}
	h.Video(false)
	if out := h.Tick(nil); slices.Index(out, "+video_ended") < 0 {
		t.Fatalf("the end's edge: %q", out)
	}
	h.ResumeAfter = 50 * time.Millisecond // the quiet before the station again (2 s by default)
	plays := func() int {
		be.mu.Lock()
		defer be.mu.Unlock()
		n := 0
		for _, o := range be.ops {
			if o == "play http://jazz" {
				n++
			}
		}
		return n
	}
	h.OnEvent("resume", nil, nil)
	if h.Audible() || plays() != 1 {
		t.Fatalf("resumed without its pause: audible %v, %q", h.Audible(), be.ops)
	}
	for i := 0; i < 100 && plays() < 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !h.Audible() || !slices.Equal(heard, []bool{true, false, true}) {
		t.Fatalf("back: audible %v, told %v", h.Audible(), heard)
	}

	// a station asked for while a video plays: the video closed, the station heard
	h.Video(true)
	h.Tick(nil)
	h.OnEvent("yield", nil, nil)
	h.tune("rock", "", Station{Name: "Rock", URL: "http://rock", Tags: []string{"rock"}})
	if closed != 1 || !h.Audible() {
		t.Fatalf("over a video: closed %d, audible %v", closed, h.Audible())
	}
	h.OnEvent("off", nil, nil)
	if h.Audible() || heard[len(heard)-1] {
		t.Fatalf("off: audible %v, told %v", h.Audible(), heard)
	}
}

// Her rules had nothing on (a station still playing from before her restart): their stop stops the player all the same.
func TestStopWhenHerRulesHadNothingOn(t *testing.T) {
	be := &recBackend{}
	h := New(nil)
	h.Backend = be
	h.OnEvent("off_none", nil, nil)
	be.wait(t, "stop")
}
