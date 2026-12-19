package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A deed asked for a while is done, and what takes it back is kept for its time: the agency names the deed that
// undoes it (begin: end), the gate the card's verb for it, and the routines hold one stored call, once. A deed that
// can only be put back to what it was is not done for a while at all (nothing here keeps the state before, yet).
func TestADeedForAWhileOwesWhatTakesItBack(t *testing.T) {
	// a machine with a player: without one her music card says so and nothing is done (music.NoPlayer, 2026-12-09)
	rigMusic = &music.Host{Backend: takesAll{}, Search: func(_ context.Context, tag, _ string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}}
	defer func() { rigMusic = nil }()
	r := newRig(t, tasks.All)
	if r.k.Routines == nil {
		t.Skip("the composition has no routines member")
	}
	call := func(tool string, args map[string]any) (string, string) {
		ctx, cancel := context.WithTimeout(dialoguegate.WithForce(context.Background(), dialoguegate.Request), 5*time.Second)
		defer cancel()
		for _, h := range r.k.HomeToolsFrom(FromVoice) {
			if h.Name == tool {
				return h.Call(ctx, args)
			}
		}
		t.Fatalf("no card %s", tool)
		return "", ""
	}
	before := len(r.k.Routines.Defs())
	if status, text := call("home_scenes", map[string]any{"intent": "NIGHT", "for_minutes": 10.0}); status != "refused" || !strings.Contains(text, "for a while") {
		t.Fatalf("a scene for a while (only put back to what it was): %s %q", status, text)
	}
	if n := len(r.k.Routines.Defs()); n != before {
		t.Fatalf("a refused deed owes nothing: %d routines, were %d", n, before)
	}
	status, text := call("home_music", map[string]any{"intent": "PLAY", "genre": "jazz", "for_minutes": 10.0})
	if status != "done" || !strings.Contains(text, "For 10 minutes") {
		t.Fatalf("music for ten minutes: %s %q", status, text)
	}
	var owedName string
	for _, d := range r.k.Routines.Defs() {
		if d.When.Once > 0 {
			owedName = d.Name
			if len(d.Steps) != 1 || d.Steps[0].Card != "home_music" || d.Steps[0].Args["intent"] != "STOP" || d.Steps[0].Args["for_minutes"] != nil {
				t.Fatalf("what is owed: %+v", d.Steps)
			}
			if d.When.Once-r.k.Cfg.Now() < 590 || d.When.Once-r.k.Cfg.Now() > 610 {
				t.Fatalf("owed in %v s", d.When.Once-r.k.Cfg.Now())
			}
		}
	}
	if owedName == "" {
		t.Fatalf("nothing is owed: %+v", r.k.Routines.Defs())
	}
	// the model may not name the manner itself
	if status, text := call("home_music", map[string]any{"intent": "STOP", "manner": "while"}); status != "done" || strings.Contains(text, "minutes") {
		t.Fatalf("a manner from the model: %s %q", status, text)
	}
}

// A length the call carries in a slot of its own is that thing's, not how long it is asked for (claudia, Pocket 185,
// S7: "Set a timer for two minutes for the tea." came as minutes 2 and for_minutes 2, refused as asked for a while).
// CONTROL: "the radio for ten minutes" (no slot of its own holds ten) is asked for a while.
func TestATimersOwnLengthIsNoWhile(t *testing.T) {
	if !ownLength(map[string]any{"intent": "SET", "minutes": 2.0, "for_minutes": 2.0, "subject": "the tea"}) {
		t.Fatalf("a timer's minutes, said again as for_minutes: its own length")
	}
	if ownLength(map[string]any{"intent": "PLAY", "for_minutes": 10.0}) {
		t.Fatalf("CONTROL: the radio for ten minutes is asked for a while")
	}
}
