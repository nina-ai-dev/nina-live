package core

import (
	"context"
	"slices"
	"time"

	"github.com/nina-ai-dev/nina-live/persona"
)

// Somebody comes in after nobody was there (the radar; later a device seen again): an occasion for a word of hers.
// Whether is her rules' (the ontology: an arrival is told as a plain thing, which waits while quiet is asked, and a
// greeting that waited is not worth saying). The words are hers: she is given the occasion, not a sentence. She does
// not know who came in: what she was told of whoever was here ended when they left (told.go).
//
// Hers, by her own setting (Settings.Greet, her Settings card), and off until the person turns it on (the maintainer,
// 2026-12-19: a plugin that only turns a behaviour on "is just the fancy settings ... it's nina mood which decides how
// much nina ingage in conversation"). How far she goes is her mood's: its sociability against her temperament file's
// engage thresholds (a greeting in every mood but sleep, a remark to somebody who stays in the sociable ones). An
// older plugin's day (Cfg.GreetAfter, SmallTalkAfter: an office's arrivals) still turns it on with its own times
// when the setting was never touched, as it did, whatever her mood.

// greets: after how long an empty place she greets whoever comes in, and after how long a remark follows (0: not).
// Her own lengths of time are her temperament file's (greet_after, small_talk_after), when no plugin's day gives them.
func (k *Core) greets() (greet, smallTalk time.Duration) {
	k.mu.Lock()
	on, mood, sel := k.settings.Greet, k.moodState.Mood, k.mood
	k.mu.Unlock()
	greet, smallTalk = k.Cfg.GreetAfter, k.Cfg.SmallTalkAfter
	if on == nil {
		return greet, smallTalk // nothing chosen: an older plugin's day, else off
	}
	if !*on {
		return 0, 0
	}
	if sel == nil {
		return greet, smallTalk // no temperament: only a plugin's day has times for it
	}
	sel.Tune(func(c *persona.Config) { // read under its lock: her settings card tunes it
		if greet <= 0 {
			greet = c.GreetAfter
		}
		if smallTalk <= 0 {
			smallTalk = c.SmallTalkAfter
		}
		if !c.Engages(mood, "greet") {
			greet, smallTalk = 0, 0
		}
		if !c.Engages(mood, "small_talk") {
			smallTalk = 0
		}
	})
	return greet, smallTalk
}

// emptyAtStart: since when the place counts as empty when she starts, from her own log: the time of her last presence
// event before the start (the last "left", or the last of any kind when nobody had left since: whoever was there may
// still be). A Pi powered off overnight: the night is the gap, and the morning's first person is greeted; a restart a
// minute after somebody was seen: no greeting. No presence event ever: empty since her first start (her log's oldest
// event); an empty log: since now.
func (k *Core) emptyAtStart(ctx context.Context) float64 {
	if k.Log == nil {
		return 0
	}
	if at, ok, err := k.Log.LastAt(ctx, "presence"); err == nil && ok {
		return at
	}
	if at, ok, err := k.Log.FirstAt(ctx); err == nil && ok {
		return at
	}
	return k.Cfg.Now()
}

// greet: somebody arrived; the place was empty since EMPTY (the world's time; 0: not known).
func (k *Core) greet(empty float64) {
	g := k.gate
	after, _ := k.greets()
	if g == nil || after <= 0 || empty == 0 || k.Cfg.Now()-empty < after.Seconds() {
		return
	}
	out, err := k.tellHeld(g, "arose(arrival,here)") // never inside a beat: Presence is the radar's and an action's
	if err != nil {
		k.Log.Diagnostic(k.Cfg.Now(), "core", "greet", err.Error())
		return
	}
	said := slices.Contains(out, "say_now(arrival)")
	k.lingerAfter(k.Cfg.Now())
	k.Log.Append(k.Cfg.Now(), "presence", "greeting", "", "", map[string]any{"said": said, "empty_for": k.Cfg.Now() - empty}, 1)
	if !said {
		return
	}
	// said while she sleeps (fsttm-live's +asleep mark: the microphone stays as it is, she sleeps again after): the
	// person came in, not near, and nothing of them goes to the cloud for a greeting
	k.View.Say("presence", "important+asleep", "Somebody has just come in after the place was empty for a while. Greet them in a few words of your own, "+
		"fitting the time of day; you do not know who it is, so use no name unless they say it. Ask nothing of them.")
}

// Small talk: somebody who came in is still here a while later (Cfg.SmallTalkAfter) and nobody has spoken: another
// occasion (the ontology's lingering), once per arrival, with the same rules (quiet holds it). Her remark is hers,
// from what she knows (her context: the day, what she was told, what the community opted into); she asks nothing
// private and lets it go if it is not taken up.
func (k *Core) lingerAfter(came float64) {
	_, after := k.greets()
	if after <= 0 {
		return
	}
	time.AfterFunc(after, func() {
		k.mu.Lock()
		here, since := k.presence.Present, k.emptySince
		k.mu.Unlock()
		if !here || since > came { // gone, or gone and back (that arrival has its own)
			return
		}
		if k.talkedWithin(context.Background(), k.Cfg.Now()-came+1) {
			return // a conversation, not a silence to fill
		}
		g := k.gate
		if g == nil {
			return
		}
		out, err := k.tellHeld(g, "arose(lingering,here)") // its own timer's goroutine
		if err != nil {
			k.Log.Diagnostic(k.Cfg.Now(), "core", "small talk", err.Error())
			return
		}
		said := slices.Contains(out, "say_now(lingering)")
		k.Log.Append(k.Cfg.Now(), "presence", "small_talk", "", "", map[string]any{"said": said}, 1)
		if said {
			k.View.Say("presence", "info", "The person who came in is still here and nobody has spoken. You may offer one short "+
				"remark of your own from what you know today (shared plans, a promise kept, a topic the community chose); "+
				"ask nothing private, and let it go if they do not take it up.")
		}
	})
}
