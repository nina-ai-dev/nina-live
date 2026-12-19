package app

import (
	"strings"
	"sync"

	"github.com/nina-ai-dev/nina-live/core"
)

// stageNews: what her voice is told of her screen's stage besides her screen tool's own answers. Her screen tool
// answers "the photos are on the screen; the person can close them with ✕", and that stays her belief; a close by the
// person's ✕ on a screen (nina-kiosk: the action stage_closed) is told to her voice as a live context line, until her
// screen tool acts on the stage again (Pascal, 2026-12-19, R10 S2/S4: photos closed with ✕, then "Show me my
// photos." was no screen call: she believed them shown, "surprised" or silent).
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

// shown: her screen tool acted on the stage again (showed, stepped or closed): what she was told of the person's ✕ is
// old, her tool's own answer says what is there now.
func (s *stageNews) shown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.told {
		return
	}
	if v := s.voice(); v != nil {
		v.Context("stage", "")
	}
	s.told = false
}
