package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/core"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// A direct chat answers her open cards (choice-cards step 2): its task is told them numbered, and chat_choose takes
// the option ids her model meant with the person's quote, found in their message; a card of several takes the set
// (exactly those ticked, then the go), answered "by message". CONTROLS: a group's turn, a quote not in the message, a
// card no longer open, two options for a card of one, a held call's question: refused, nothing answered; the list
// leaves out a held call's question.
func TestADirectChatAnswersHerCardsByNumber(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1000.0
	k := &core.Core{Log: L, Cfg: core.Config{Now: func() float64 { return now }}}
	k.Cfg.OnScreenChoices = func([]metishome.ChoiceCard) {}
	var views []core.CardView
	k.Cfg.OnCard = func(v core.CardView) { views = append(views, v) }
	var sent []string
	offer := func(multiple bool) {
		k.OfferWhich(core.Which{What: "who gets the invitation", Tool: "mail_send", Role: "owner", Multiple: multiple, Options: []core.WhichOption{
			{ID: "o1", Label: "Erin Cooper", Detail: "erin.cooper@example.org", Args: map[string]any{"to": "o1"}},
			{ID: "o2", Label: "Mara Lind", Args: map[string]any{"to": "o2"}},
			{ID: "o3", Label: "Ines Vale", Args: map[string]any{"to": "o3"}}},
			Again: func(a map[string]any) (string, error) { sent = append(sent, a["to"].(string)); return "Sent.", nil }})
	}
	turn := chat.Turn{Via: chat.ViaDirect, Words: "1 and 3 please", Owner: true}
	p := &procs{logf: t.Logf, turnOf: func(string) (chat.Turn, bool) { return turn, true },
		cards: &cardsHooks{open: k.OpenCards, answer: k.CardAnswerAs, tick: k.CardTickAs}}
	call := func(a map[string]any) (string, string) { return p.chatChooseCall(context.Background(), a) }
	opts := func(ids ...string) []any {
		var out []any
		for _, id := range ids {
			out = append(out, id)
		}
		return out
	}

	offer(true)
	list := p.directCards()
	for _, want := range []string{"Open question 1: Who gets the invitation? (card which, generation which-1)",
		"\n  1. Erin Cooper (erin.cooper@example.org) [option o1]", "\n  3. Ines Vale [option o3]", "Several may be chosen.",
		"Answer with the numbers, e.g. 1 3"} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, list)
		}
	}
	turn.Via = chat.ViaGroup
	if st, _ := call(map[string]any{"card": "which", "generation": "which-1", "options": opts("o1"), "quote": "1 and 3"}); st != "refused" {
		t.Fatal("CONTROL: a group's turn answered")
	}
	turn.Via = chat.ViaDirect
	if st, _ := call(map[string]any{"card": "which", "generation": "which-1", "options": opts("o1", "o3"), "quote": "2 and 3"}); st != "refused" {
		t.Fatal("CONTROL: a quote not in the message")
	}
	st, said := call(map[string]any{"card": "which", "generation": "which-1", "options": opts("o3", "o1"), "quote": "1 and 3"})
	if st != "done" || strings.Join(sent, ",") != "o1,o3" || !strings.HasPrefix(said, "They chose Erin Cooper, Ines Vale.") {
		t.Fatalf("the set: %s %q, sent %v", st, said, sent)
	}
	if v := views[len(views)-1]; v.State != core.CardAnswered || v.By != core.ByMessage || strings.Join(v.ChosenSet, ",") != "o1,o3" {
		t.Fatalf("its view: %+v", v)
	}
	if st, _ := call(map[string]any{"card": "which", "generation": "which-1", "options": opts("o2"), "quote": "1 and 3"}); st != "refused" {
		t.Fatal("CONTROL: a card no longer open")
	}

	offer(false)
	turn.Words = "the second one"
	if st, _ := call(map[string]any{"card": "which", "generation": "which-2", "options": opts("o1", "o2"), "quote": "the second one"}); st != "refused" {
		t.Fatal("CONTROL: two options for a card of one")
	}
	if st, _ := call(map[string]any{"card": "which", "generation": "which-2", "options": opts("o2"), "quote": "the second one"}); st != "done" || sent[len(sent)-1] != "o2" {
		t.Fatalf("one: %s, sent %v", st, sent)
	}
	if chatCards([]core.CardView{{Card: "confirm-1", Kind: "confirm", State: core.CardOpen, Question: "May I?"}}) != "" {
		t.Fatal("CONTROL: a held call's question listed for a chat")
	}
}
