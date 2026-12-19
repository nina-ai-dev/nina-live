package dialoguegate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
)

func TestChoiceChecksDeliveryGenerationAndSpeaker(t *testing.T) {
	var answers []metishome.ChoiceAnswer
	var verdicts []string
	g := New(false, func(kind, _ string, data any) {
		if kind == "verdict" {
			verdicts = append(verdicts, data.(map[string]any)["reason"].(string))
		}
	})
	choose := g.ShadowChoose(func(a metishome.ChoiceAnswer) error {
		answers = append(answers, a)
		return nil
	})
	card := metishome.ChoiceCard{
		Generation: "generation-1",
		ChoiceOffer: metishome.ChoiceOffer{
			ID: "air", Addressees: []string{"host"},
			Options: []metishome.ChoiceOption{
				{ID: "air", Meaning: "open a window"},
				{ID: "cool", Meaning: "start the cooling"},
			},
		},
	}
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	note := func() {
		g.Observe(map[string]any{"ev": "turn", "turn": "1", "note": true, "text": "NOTE " + ChoiceMarker(card)})
	}
	speak := func(speaker, role string) {
		g.Observe(map[string]any{"ev": "turn", "turn": "2", "speaker": speaker, "role": role, "text": "fresh air please"})
	}
	args := map[string]any{"card": card.ID, "generation": card.Generation, "option": "air", "evidence": "fresh air please"}
	expect := func(outcome, reason string) {
		t.Helper()
		if got := choose(context.Background(), args); got["gate"] != outcome || verdicts[len(verdicts)-1] != reason {
			t.Fatalf("got %v with reason %q, want %q (%q)", got, verdicts[len(verdicts)-1], outcome, reason)
		}
	}

	note()
	expect(Rejected, "no person's turn")
	g.Observe(map[string]any{"ev": "reply_done", "audio": true, "said": "Shall I open a window?"})
	g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": "Shall I open a window?"})
	speak("host", "owner")
	expect(Clarify, "not heard")

	note()
	g.Observe(map[string]any{"ev": "barge_in"})
	complete := map[string]any{"ev": "reply_done", "audio": true, "said": "Shall I open a window or start the cooling?"}
	g.Observe(complete)
	g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": complete["said"].(string)})
	speak("host", "owner")
	expect(Clarify, "not heard")

	note()
	g.Observe(complete)
	g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": complete["said"].(string)})
	speak("visitor", "guest")
	expect(Clarify, "who is answering")
	speak("", "")
	expect(Clarify, "who is answering")
	speak("host", "owner")
	args["also"] = []any{"cooling"}
	expect(Clarify, "which step: cooling")
	delete(args, "also")
	expect(Committed, "")
	expect(Duplicate, "already submitted in this turn")
	want := metishome.ChoiceAnswer{Card: card.ID, Generation: card.Generation, Option: "air", Speaker: "host"}
	if !slices.Equal(answers, []metishome.ChoiceAnswer{want}) {
		t.Fatalf("runtime observer received %v, want exactly %v", answers, want)
	}

	card.Generation = "generation-2"
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	expect(Rejected, "stale")
	args["generation"] = card.Generation
	speak("host", "owner")
	expect(Clarify, "not heard")
	g.SetChoiceCards(nil)
	expect(Rejected, "stale")
	if len(answers) != 1 {
		t.Fatalf("supersession or withdrawal reached the runtime observer: %v", answers)
	}
}

