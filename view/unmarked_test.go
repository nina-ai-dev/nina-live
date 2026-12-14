package view

import "testing"

// A task's answer reaches her voice without markdown (claudia, Pascal 2026-12-13: "Did you mean **Mara L.**
// (`…`)?" was given to the voice as it was written). CONTROLS: an address with underscores, a star inside a
// word, a lone star and a plain sentence are kept as they are.
func TestATasksAnswerReachesHerVoiceUnmarked(t *testing.T) {
	for in, want := range map[string]string{
		"Did you mean **Ana Example** (`ana_ex@example.org`)?":                             "Did you mean Ana Example (ana_ex@example.org)?",
		"## Today\n- a *quiet* morning\n* [the forecast](https://example.org/f) says rain": "Today\na quiet morning\nthe forecast says rain",
		"__Note__: done.": "Note: done.",
		// controls
		"write to ana_ex_1@example.org":   "write to ana_ex_1@example.org",
		"5 * 3 is 15, and a*b stays":      "5 * 3 is 15, and a*b stays",
		"The lights are off in the hall.": "The lights are off in the hall.",
	} {
		if got := unmarked(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := TaskAnswer("**Bo**"); got != "Your task's answer: Bo ("+KeepSources+")" {
		t.Errorf("framed: %q", got)
	}
}
