package core

import "testing"

// The person's bare words keep their "it" (Pascal, 2026-12-13): a contact touched, "send her a message" was handed to
// her task as "send Vlad K. a message" and the touched address was never filled. The name the voice put in is "it"
// again, whole or the first name alone. CONTROLS: the person's own words naming them; nothing before them; their
// words unknown; another name: the goal as the voice gave it.
func TestTheVoicesNameForWhatIsBeforeThemIsItAgain(t *testing.T) {
	now := 1000.0
	k := &Core{}
	k.Cfg.Now = func() float64 { return now }
	k.pointing.entry, k.pointing.at, k.pointing.until = &Entry{Name: "Vlad K."}, now-10, now+100
	for _, c := range []struct{ goal, words, want string }{
		{"send Vlad K. a message: test from the card", "send her a message: test from the card", "send it a message: test from the card"},
		{"Send vlad k. the document", "share the document with her", "Send it the document"},
		{"send Vlad a message: hi", "send him a message: hi", "send it a message: hi"},
		{"send Vlad K. a message: hi", "send Vlad a message: hi", "send Vlad K. a message: hi"}, // CONTROL: their own word
		{"send Vlad K. a message: hi", "", "send Vlad K. a message: hi"},                        // CONTROL: words unknown
		{"send Erin a message: hi", "send her a message: hi", "send Erin a message: hi"},        // CONTROL: another name
		{"send it a message: hi", "send her a message: hi", "send it a message: hi"},            // already "it"
		{"remind Vladimir to call", "remind her to call", "remind Vladimir to call"},            // CONTROL: a longer word
	} {
		if got := k.goalWithIt(c.goal, c.words); got != c.want {
			t.Errorf("%q after %q: got %q, want %q", c.goal, c.words, got, c.want)
		}
	}
	now += 200 // CONTROL: nothing before them any more
	if got := k.goalWithIt("send Vlad K. a message", "send her a message"); got != "send Vlad K. a message" {
		t.Errorf("nothing before them: %q", got)
	}
}

// A goal handed to her task with "it" (the voice's home_escalate, it: true) is handed over as it is: the "it" stays in
// its words for her task's own call to fill (Pascal, 2026-12-13: refused as "nothing is before them" though a contact
// was). CONTROL: a home card's verb with it and nothing to fill it with is still refused.
func TestAGoalWithItIsHandedOverAsItIs(t *testing.T) {
	k := &Core{}
	k.Cfg.Now = func() float64 { return 1000 }
	args, ask := k.homeIt("escalate", map[string]any{"goal": "send a message to it: hi", "intent": "ESCALATE", "it": true})
	if ask != "" || args["goal"] != "send a message to it: hi" || args["it"] != nil {
		t.Errorf("escalate: %v %q", args, ask)
	}
	if _, ask := k.homeIt("timers", map[string]any{"intent": "CANCEL", "it": true}); ask == "" {
		t.Error("CONTROL: a timer's cancel with it and nothing to fill it was not refused")
	}
}