// The port live: an answer judged as in shadow is handed to the runtime once, and where the voice names nobody the
// person here answers in their role (the gate's Here). CONTROLS: a card not heard in full is asked back and nothing is
// handed over; with nobody taken to be here it is "who is answering"; a person here who is no addressee is not taken;
// a runtime that refuses the answer (its offer gone) is a stale answer, not a done one.
func TestChoiceLiveHandsTheAnswerOfThePersonHere(t *testing.T) {
	var handed []metishome.ChoiceAnswer
	refuse := false
	g := New(false, nil)
	choose := g.Choose(func(a metishome.ChoiceAnswer) (string, error) {
		if refuse {
			return "", context.Canceled
		}
		handed = append(handed, a)
		return "", nil
	})
	card := metishome.ChoiceCard{Generation: "g1", ChoiceOffer: metishome.ChoiceOffer{ID: "humidity=high", Addressees: []string{"owner"},
		Options: []metishome.ChoiceOption{{ID: "begin,dehumidifying", Meaning: "begin dehumidifying"}, {ID: "begin,airing", Meaning: "begin airing"}}}}
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	args := map[string]any{"card": card.ID, "generation": "g1", "option": "begin,airing", "evidence": "open the window"}
	turn := 0
	asked := func(said string) map[string]any {
		turn++
		g.Observe(map[string]any{"ev": "turn", "turn": "n" + string(rune('0'+turn)), "note": true, "text": "NOTE " + ChoiceMarker(card)})
		g.Observe(map[string]any{"ev": "reply_done", "audio": true, "said": said})
		g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": said})
		turn++
		g.Observe(map[string]any{"ev": "turn", "turn": "p" + string(rune('0'+turn)), "text": "open the window"}) // no speaker named
		return choose(context.Background(), args)
	}
	const both = "Shall I begin dehumidifying or begin airing?"
	if got := asked("Shall I begin airing?"); got["gate"] != Clarify || len(handed) != 0 {
		t.Fatalf("CONTROL: a card half heard: %v, handed %v", got, handed)
	}
	if got := asked(both); got["gate"] != Clarify || len(handed) != 0 {
		t.Fatalf("CONTROL: nobody taken to be here: %v", got)
	}
	g.Here = func() (string, string) { return "guest", "guest" }
	if got := asked(both); got["gate"] != Clarify || len(handed) != 0 {
		t.Fatalf("CONTROL: a guest here, the owner addressed: %v", got)
	}
	g.Here = func() (string, string) { return "owner", "owner" }
	got := asked(both)
	want := metishome.ChoiceAnswer{Card: card.ID, Generation: "g1", Option: "begin,airing", Speaker: "owner"}
	if got["status"] != "done" || got["gate"] != Committed || !slices.Equal(handed, []metishome.ChoiceAnswer{want}) {
		t.Fatalf("the owner here: %v, handed %v", got, handed)
	}
	refuse = true
	if got := asked(both); got["gate"] != Rejected || got["status"] == "done" || len(handed) != 1 {
		t.Fatalf("CONTROL: the runtime refuses: %v, handed %v", got, handed)
	}
}

// The live model leaves the card out of choose, though it is required (Pascal, 2026-12-13: "Mara, the first one."
// refused "stale"): the generation names the open card. CONTROL: a generation no open card has is still stale.
func TestChoiceWithNoCardNamedIsTheCardOfItsGeneration(t *testing.T) {
	var handed []metishome.ChoiceAnswer
	g := New(false, nil)
	g.Here = func() (string, string) { return "owner", "owner" }
	choose := g.Choose(func(a metishome.ChoiceAnswer) (string, error) { handed = append(handed, a); return "", nil })
	card := metishome.ChoiceCard{Generation: "which-3", ChoiceOffer: metishome.ChoiceOffer{ID: "which", Addressees: []string{"owner"},
		Options: []metishome.ChoiceOption{{ID: "g-1", Meaning: "Mara L."}}}}
	other := metishome.ChoiceCard{Generation: "ways-2", ChoiceOffer: metishome.ChoiceOffer{ID: "ways", Addressees: []string{"owner"},
		Options: []metishome.ChoiceOption{{ID: "g-1", Meaning: "Mara L."}}}}
	g.SetChoiceCards([]metishome.ChoiceCard{card, other})
	g.Observe(map[string]any{"ev": "turn", "turn": "n1", "note": true, "text": "NOTE " + ChoiceMarker(card)})
	g.Observe(map[string]any{"ev": "reply_done", "audio": true, "said": "Shall I invite Mara L.?"})
	g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": "Shall I invite Mara L.?"})
	g.Observe(map[string]any{"ev": "turn", "turn": "p2", "text": "Mara, the first one."})
	if got := choose(context.Background(), map[string]any{"generation": "which-9", "option": "g-1"}); got["gate"] != Rejected || len(handed) != 0 {
		t.Fatalf("CONTROL: a generation not open: %v", got)
	}
	got := choose(context.Background(), map[string]any{"generation": "which-3", "option": "g-1"})
	want := metishome.ChoiceAnswer{Card: "which", Generation: "which-3", Option: "g-1", Speaker: "owner"}
	if got["gate"] != Committed || !slices.Equal(handed, []metishome.ChoiceAnswer{want}) {
		t.Fatalf("no card named: %v, handed %v", got, handed)
	}
}

