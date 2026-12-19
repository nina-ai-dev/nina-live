package app

import (
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/core"
)

// TestAStageClosedByThePersonIsToldToHerVoice: the person's ✕ on her screen's stage becomes a line of her voice's live
// context (Pascal, 2026-12-19, R10 S2/S4: photos closed with ✕, then "Show me my photos." met her belief that they
// were shown); her screen tool's next call clears it.
// CONTROL: with no ✕, her screen tool's shows tell her voice nothing.
func TestAStageClosedByThePersonIsToldToHerVoice(t *testing.T) {
	v := &choiceVoice{}
	s := &stageNews{voice: func() core.Voice { return v }}
	s.shown()
	if v.context != "" {
		t.Fatalf("CONTROL: a show with no ✕ told her voice %q", v.context)
	}
	s.closedByPerson("photos")
	if !strings.Contains(v.context, "closed the photos with ✕") || !strings.Contains(v.context, "nothing large is on your screen") {
		t.Fatalf("her voice was told %q", v.context)
	}
	s.shown()
	if v.context != "" {
		t.Fatalf("her screen tool showed the photos again and her voice still has %q", v.context)
	}
	n := &stageNews{voice: func() core.Voice { return nil }} // before her voice is up
	n.closedByPerson("videos")
	n.shown()
}
