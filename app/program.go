package app

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// programs is what plays with its sound in the home: the radio (the music host) and the videos on her screens (each
// screen's stage reports a video playing with its sound: the action stage_audio). One sound at a time: a video
// pauses the radio and its end brings it back (the music's rules, yield and resume: the director's members decide
// it, not this). While either is heard, her voice is in program audio (fsttm-live): what the mic hears may be the
// song's words, so every turn needs her name and she sleeps after each reply (the user, 2026-11-29).
type programs struct {
	video func(on bool) // the music host's Video: the rules' edges
	voice func(on bool) // the dialogue's program audio
	now   func() time.Time

	mu      sync.Mutex
	radio   bool
	screens map[string]time.Time // a screen → its last report of a video heard
	vidOn   bool                 // what video was last told
	on      bool                 // what voice was last told
	tell    chan bool            // voice's changes, in order, told by Every's goroutine (the dialogue's Do waits on her engine)
}

// screenFresh: a screen playing repeats its report every 30 s; a page gone (closed, crashed) stops counting after this
const screenFresh = 75 * time.Second

func newPrograms(video, voice func(bool)) *programs {
	return &programs{video: video, voice: voice, now: time.Now, screens: map[string]time.Time{}, tell: make(chan bool, 16)}
}

// Action is a screen's report: "SCREEN on" (a video plays with its sound) or "SCREEN off" (paused, muted, closed).
func (p *programs) Action(arg string) error {
	f := strings.Fields(arg)
	if len(f) != 2 || (f[1] != "on" && f[1] != "off") {
		return fmt.Errorf("stage_audio: %q is not \"SCREEN on|off\"", arg)
	}
	p.mu.Lock()
	if f[1] == "on" {
		p.screens[f[0]] = p.now()
	} else {
		delete(p.screens, f[0])
	}
	p.mu.Unlock()
	p.settle()
	return nil
}

// Radio: the music host's OnAudible.
func (p *programs) Radio(on bool) {
	p.mu.Lock()
	p.radio = on
	p.mu.Unlock()
	p.settle()
}

// settle tells the music host a video's start or end, and her voice whether anything is heard; stale screens dropped.
func (p *programs) settle() {
	p.mu.Lock()
	for s, at := range p.screens {
		if p.now().Sub(at) > screenFresh {
			delete(p.screens, s)
		}
	}
	vid := len(p.screens) > 0
	on := vid || p.radio
	tellVid, tellOn := vid != p.vidOn, on != p.on
	p.vidOn, p.on = vid, on
	p.mu.Unlock()
	if tellVid && p.video != nil {
		p.video(vid)
	}
	if tellOn {
		select {
		case p.tell <- on:
		default: // her engine stuck: the latest is what matters, and the next change tells it
		}
	}
}

// Every: settle now and then (a screen that stopped reporting).
func (p *programs) Every(done <-chan struct{}) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			p.settle()
		case on := <-p.tell:
			if p.voice != nil {
				p.voice(on)
			}
		}
	}
}

// RadioStopped is for a deployment whose player can stop without her (the Android app's stop button, a station that
// fails): her music rules are told (core), so the radio is off for them and for her voice.
func (a *App) RadioStopped(url string, person bool) {
	if status, ok := a.K.RadioStopped(url, person); ok {
		a.D.Log("music_gone", map[string]any{"person": person, "status": status})
	}
}

// RadioQuiet: the person's own station gave no sound: her music rules are told it stopped, nothing put on in its place
// (core's RadioQuiet); her screens have the warning already.
func (a *App) RadioQuiet(url string) {
	if status, ok := a.K.RadioQuiet(url); ok {
		a.D.Log("music_gone", map[string]any{"person": false, "quiet": true, "status": status})
	}
}