// A turn that is, word for word, one option of an open card is the answer to it: a request made of it is refused,
// and told to choose (Pascal, 2026-12-13: "Mara L.", the which-one card open, switched the home to its night scene).
// CONTROLS: other words go as before; words two options share are no one option; with no card open, nothing is read.
func TestATurnThatIsAnOptionOfAnOpenCardIsItsAnswer(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("home_scenes", tool(calls))
	night := map[string]any{"intent": "NIGHT", "act": "request"}
	turn(g, "u1", "Mara L.", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 1 {
		t.Fatalf("CONTROL: no card open: %v", s.verdicts)
	}
	g.SetChoiceCards([]metishome.ChoiceCard{{Generation: "which-3", ChoiceOffer: metishome.ChoiceOffer{ID: "which",
		Addressees: []string{"owner"}, Options: []metishome.ChoiceOption{
			{ID: "g-1", Meaning: "Mara L., mara.k@example.net"}, {ID: "g-2", Meaning: "Mara Lee, mara.lee@example.net"}}}}})
	turn(g, "u2", "Mara L.", false)
	r := call(g, f, night)
	if last(s) != Clarify || *calls != 1 || !strings.Contains(fmt.Sprint(r), "call choose with card which, generation which-3, option g-1") {
		t.Fatalf("the card's answer made a scene: %v %v", s.verdicts, r)
	}
	turn(g, "u2b", "Yes, Mara L.", false) // answer words beside it (Pascal, 2026-12-13: told her as the person's name)
	if r := call(g, f, night); last(s) != Clarify || *calls != 1 || !strings.Contains(fmt.Sprint(r), "option g-1") {
		t.Fatalf("yes and the option: %v %v", s.verdicts, r)
	}
	turn(g, "u2c", "Yes, please.", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 2 {
		t.Fatalf("CONTROL: answer words alone name no option: %v", s.verdicts)
	}
	*calls = 1
	turn(g, "u3", "Mara", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 2 {
		t.Fatalf("CONTROL: words two options share: %v", s.verdicts)
	}
	turn(g, "u4", "Good night, Mara L.", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 3 {
		t.Fatalf("CONTROL: other words too: %v", s.verdicts)
	}
}

// A card of several (choice-cards 7b): words tick and untick through choose with tick, judged as an answer, handed to
// the Tick hook (nothing answered); the go is choose with option done, handed as the answer. CONTROLS: a tick or a go
// on a card of one is refused and nothing handed; a tick with a word other than tick or untick is refused; a go the
// host refuses (nothing ticked) is rejected with that reason, so she can say it.
func TestChoiceOfSeveralTicksByWordsThenGoes(t *testing.T) {
	var handed []metishome.ChoiceAnswer
	var ticks []string
	refuse := false
	several := true
	g := New(false, nil)
	g.Here = func() (string, string) { return "owner", "owner" }
	g.Several = func(card, gen string) bool { return several }
	g.Tick = func(a metishome.ChoiceAnswer, on bool) (string, error) {
		ticks = append(ticks, a.Option+map[bool]string{true: "+", false: "-"}[on])
		return "Ticked now: …", nil
	}
	choose := g.Choose(func(a metishome.ChoiceAnswer) (string, error) {
		if refuse {
			return "", errors.New("nothing is ticked yet")
		}
		handed = append(handed, a)
		return "They chose …", nil
	})
	card := metishome.ChoiceCard{Generation: "which-1", ChoiceOffer: metishome.ChoiceOffer{ID: "which", Addressees: []string{"owner"},
		Options: []metishome.ChoiceOption{{ID: "o1", Meaning: "Erin Cooper"}, {ID: "o2", Meaning: "Mara Lind"}}}}
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	turn := 0
	say := func(args map[string]any) map[string]any {
		turn++
		g.Observe(map[string]any{"ev": "turn", "turn": fmt.Sprintf("n%d", turn), "note": true, "text": "NOTE " + ChoiceMarker(card)})
		g.Observe(map[string]any{"ev": "reply_done", "audio": true, "said": "Which of these: Erin Cooper, Mara Lind?"})
		g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": "Which of these: Erin Cooper, Mara Lind?"})
		turn++
		g.Observe(map[string]any{"ev": "turn", "turn": fmt.Sprintf("p%d", turn), "text": "both of them"})
		args["card"], args["generation"], args["evidence"] = "which", "which-1", "both of them"
		return choose(context.Background(), args)
	}
	if got := say(map[string]any{"option": "o1", "tick": "tick"}); got["gate"] != Committed || got["text"] != "Ticked now: …" {
		t.Fatalf("a tick: %v", got)
	}
	say(map[string]any{"option": "o2", "tick": "tick"})
	say(map[string]any{"option": "o1", "tick": "untick"})
	if fmt.Sprint(ticks) != "[o1+ o2+ o1-]" || len(handed) != 0 {
		t.Fatalf("ticks %v, handed %v (nothing is answered by a tick)", ticks, handed)
	}
	if got := say(map[string]any{"option": "o1", "tick": "maybe"}); got["gate"] != Rejected || len(ticks) != 3 {
		t.Fatalf("CONTROL: a tick word not tick or untick: %v", got)
	}
	refuse = true
	if got := say(map[string]any{"option": ChoiceDone}); got["gate"] != Rejected || !strings.Contains(fmt.Sprint(got), "nothing is ticked yet") {
		t.Fatalf("CONTROL: a go the host refuses: %v", got)
	}
	refuse = false
	if got := say(map[string]any{"option": ChoiceDone}); got["status"] != "done" || len(handed) != 1 || handed[0].Option != ChoiceDone {
		t.Fatalf("the go: %v, handed %v", got, handed)
	}
	several = false
	n := len(handed)
	if got := say(map[string]any{"option": "o1", "tick": "tick"}); got["gate"] != Rejected || len(ticks) != 3 {
		t.Fatalf("CONTROL: a tick on a card of one: %v", got)
	}
	if got := say(map[string]any{"option": ChoiceDone}); got["gate"] != Rejected || len(handed) != n {
		t.Fatalf("CONTROL: a go on a card of one: %v", got)
	}
}

// A choose the gate did not take says so plainly (choice-cards explore run 1, defect 4: on a note's turn her own
// choose was refused, and she told the person "I've noted your preference"): nothing was answered, why, and that the
// card is still open. CONTROLS: a card gone says no such question is open; an answer the gate
// takes says neither.
func TestARefusedChoiceSaysNothingWasAnsweredAndTheCardIsOpen(t *testing.T) {
	g := New(false, nil)
	choose := g.ShadowChoose(func(metishome.ChoiceAnswer) error { return nil })
	card := metishome.ChoiceCard{Generation: "which-1", ChoiceOffer: metishome.ChoiceOffer{ID: "which", Addressees: []string{"member"},
		Options: []metishome.ChoiceOption{{ID: "g-1", Meaning: "Kit Ora"}, {ID: "g-2", Meaning: "Kit Orr"}}}}
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	args := func(gen, ev string) map[string]any {
		return map[string]any{"card": "which", "generation": gen, "option": "g-1", "evidence": ev}
	}
	g.Observe(map[string]any{"ev": "turn", "turn": "1", "note": true, "text": "NOTE " + ChoiceMarker(card)})
	got := choose(context.Background(), args("which-1", "kit ora"))
	if got["status"] != "refused" || got["answered"] != false || got["card_open"] != true || got["reason"] != "no person's turn" {
		t.Errorf("her own choose on a note's turn: %v", got)
	}
	g.Observe(map[string]any{"ev": "reply_done", "audio": true, "said": "Did you mean Kit Ora or Kit Orr?"})
	g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": "Did you mean Kit Ora or Kit Orr?"})
	g.Observe(map[string]any{"ev": "turn", "turn": "2", "speaker": "member", "role": "member", "text": "Kit Orr please"})
	got = choose(context.Background(), args("which-0", "Kit Orr please"))
	if got["answered"] != false || got["card_open"] != false || got["reason"] != "stale" {
		t.Errorf("CONTROL: a card gone: %v", got)
	}
	a := args("which-1", "Kit Orr please")
	a["option"] = "g-2"
	if got = choose(context.Background(), a); got["status"] == "refused" || got["answered"] != nil {
		t.Errorf("CONTROL: the person's answer, heard: %v", got)
	}
}

// A card is heard when her reply that says its options reached the person on their channel, as the renderer that
// showed it says (its delivered event): played by her voice, or drawn in the chat where they typed with her voice off. CONTROLS:
// a reply neither played nor drawn leaves it unheard; a delivery of other words, or after the next turn, does too.
func TestACardIsHeardWhenItsReplyIsDeliveredOnThePersonsChannel(t *testing.T) {
	card := metishome.ChoiceCard{Generation: "which-1", ChoiceOffer: metishome.ChoiceOffer{ID: "which", Addressees: []string{"member"},
		Options: []metishome.ChoiceOption{{ID: "g-1", Meaning: "Kit Ora"}, {ID: "g-2", Meaning: "Kit Orr"}}}}
	const said = "Did you mean Kit Ora or Kit Orr?"
	run := func(deliver func(g *Gate)) map[string]any {
		g := New(false, nil)
		choose := g.ShadowChoose(func(metishome.ChoiceAnswer) error { return nil })
		g.SetChoiceCards([]metishome.ChoiceCard{card})
		g.Observe(map[string]any{"ev": "turn", "turn": "1", "note": true, "text": "NOTE " + ChoiceMarker(card)})
		g.Observe(map[string]any{"ev": "reply_done", "audio": false, "said": said})
		deliver(g)
		g.Observe(map[string]any{"ev": "turn", "turn": "2", "speaker": "member", "role": "member", "text": "The second one."})
		return choose(context.Background(), map[string]any{"card": "which", "generation": "which-1", "option": "g-2", "evidence": "The second one."})
	}
	if got := run(func(g *Gate) {
		g.Observe(map[string]any{"ev": "delivered", "by": "screen", "said": " did you mean kit ora or kit orr "})
	}); got["gate"] != Committed {
		t.Errorf("drawn in the chat, her voice off: %v", got)
	}
	if got := run(func(*Gate) {}); got["gate"] != Clarify || got["reason"] != "not heard" {
		t.Errorf("CONTROL: neither played nor drawn: %v", got)
	}
	if got := run(func(g *Gate) { g.Observe(map[string]any{"ev": "delivered", "by": "screen", "said": "Anything else?"}) }); got["reason"] != "not heard" {
		t.Errorf("CONTROL: other words delivered: %v", got)
	}
	if got := run(func(g *Gate) {
		g.Observe(map[string]any{"ev": "turn", "turn": "1b", "speaker": "member", "role": "member", "text": "hm"})
		g.Observe(map[string]any{"ev": "delivered", "by": "voice", "said": said})
	}); got["reason"] != "not heard" {
		t.Errorf("CONTROL: delivered after the next turn: %v", got)
	}
}

// A card is heard from any reply of hers after it opened that says each option and reached the person, not only the
// reply to its note (choice-cards retest, 2026-12-18: the note's reply was "Kit Ora.", and her "Did you mean Kit Ora
// or Kit Orr?" in the turn the card opened never counted): in the turn it opened, or a later turn's asking again.
// CONTROL: a reply that says one option leaves it unheard.
func TestACardIsHeardFromAnyDeliveredReplyThatSaysItsOptions(t *testing.T) {
	card := metishome.ChoiceCard{Generation: "which-1", ChoiceOffer: metishome.ChoiceOffer{ID: "which", Addressees: []string{"member"},
		Options: []metishome.ChoiceOption{{ID: "g-1", Meaning: "Kit Ora"}, {ID: "g-2", Meaning: "Kit Orr"}}}}
	answer := func(g *Gate) map[string]any {
		choose := g.ShadowChoose(func(metishome.ChoiceAnswer) error { return nil })
		g.Observe(map[string]any{"ev": "turn", "turn": "9", "speaker": "member", "role": "member", "text": "The second one."})
		return choose(context.Background(), map[string]any{"card": "which", "generation": "which-1", "option": "g-2", "evidence": "The second one."})
	}
	reply := func(g *Gate, said string) {
		g.Observe(map[string]any{"ev": "reply_done", "audio": false, "said": said})
		g.Observe(map[string]any{"ev": "delivered", "by": "screen", "said": said})
	}
	// the card opens in the person's turn (a tool found several), and her reply to that turn asks it
	g := New(false, nil)
	g.Observe(map[string]any{"ev": "turn", "turn": "1", "speaker": "member", "role": "member", "text": "Draft a mail to kit.or@example.org"})
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	reply(g, "I can't send that mail yet. Did you mean Kit Ora or Kit Orr?")
	if got := answer(g); got["gate"] != Committed {
		t.Errorf("asked in the turn it opened: %v", got)
	}
	// its note's reply says one; her asking again in the next turn says both
	g = New(false, nil)
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	g.Observe(map[string]any{"ev": "turn", "turn": "1", "note": true, "text": "NOTE " + ChoiceMarker(card)})
	reply(g, "Kit Ora.")
	if got := answer(g); got["reason"] != "not heard" {
		t.Errorf("CONTROL: one option said: %v", got)
	}
	reply(g, "I didn't catch that. Were you saying Kit Ora or Kit Orr?")
	if got := answer(g); got["gate"] != Committed {
		t.Errorf("asked again: %v", got)
	}
}

// A "Yes." her registry took as the answer to her question (the turn spent) is told as answered, with what became of
// it, when her choose comes after it (claudia, Pocket 184, S6: the entry was removed on the yes, her choose was refused
// "nothing was answered", and she said "that choice hasn't been processed"). CONTROL: a turn not spent stays unanswered.
func TestAChooseAfterASpentYesSaysWhatBecameOfIt(t *testing.T) {
	g := New(true, func(string, string, any) {})
	choose := g.ShadowChoose(func(metishome.ChoiceAnswer) error { return nil })
	card := metishome.ChoiceCard{Generation: "g1", ChoiceOffer: metishome.ChoiceOffer{ID: "confirm:c-1", Addressees: []string{"host"},
		Options: []metishome.ChoiceOption{{ID: "yes", Meaning: "yes"}, {ID: "no", Meaning: "no"}}}}
	g.SetChoiceCards([]metishome.ChoiceCard{card})
	args := map[string]any{"card": card.ID, "generation": card.Generation, "option": "yes", "evidence": "Yes."}

	g.Observe(map[string]any{"ev": "turn", "turn": "1", "speaker": "host", "role": "owner", "text": "Yes."})
	g.Spend("Done on the yes: take the entry off the to-do list.")
	r := choose(context.Background(), args)
	if r["answered"] != true || r[AnswerField] != "Done on the yes: take the entry off the to-do list." {
		t.Fatalf("a spent yes: %v", r)
	}

	g.Observe(map[string]any{"ev": "turn", "turn": "2", "speaker": "host", "role": "owner", "text": "Yes."})
	if r := choose(context.Background(), args); r["answered"] != false || r[AnswerField] != nil {
		t.Fatalf("CONTROL: a turn not spent: %v", r)
	}
}
