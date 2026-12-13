package agenda

import (
	"strings"
	"testing"
)

// A repeating event's question tells her voice to call again with the scope the person already said (Pascal,
// 2026-12-13: "every one of them" came with no scope and she asked again); it asks only when they have not.
// CONTROL: another refusal carries no such word.
func TestARepeatingEventsQuestionCallsAgainWithWhatWasSaid(t *testing.T) {
	h := &Host{Names: map[string]string{"nina_cal": "my calendar"}}
	st, text := h.Told(Write{Kind: "remove_cal", Target: "nina_cal", Summary: "Swim", Err: "left: " + LeftRepeating})
	if st != "refused" || !strings.HasPrefix(text, "That event on my calendar repeats. Just this one, or all of them?") ||
		!strings.Contains(text, `call again now with scope "all", or scope "one" and its day`) {
		t.Fatalf("%s %q", st, text)
	}
	if _, other := h.Told(Write{Kind: "remove_cal", Target: "nina_cal", Summary: "Dentist", Err: "left: " + LeftTheirs}); strings.Contains(other, "scope") {
		t.Fatalf("another refusal: %q", other)
	}
}
