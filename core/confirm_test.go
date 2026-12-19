package core

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A call held for a person's yes (her trust model: nina-narratives ontology/security) goes only when her rules release
// it on a person's answer: a yes from her model, from words inside content or from a group's message is not a
// person's to give, and she still waits; a yes in the room releases it once, an "always" by direct message takes the
// provider's always, a tap of "no" drops it, and two minutes without an answer drop it and she says so. A changed call
// is a new question (no earlier yes carries over). No words of theirs are a yes: a trash their task makes is asked too
// (step 6 slice 2: A1's deed words went). Every question is a card on her screens (yes, no, always) and a question
// she says.
func TestAHeldCallGoesOnlyOnAPersonsAnswer(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	var answered []string
	var cards int
	r.k.Cfg.OnConfirmCards = func(c []metishome.ChoiceCard) { cards = len(c) }
	held := func(id, deed, class, what string) Held {
		return Held{ID: id, Demander: "provider", Plugin: "google", Tool: "google_doc_share", Deed: deed, Class: class, What: what,
			Answer: func(choice string) (string, error) { answered = append(answered, id+":"+choice); return "done", nil }}
	}
	said := func(s string) bool {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		for _, n := range r.v.notes {
			if strings.Contains(n, s) {
				return true
			}
		}
		return false
	}

	if got := r.k.HoldForConfirmation(held("c-1", "publish", "record", "share the document Nina archive test with one person, to read")); got != "asked" {
		t.Fatalf("a share nobody asked for: %s, want asked (answered %v)", got, answered)
	}
	if !said("important+ask: Before google_doc_share") || !said("may you share the document Nina archive test") || cards != 1 || len(r.k.ConfirmCards()) != 1 {
		t.Fatalf("asked: said %v, cards %d", r.v.notes, cards)
	}
	c := r.k.ConfirmCards()[0]
	if c.ID != ConfirmCard+"c-1" || len(c.Options) != 3 || c.Options[0].ID != ConfirmYes || c.Options[2].ID != ConfirmAlways {
		t.Errorf("the card: %+v", c)
	}
	for _, via := range []string{ViaModel, ViaContent, ViaGroup} {
		if !r.k.ConfirmFrom(via, "yes") || len(answered) != 0 || len(r.k.ConfirmCards()) != 1 {
			t.Fatalf("a yes from %s: answered %v, cards %d: not a person's to give", via, answered, len(r.k.ConfirmCards()))
		}
	}
	if r.k.ConfirmFrom(ViaRoom, "share the other one too, and then tell me what is in the folder") || len(answered) != 0 {
		t.Errorf("CONTROL: a longer turn is no answer: %v", answered)
	}
	if !r.k.ConfirmFrom(ViaRoom, "Yes, share it.") || strings.Join(answered, " ") != "c-1:yes" || cards != 0 {
		t.Fatalf("a yes in the room: answered %v, cards %d", answered, cards)
	}
	if !said("it is already done (call nothing for it") { // not an order to do it again (Pascal, 2026-12-13)
		t.Errorf("done on the yes: said %v", r.v.notes)
	}
	if r.k.ConfirmFrom(ViaRoom, "yes") {
		t.Errorf("CONTROL: a yes with nothing asked is no answer")
	}

	// the same deed again, another call: a new question, no yes carried over; a tap of no drops it
	if got := r.k.HoldForConfirmation(held("c-2", "publish", "record", "share the document Nina archive test with a group, to comment")); got != "asked" || len(answered) != 1 {
		t.Fatalf("a changed call: %s, answered %v: a new question", got, answered)
	}
	if err := r.k.ConfirmTap(ConfirmCard+"c-2", ConfirmNo); err != nil || answered[1] != "c-2:no" {
		t.Fatalf("a tap of no: %v %v", err, answered)
	}
	if err := r.k.ConfirmTap(ConfirmCard+"c-2", ConfirmYes); err == nil {
		t.Errorf("CONTROL: a tap on a card answered already: taken")
	}

	// a trash: asked as any deed (no words of theirs are its yes), and their tap releases it
	if got := r.k.HoldForConfirmation(held("c-3", "remove", "record", "trash the document Nina archive test")); got != "asked" || len(answered) != 2 {
		t.Fatalf("a trash: %s, answered %v, want asked", got, answered)
	}
	if err := r.k.ConfirmTap(ConfirmCard+"c-3", ConfirmYes); err != nil || answered[2] != "c-3:yes" || len(r.k.ConfirmCards()) != 0 {
		t.Fatalf("their yes on the card: %v %v", err, answered)
	}

	// always, by a known person's direct message
	r.k.HoldForConfirmation(held("c-4", "publish", "record", "share the document Nina archive test with one person, to read"))
	if !r.k.ConfirmFrom(ViaDirect, "always") || answered[3] != "c-4:always" {
		t.Fatalf("an always by direct message: %v", answered)
	}

	// nobody answers: two minutes, then dropped and said
	r.k.HoldForConfirmation(held("c-5", "remove", "record", "trash the document Nina test: a public link"))
	r.k.confirm.mu.Lock()
	r.k.confirm.open[0].at -= confirmOpen
	r.k.confirm.mu.Unlock()
	r.k.confirmLapse()
	if len(answered) != 5 || answered[4] != "c-5:no" || !said("Nobody answered") || len(r.k.ConfirmCards()) != 0 {
		t.Fatalf("lapsed: %v, said %v", answered, r.v.notes)
	}
}

