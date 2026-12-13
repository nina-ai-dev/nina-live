package core

import (
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A call held for a person's yes (her trust model: nina-narratives ontology/security) goes only when her rules release
// it on a person's answer: a yes from her model, from words inside content or from a group's message is not a
// person's to give, and she still waits; a yes in the room releases it once, an "always" by direct message takes the
// provider's always, a tap of "no" drops it, and two minutes without an answer drop it and she says so. A changed call
// is a new question (no earlier yes carries over); a deed the person asked for in their own turn goes without a second
// question (released at once: her host completes the call in the request's own task). Every question is a card on her screens (yes, no, always) and a question she says.
func TestAHeldCallGoesOnlyOnAPersonsAnswer(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	var answered []string
	var cards int
	r.k.Cfg.OnConfirmCards = func(c []metishome.ChoiceCard) { cards = len(c) }
	held := func(id, deed, class, what string, requested bool) Held {
		return Held{ID: id, Demander: "provider", Plugin: "google", Tool: "google_doc_share", Deed: deed, Class: class, What: what,
			Requested: requested, Answer: func(choice string) (string, error) { answered = append(answered, id+":"+choice); return "done", nil }}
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

	if got := r.k.HoldForConfirmation(held("c-1", "publish", "record", "share the document Nina archive test with one person, to read", false)); got != "asked" {
		t.Fatalf("a share nobody asked for: %s, want asked (answered %v)", got, answered)
	}
	if !said("may you share the document Nina archive test") || cards != 1 || len(r.k.ConfirmCards()) != 1 {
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
	if got := r.k.HoldForConfirmation(held("c-2", "publish", "record", "share the document Nina archive test with a group, to comment", false)); got != "asked" || len(answered) != 1 {
		t.Fatalf("a changed call: %s, answered %v: a new question", got, answered)
	}
	if err := r.k.ConfirmTap(ConfirmCard+"c-2", ConfirmNo); err != nil || answered[1] != "c-2:no" {
		t.Fatalf("a tap of no: %v %v", err, answered)
	}
	if err := r.k.ConfirmTap(ConfirmCard+"c-2", ConfirmYes); err == nil {
		t.Errorf("CONTROL: a tap on a card answered already: taken")
	}

	// the person's own request is the yes
	if got := r.k.HoldForConfirmation(held("c-3", "remove", "record", "trash the document Nina archive test", true)); got != "released" || len(answered) != 2 || len(r.k.ConfirmCards()) != 0 {
		t.Fatalf("a trash the person asked for: %s, answered %v", got, answered)
	}

	// always, by a known person's direct message
	r.k.HoldForConfirmation(held("c-4", "publish", "record", "share the document Nina archive test with one person, to read", false))
	if !r.k.ConfirmFrom(ViaDirect, "always") || answered[2] != "c-4:always" {
		t.Fatalf("an always by direct message: %v", answered)
	}

	// nobody answers: two minutes, then dropped and said
	r.k.HoldForConfirmation(held("c-5", "remove", "record", "trash the document Nina test: a public link", false))
	r.k.confirm.mu.Lock()
	r.k.confirm.open[0].at -= confirmOpen
	r.k.confirm.mu.Unlock()
	r.k.confirmLapse()
	if len(answered) != 4 || answered[3] != "c-5:no" || !said("Nobody answered") || len(r.k.ConfirmCards()) != 0 {
		t.Fatalf("lapsed: %v, said %v", answered, r.v.notes)
	}
}

// What a person's words answer, and which deed their request names.
func TestAnAnswerIsAShortTurnAndARequestNamesItsDeed(t *testing.T) {
	for words, want := range map[string]string{"Yes": ConfirmYes, "yes, share it": ConfirmYes, "OK go ahead": ConfirmYes,
		"no": ConfirmNo, "No, leave it.": ConfirmNo, "don't": ConfirmNo, "always": ConfirmAlways, "yes, always": ConfirmAlways,
		"yes no": "", "not always": "", "what is in the folder": "", "": "",
		"please share the document with my other account and then read me the list": ""} {
		if got := answerIn(words); got != want {
			t.Errorf("%q: %q, want %q", words, got, want)
		}
	}
	for _, c := range []struct {
		words, deed string
		want        bool
	}{{"trash the two test documents", "remove", true}, {"please delete it", "remove", true}, {"share Nina archive test with my other account", "publish", true},
		{"sharing it with Ana", "publish", true}, {"what is my address", "add", false}, {"which files are in the folder", "remove", false},
		{"read me the document", "publish", false},
		// fail closed (the maintainer, 2026-12-11): only the plain or -ing form, never with a denial before it
		{"read the shared folder and tell me what is in it", "publish", false}, {"do not share that document", "publish", false},
		{"share the archive with my second account", "publish", true}, {"never trash it", "remove", false}, {"I deleted it", "remove", false},
		{"don't share it", "publish", false}, {"read the group and tell me what's new", "tell", false},
		{"tell Ana the meeting moved", "tell", true}, {"send the studio a message", "tell", true}, {"stop putting things there", "add", false},
		{"putting it on my list", "add", true}, {"throw away the old list", "remove", true}} {
		if got := NamesDeed(c.words, c.deed); got != c.want {
			t.Errorf("%q names %s: %v, want %v", c.words, c.deed, got, c.want)
		}
	}
}
