package app

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// Her reply after a turn whose deed was refused, and nothing done, is read for a claim; a claim is corrected by a
// note to her voice (the user, 2026-12-19, "Add the check": "Got it, I'll keep it in mind" after keep_in_mind was
// refused). CONTROL: a turn with a call done, a turn with nothing refused, and a note's turn are never read; a reply
// the judge finds no claim in gets no note.
func TestAClaimAfterARefusalIsCorrected(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	var notes []string
	verdict := "CLAIM\nthat the plumber's call would be kept in mind"
	c := &claims{
		ask: func(_ context.Context, system, prompt string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, prompt)
			return verdict, nil
		},
		note: func(level, text string) error {
			mu.Lock()
			defer mu.Unlock()
			notes = append(notes, level+": "+text)
			return nil
		},
	}
	ctx := context.Background()
	turn := func(words string, note bool, tools [][2]string, said string) {
		c.observe(ctx, evTurn, map[string]any{"text": words, "note": note})
		for _, tl := range tools {
			c.observe(ctx, evTool, map[string]any{"name": tl[0], "result": map[string]any{"status": tl[1], "text": "Not done."}})
		}
		c.observe(ctx, evReplyDone, map[string]any{"said": said})
		c.wg.Wait()
	}
	count := func() (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return len(asked), len(notes)
	}

	turn("Remind me next time to call the invented plumber.", false, [][2]string{{"keep_in_mind", statusRefuse}},
		"Got it, I'll keep it in mind.")
	if a, n := count(); a != 1 || n != 1 {
		t.Fatalf("a claim after a refusal: asked %d, noted %d", a, n)
	}
	mu.Lock()
	if !strings.Contains(asked[0], "keep_in_mind: Not done.") || !strings.Contains(asked[0], "I'll keep it in mind") ||
		!strings.HasPrefix(notes[0], "important: ") || !strings.Contains(notes[0], "plumber's call") ||
		!strings.Contains(notes[0], "Correct yourself") {
		t.Fatalf("what was asked and told: %q / %q", asked[0], notes[0])
	}
	mu.Unlock()

	// CONTROL: a call done in the turn, nothing refused, a note's turn: never read
	turn("Remind me next time to call the invented plumber.", false,
		[][2]string{{"keep_in_mind", statusRefuse}, {"keep_in_mind", statusDone}}, "I'll bring it up next time.")
	turn("What's the time?", false, nil, "It's ten past four.")
	turn("NOTE (important): …", true, [][2]string{{"home_music", statusRefuse}}, "I've paused the radio.")
	if a, n := count(); a != 1 || n != 1 {
		t.Fatalf("CONTROL: an ordinary turn was read: asked %d, noted %d", a, n)
	}
	// CONTROL: the judge finds no claim: no note
	verdict = "NONE"
	turn("Pause it.", false, [][2]string{{"home_music", statusRefuse}}, "Do you want me to pause the radio?")
	if a, n := count(); a != 2 || n != 1 {
		t.Fatalf("CONTROL: no claim found: asked %d, noted %d", a, n)
	}
}
