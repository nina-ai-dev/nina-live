package app

import (
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/stage"
)

// TestAStageClosedByThePersonIsToldToHerVoice: the person's ✕ on her screen's stage becomes a line of her voice's live
// context (Pascal, 2026-12-19, R10 S2/S4: photos closed with ✕, then "Show me my photos." met her belief that they
// were shown); her screen tool's next call clears it.
// CONTROL: with no ✕, a step of her screen tool's (next) tells her voice nothing.
func TestAStageClosedByThePersonIsToldToHerVoice(t *testing.T) {
	v := &choiceVoice{}
	s := &stageNews{voice: func() core.Voice { return v }}
	s.shown(map[string]any{"show": "next"})
	if v.context != "" {
		t.Fatalf("CONTROL: a step with no ✕ told her voice %q", v.context)
	}
	s.closedByPerson("photos")
	if !strings.Contains(v.context, "closed the photos with ✕") || !strings.Contains(v.context, "nothing large is on your screen") {
		t.Fatalf("her voice was told %q", v.context)
	}
	s.shown(map[string]any{"show": "weather", stage.Steps: false})
	if v.context != "" {
		t.Fatalf("her screen tool showed the photos again and her voice still has %q", v.context)
	}
	n := &stageNews{voice: func() core.Voice { return nil }} // before her voice is up
	n.closedByPerson("videos")
	n.shown(map[string]any{"show": "photos", stage.Steps: true})
}

// TestWhatHerStageShowsIsToldToHerVoice: while the stage shows the photos (or videos), a bare "next one" is told to be
// her screen tool's (Pascal, R10 S2: with the photos shown, "Next one." went to the music's card and to the kitchen's,
// household's image bound). A step on them keeps the line; the ✕, a close or the forecast graph ends it.
// CONTROL: the forecast graph, nothing gone through, tells nothing.
func TestWhatHerStageShowsIsToldToHerVoice(t *testing.T) {
	v := &choiceVoice{}
	s := &stageNews{voice: func() core.Voice { return v }}
	s.shown(map[string]any{"show": "weather", stage.Steps: false})
	if v.context != "" {
		t.Fatalf("CONTROL: the forecast graph told %q", v.context)
	}
	s.shown(map[string]any{"show": "photos", stage.Steps: true})
	if !strings.Contains(v.context, "shows the photos") || !strings.Contains(v.context, "your screen tool's") ||
		!strings.Contains(v.context, `"close it"`) {
		t.Fatalf("the photos shown: her voice was told %q", v.context)
	}
	s.shown(map[string]any{"show": "next"})
	if !strings.Contains(v.context, "shows the photos") {
		t.Fatalf("a step on the photos keeps what was told: %q", v.context)
	}
	s.closedByPerson("photos")
	s.shown(map[string]any{"show": "videos", stage.Steps: true})
	if !strings.Contains(v.context, "shows the videos") {
		t.Fatalf("videos after the ✕: %q", v.context)
	}
	s.shown(map[string]any{"show": "close", stage.Steps: false})
	if v.context != "" {
		t.Fatalf("closed, her voice still has %q", v.context)
	}
}
