package app

import (
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
)

type choiceVoice struct {
	context string
	notes   []string
	levels  []string
}

func (v *choiceVoice) Context(_ string, line string) { v.context = line }
func (v *choiceVoice) Note(level, note string) error {
	v.notes = append(v.notes, note)
	v.levels = append(v.levels, level)
	return nil
}

func TestChoiceProjectionAndLiveContext(t *testing.T) {
	hooks := remedyChoices([]string{"host"})
	offers := hooks.Offers(metishome.ChoiceView{Member: "director", Counts: map[string]int{
		"offered(begin,airing,heat,high)":  2,
		"offered(begin,cooling,heat,high)": 1,
		"offered(begin,airing,heat,low)":   0,
	}})
	if len(offers) != 1 || offers[0].ID != "heat=high" || len(offers[0].Options) != 2 || len(offers[0].Premises) != 2 {
		t.Fatalf("offers: %+v", offers)
	}
	if got := offers[0].Options[0].Reading; got != "chosen(begin,airing,heat,high)" {
		t.Fatalf("reading: %s", got)
	}
	card := metishome.ChoiceCard{ChoiceOffer: offers[0], Member: "director", Generation: "generation-1"}
	v := &choiceVoice{}
	publish := publishChoices(v, dialoguegate.New(false, nil), false, nil)
	publish([]metishome.ChoiceCard{card})
	publish([]metishome.ChoiceCard{card})
	if !strings.Contains(v.context, `"generation":"generation-1"`) || !strings.Contains(v.context, `"addressees":["host"]`) ||
		strings.Contains(v.context, "chosen(") || len(v.notes) != 1 || !strings.Contains(v.notes[0], dialoguegate.ChoiceMarker(card)) {
		t.Fatalf("context=%q notes=%v", v.context, v.notes)
	}
	if v.levels[0] != "info+ask" { // a question to the person: her narration level never holds it
		t.Errorf("the card's question went as %q", v.levels[0])
	}
	publish(nil)
	if v.context != "" || len(v.notes) != 1 {
		t.Fatalf("withdrawn context=%q notes=%v", v.context, v.notes)
	}
}
