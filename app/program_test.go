package app

import (
	"slices"
	"sync"
	"testing"
	"time"
)

// One sound at a time, what plays: a screen's video with its sound tells the music host its start and its end
// once (two screens, one start); her voice is in program audio while the radio or a video is heard, told in order;
// a screen that stops reporting (a page gone) stops counting.
func TestProgramsAreTheRadioAndTheScreens(t *testing.T) {
	var mu sync.Mutex
	var video, voice []bool
	now := time.Unix(1000, 0)
	p := newPrograms(func(on bool) { mu.Lock(); video = append(video, on); mu.Unlock() },
		func(on bool) { mu.Lock(); voice = append(voice, on); mu.Unlock() })
	p.now = func() time.Time { return now }
	done := make(chan struct{})
	defer close(done)
	go p.Every(done)
	wait := func(want []bool) {
		t.Helper()
		for i := 0; i < 100; i++ {
			mu.Lock()
			ok := slices.Equal(voice, want)
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("voice told %v, want %v", voice, want)
	}

	p.Radio(true)
	wait([]bool{true})
	if err := p.Action("shell on"); err != nil {
		t.Fatal(err)
	}
	p.Action("tablet on")
	p.Action("shell off")
	if !slices.Equal(video, []bool{true}) {
		t.Fatalf("one start for two screens: %v", video)
	}
	p.Radio(false) // the rules paused the radio for the video: still program audio (the video's)
	p.Action("tablet off")
	if !slices.Equal(video, []bool{true, false}) {
		t.Fatalf("the end: %v", video)
	}
	wait([]bool{true, false})

	p.Action("shell on")
	wait([]bool{true, false, true})
	now = now.Add(2 * time.Minute) // the page went without a word
	p.settle()
	wait([]bool{true, false, true, false})
	if err := p.Action("shell"); err == nil {
		t.Fatal("a report without on or off")
	}
}