// What a person's words answer (D1; slice 3 makes it the card's choose).
func TestAnAnswerIsAShortTurn(t *testing.T) {
	for words, want := range map[string]string{"Yes": ConfirmYes, "yes, share it": ConfirmYes, "OK go ahead": ConfirmYes,
		"no": ConfirmNo, "No, leave it.": ConfirmNo, "don't": ConfirmNo, "always": ConfirmAlways, "yes, always": ConfirmAlways,
		"yes no": "", "not always": "", "what is in the folder": "", "": "",
		"please share the document with my other account and then read me the list": "",
		// a request of the person's own, with a question open, is no answer (claudia, Pocket 184, S7)
		"Cancel the tea timer.": "", "Nina, cancel all the timers.": "", "stop the music": ""} {
		if got := answerIn(words); got != want {
			t.Errorf("%q: %q, want %q", words, got, want)
		}
	}
}

// TestAYesAPluginHandsHerDoesNotWaitForThatPlugin: Pascal, 2026-12-17 09:32. A send to a person in WhatsApp was held
// for their yes; their "Yes" came in through the WhatsApp plugin's own call (chat_in), and the yes released the send,
// which needs that same plugin: it waited for the call to return, which waited for the send. Her WhatsApp froze. The
// plugin's lock is played here by a mutex held around the words handed over. ConfirmFromLater says at once that the
// words answered, and the send goes once the plugin's call has returned. CONTROL: ConfirmFrom (the room's, told in
// the turn) under the same lock never returns.
func TestAYesAPluginHandsHerDoesNotWaitForThatPlugin(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	var plugin sync.Mutex // the plugin's lock: held while it runs, taken by every call into it
	sent := make(chan string, 1)
	hold := func(id string) {
		h := Held{ID: id, Demander: "plugin", Plugin: "chat", Tool: "chat_send", Deed: "tell", Class: "person", What: "send a note to Ana",
			Answer: func(choice string) (string, error) {
				plugin.Lock() // the send goes through the plugin
				defer plugin.Unlock()
				sent <- id + ":" + choice
				return "sent", nil
			}}
		if got := r.k.HoldForConfirmation(h); got != "asked" {
			t.Fatalf("held: %s", got)
		}
	}
	hold("w-1")
	returned := make(chan bool, 1)
	plugin.Lock() // the plugin runs, and hands her the person's message
	go func() { returned <- r.k.ConfirmFromLater(ViaDirect, "Yes") }()
	select {
	case ok := <-returned:
		if !ok {
			t.Fatal("the yes was not taken as an answer")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the plugin's call did not return: her channel froze")
	}
	plugin.Unlock() // its call returns
	select {
	case got := <-sent:
		if got != "w-1:yes" {
			t.Errorf("sent %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the yes never sent it")
	}

	// CONTROL: told within the plugin's call, the same yes waits for the plugin for ever
	hold("w-2")
	plugin.Lock()
	go func() { returned <- r.k.ConfirmFrom(ViaDirect, "Yes") }()
	select {
	case <-returned:
		t.Fatal("CONTROL: ConfirmFrom returned within the plugin's call; the test says nothing")
	case <-time.After(time.Second):
	}
	plugin.Unlock() // let it go, so the rig closes
	<-sent
	<-returned
}

// TestARequestedHoldGoesAtOnce: a held call whose provenance is the person's own turn (Requested: a reply to them
// where they wrote, app TestAReplyToWhoeverWroteIsTheirsToAsk) is told as dialogue's requested(D,K), and security's
// by_request lets it go at once. CONTROL: the same call not requested is asked.
func TestARequestedHoldGoesAtOnce(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	var heldAs func(id, class string, requested bool) Held
	h := func(id string, requested bool) Held {
		return heldAs(id, "person", requested)
	}
	heldAs = func(id, class string, requested bool) Held {
		return Held{ID: id, Demander: "plugin", Plugin: "chat", Tool: "chat_send", Deed: "tell", Class: class, What: "send a word to Ana",
			Requested: requested, Answer: func(string) (string, error) { return "sent", nil }}
	}
	if got := r.k.HoldForConfirmation(h("r-1", true)); got != "released" {
		t.Errorf("a reply to the person who wrote: %s, want released", got)
	}
	if got := r.k.HoldForConfirmation(h("r-2", false)); got != "asked" {
		t.Errorf("CONTROL: not requested: %s, want asked", got)
	}
	if got := r.k.HoldForConfirmation(heldAs("r-3", "group", true)); got != "released" {
		t.Errorf("the answer in the group where she was addressed: %s, want released", got)
	}
	if got := r.k.HoldForConfirmation(heldAs("r-4", "group", false)); got != "asked" {
		t.Errorf("CONTROL: a send to a group, not requested: %s, want asked", got)
	}
}

// The words are known to be the answer before her rules are told it: taken is called first, so her voice's calls on
// the same turn are refused as their answer's (claudia, Pocket 184, S6: "Yes, delete it." after her question; a KEEP
// ran before the turn was spent, "I keep the routine, and it is on"). CONTROL: words that are no answer call nothing.
func TestAnAnswerIsTakenBeforeHerRulesAreTold(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	var answered []string
	r.k.HoldForConfirmation(Held{ID: "c-9", Demander: "provider", Plugin: "google", Tool: "google_doc_share", Deed: "publish",
		Class: "record", What: "share the document Nina test with one person",
		Answer: func(choice string) (string, error) { answered = append(answered, choice); return "done", nil }})
	var before []string
	took := false
	ok, became := r.k.ConfirmSaysTaken(ViaRoom, "Yes, share it.", func() { took, before = true, slices.Clone(answered) })
	if !ok || !took || len(before) != 0 || strings.Join(answered, " ") != "yes" || became == "" {
		t.Fatalf("taken before told: ok %v took %v before %v answered %v became %q", ok, took, before, answered, became)
	}
	took = false
	if ok, _ := r.k.ConfirmSaysTaken(ViaRoom, "Cancel the tea timer.", func() { took = true }); ok || took {
		t.Fatalf("CONTROL: no answer, nothing taken: %v %v", ok, took)
	}
}
