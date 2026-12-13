package dialoguegate

import (
	"context"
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
	speak("host", "owner")
	expect(Clarify, "not heard")

	note()
	g.Observe(map[string]any{"ev": "barge_in"})
	complete := map[string]any{"ev": "reply_done", "audio": true, "said": "Shall I open a window or start the cooling?"}
	g.Observe(complete)
	speak("host", "owner")
	expect(Clarify, "not heard")

	note()
	g.Observe(complete)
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

// The live model leaves the card out of choose, though it is required (Pascal, 2026-12-13: "Vlad, the first one."
// refused "stale"): the generation names the open card. CONTROL: a generation no open card has is still stale.
func TestChoiceWithNoCardNamedIsTheCardOfItsGeneration(t *testing.T) {
	var handed []metishome.ChoiceAnswer
	g := New(false, nil)
	g.Here = func() (string, string) { return "owner", "owner" }
	choose := g.Choose(func(a metishome.ChoiceAnswer) (string, error) { handed = append(handed, a); return "", nil })
	card := metishome.ChoiceCard{Generation: "which-3", ChoiceOffer: metishome.ChoiceOffer{ID: "which", Addressees: []string{"owner"},
		Options: []metishome.ChoiceOption{{ID: "g-1", Meaning: "Vlad K."}}}}
	other := metishome.ChoiceCard{Generation: "ways-2", ChoiceOffer: metishome.ChoiceOffer{ID: "ways", Addressees: []string{"owner"},
		Options: []metishome.ChoiceOption{{ID: "g-1", Meaning: "Vlad K."}}}}
	g.SetChoiceCards([]metishome.ChoiceCard{card, other})
	g.Observe(map[string]any{"ev": "turn", "turn": "n1", "note": true, "text": "NOTE " + ChoiceMarker(card)})
	g.Observe(map[string]any{"ev": "reply_done", "audio": true, "said": "Shall I invite Vlad K.?"})
	g.Observe(map[string]any{"ev": "turn", "turn": "p2", "text": "Vlad, the first one."})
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
// and told to choose (Pascal, 2026-12-13: "Vlad K.", the which-one card open, switched the home to its night scene).
// CONTROLS: other words go as before; words two options share are no one option; with no card open, nothing is read.
func TestATurnThatIsAnOptionOfAnOpenCardIsItsAnswer(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("home_scenes", tool(calls))
	night := map[string]any{"intent": "NIGHT", "act": "request"}
	turn(g, "u1", "Vlad K.", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 1 {
		t.Fatalf("CONTROL: no card open: %v", s.verdicts)
	}
	g.SetChoiceCards([]metishome.ChoiceCard{{Generation: "which-3", ChoiceOffer: metishome.ChoiceOffer{ID: "which",
		Addressees: []string{"owner"}, Options: []metishome.ChoiceOption{
			{ID: "g-1", Meaning: "Vlad K., vlad.k@example.net"}, {ID: "g-2", Meaning: "Vlad Lee, vlad.lee@example.net"}}}}})
	turn(g, "u2", "Vlad K.", false)
	r := call(g, f, night)
	if last(s) != Clarify || *calls != 1 || !strings.Contains(fmt.Sprint(r), "call choose with card which, generation which-3, option g-1") {
		t.Fatalf("the card's answer made a scene: %v %v", s.verdicts, r)
	}
	turn(g, "u2b", "Yes, Vlad K.", false) // answer words beside it (Pascal, 2026-12-13: told her as the person's name)
	if r := call(g, f, night); last(s) != Clarify || *calls != 1 || !strings.Contains(fmt.Sprint(r), "option g-1") {
		t.Fatalf("yes and the option: %v %v", s.verdicts, r)
	}
	turn(g, "u2c", "Yes, please.", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 2 {
		t.Fatalf("CONTROL: answer words alone name no option: %v", s.verdicts)
	}
	*calls = 1
	turn(g, "u3", "Vlad", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 2 {
		t.Fatalf("CONTROL: words two options share: %v", s.verdicts)
	}
	turn(g, "u4", "Good night, Vlad K.", false)
	call(g, f, night)
	if last(s) != Committed || *calls != 3 {
		t.Fatalf("CONTROL: other words too: %v", s.verdicts)
	}
}
