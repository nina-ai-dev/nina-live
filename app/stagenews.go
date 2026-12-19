package app

import (
	"strings"
	"sync"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/stage"
)

// stageNews: what her voice is told of her screen's stage besides her screen tool's own answers. Her screen tool
// answers "the photos are on the screen; the person can close them with ✕", and that stays her belief; a close by the
// person's ✕ on a screen (nina-kiosk: the action stage_closed) is told to her voice as a live context line, until her
// screen tool acts on the stage again (Pascal, 2026-12-19, R10 S2/S4: photos closed with ✕, then "Show me my
// photos." was no screen call: she believed them shown, "surprised" or silent).
//
// And while the stage shows what is gone through (videos, photos: stage.Steps), a bare "next one", "previous",
// "pause" is told to be her screen tool's: with the photos shown, "Next one." went to the music's card (SOMETHING) and
// to the kitchen's (NEXT), twice in four (Pascal, R10 S2, household's image bound); and "it" with no thing named
// ("Close it." went to the devices' OFF with it, "Pause it." to the music's STOP: claudia, G6 S1/S3).
type stageNews struct {
	mu    sync.Mutex
	voice func() core.Voice
	told  bool
}

// closedByPerson: the person closed what the stage showed (what: videos, photos, weather; "" not said).
func (s *stageNews) closedByPerson(what string) {
	what = strings.TrimSpace(what)
	if what == "" {
		what = "what was shown"
	} else {
		what = "the " + what
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.voice(); v != nil {
		v.Context("stage", "Your screen: the person closed "+what+" with ✕; nothing large is on your screen now (show it again when they ask).")
		s.told = true
	}
}

// shown: her screen tool acted on the stage (d: its stage event). What she was told of the person's ✕ is old; what
// it put there is told while it is there when it is gone through (stage.Steps true), and no longer when the stage
// shows what is not (false); a step on what is shown (no Steps) keeps what was told.
func (s *stageNews) shown(d map[string]any) {
	steps, known := d[stage.Steps].(bool)
	if !known && !s.wasClosed() {
		return
	}
	line := ""
	if steps {
		what, _ := d["show"].(string)
		line = "Your screen shows the " + what + " now: while they are shown, a bare next, previous, again, pause, play or close, " +
			"and \"it\" with no thing named (\"next one\", \"go back\", \"pause it\", \"play it again\", \"close it\"), is " +
			"about them: your screen tool's (show next, previous, pause, play, close), not another card's (the music, a " +
			"device, a recipe) unless the person names it."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.voice(); v != nil {
		v.Context("stage", line)
	}
	s.told = false
}

// wasClosed: the person's ✕ is what her voice was told last.
func (s *stageNews) wasClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.told
}
