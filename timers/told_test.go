package timers

import (
	"strings"
	"testing"
)

// Her timers' tool's answer carries what is set; another tool's carries nothing of hers (CONTROL for F3).
func TestToldIsHerTimersToolsAlone(t *testing.T) {
	h := &Host{}
	if got := h.Told(Tool); !strings.HasPrefix(got, "timers") {
		t.Fatalf("her timers' tool: %q", got)
	}
	if got := h.Told("home_music"); got != "" {
		t.Fatalf("another tool: %q", got)
	}
}
