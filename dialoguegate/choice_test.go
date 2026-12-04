package dialoguegate

import (
	"context"
	"slices"
	"testing"

	"github.com/metis-lang-dev/metis-agent/go/pkg/metishome"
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
