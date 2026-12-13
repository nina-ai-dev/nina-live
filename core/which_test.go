package core

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// A tool's several as a card (core/which.go): the card is on her screens and the voice's, each option the tool's
// label; the person's choice, said or touched, closes it and makes the call again with that option's own arguments.
// CONTROLS: nowhere to show it, or an option with no label, opens nothing; an answer for another generation, after its
// time, or for an option not offered is refused and calls nothing; "none of these" closes it with nothing called; a
// newer card replaces it; the call again failing is an error, not a choice made.
func TestSeveralAreACardAndTheChoiceCallsAgainWithItsOwnArguments(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1000.0
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return now }}}
	var calls []map[string]any
	fail := false
	two := func() Which {
		return Which{What: "which Erin", Tool: "chat_send", Role: "owner", Options: []WhichOption{
			{ID: "wa-1", Label: "Erin Cooper", Detail: "…1234, in Choir", Args: map[string]any{"to": "wa-1"}},
			{ID: "wa-2", Label: "Erin Vale", Detail: "…9876", Args: map[string]any{"to": "wa-2"}}},
			Again: func(a map[string]any) (string, error) {
				calls = append(calls, a)
				if fail {
					return "", errors.New("the channel is away")
				}
				return "sent to " + a["to"].(string), nil
			}}
	}
	if k.OfferWhich(two()) {
		t.Fatal("CONTROL: offered with nowhere to show it")
	}
	var screens, voice [][]metishome.ChoiceCard
	k.Cfg.OnScreenChoices = func(c []metishome.ChoiceCard) { screens = append(screens, c) }
	k.Cfg.OnChoiceCards = func(c []metishome.ChoiceCard) { voice = append(voice, c) }
	bad := two()
	bad.Options[1].Label = ""
	if k.OfferWhich(bad) || len(screens) != 0 {
		t.Fatal("CONTROL: an option with no label was offered")
	}
	if !k.OfferWhich(two()) || len(screens) != 1 || len(voice) != 1 || len(screens[0]) != 1 {
		t.Fatalf("not offered: %v %v", screens, voice)
	}
	c := screens[0][0]
	if c.ID != WhichCard || c.Generation != "which-1" || c.Addressees[0] != "owner" || len(c.Options) != 2 ||
		c.Options[0].ID != "wa-1" || c.Options[0].Meaning != "Erin Cooper, …1234, in Choir" || !strings.Contains(c.Premises[0], "which Erin") {
		t.Fatalf("the card: %+v", c)
	}
	for _, a := range []metishome.ChoiceAnswer{{Card: WhichCard, Generation: "which-0", Option: "wa-1"},
		{Card: WaysCard, Generation: "which-1", Option: "wa-1"}, {Card: WhichCard, Generation: "which-1", Option: "wa-9"}} {
		if _, err := k.TakeWhich(a); err == nil || len(calls) != 0 || len(k.whichCards()) != 1 {
			t.Errorf("CONTROL: %+v taken: %v, %d calls", a, err, len(calls))
		}
	}
	res, err := k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-1", Option: "wa-2", Speaker: "owner"})
	if err != nil || res != "They chose Erin Vale. sent to wa-2" || len(calls) != 1 || calls[0]["to"] != "wa-2" {
		t.Fatalf("chosen: %q %v %v", res, err, calls)
	}
	if len(k.whichCards()) != 0 || len(screens[len(screens)-1]) != 0 {
		t.Errorf("the card stayed open: %v", screens[len(screens)-1])
	}
	if _, err := k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-1", Option: "wa-1"}); err == nil || len(calls) != 1 {
		t.Errorf("CONTROL: answered twice: %v", err)
	}

	k.OfferWhich(two())
	if res, err := k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-2", Option: WhichNone}); err != nil ||
		!strings.Contains(res, "nothing was done") || len(calls) != 1 || len(k.whichCards()) != 0 {
		t.Errorf("CONTROL: none of these: %q %v, %d calls", res, err, len(calls))
	}
	k.OfferWhich(two())
	k.OfferWhich(two())
	if cs := k.whichCards(); len(cs) != 1 || cs[0].Generation != "which-4" {
		t.Errorf("CONTROL: a newer card: %+v", cs)
	}
	now += whichOpen + 1
	if _, err := k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-4", Option: "wa-1"}); err == nil || len(calls) != 1 {
		t.Errorf("CONTROL: after its time: %v", err)
	}
	fail = true
	k.OfferWhich(two())
	if _, err := k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-5", Option: "wa-1"}); err == nil || len(calls) != 2 {
		t.Errorf("CONTROL: the call again failed, taken as done: %v", err)
	}
}

// Her screens are sent the open cards when they change, and again every screenAgain while one is open (a screen
// opened since sees it), never each beat (Pascal, 2026-12-13: "choices" logged and sent once a second while a card was
// open). CONTROL: the card closing is sent at once; with nothing open, nothing is sent again.
func TestScreensAreSentACardOnAChangeNotEachBeat(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1000.0
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return now }}}
	var screens [][]metishome.ChoiceCard
	k.Cfg.OnScreenChoices = func(c []metishome.ChoiceCard) { screens = append(screens, c) }
	k.publishCards() // her first beat: nothing open, said once
	for i := 0; i < 5; i++ {
		now++
		k.publishCards()
	}
	if len(screens) != 1 || len(screens[0]) != 0 {
		t.Fatalf("nothing open: sent %d times", len(screens))
	}
	k.OfferWhich(Which{What: "which Erin", Tool: "chat_send", Role: "owner", Options: []WhichOption{
		{ID: "wa-1", Label: "Erin Cooper", Args: map[string]any{"to": "wa-1"}}, {ID: "wa-2", Label: "Erin Vale", Args: map[string]any{"to": "wa-2"}}},
		Again: func(map[string]any) (string, error) { return "sent", nil }})
	if len(screens) != 2 || len(screens[1]) != 1 {
		t.Fatalf("a card opened: %v", screens)
	}
	for i := 0; i < 9; i++ { // her beats, a second apart
		now++
		k.publishCards()
	}
	if len(screens) != 2 {
		t.Fatalf("sent each beat: %d", len(screens))
	}
	now++
	k.publishCards()
	if len(screens) != 3 || len(screens[2]) != 1 {
		t.Fatalf("not sent again after %vs: %d", screenAgain, len(screens))
	}
	if _, err := k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-1", Option: WhichNone}); err != nil {
		t.Fatal(err)
	}
	now++
	k.publishCards()
	if len(screens) != 4 || len(screens[3]) != 0 {
		t.Fatalf("CONTROL: closed, sent at once and only once: %d", len(screens))
	}
}
