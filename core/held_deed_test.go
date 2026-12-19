package core

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// B (choice-cards, the user: "wherever her rules hold a call for consent, the same confirm card opens at the hold"):
// a plugin's deed her rules doubt (a request with no words heard for it: R9's google_calendar_remove) is asked on
// her confirm card, its question her rules' own, and the call goes on the person's yes, once. CONTROLs: a no carries
// nothing; a deed her rules admit opens no card; a deed they decline is not held.
func TestADoubtedDeedOpensTheConfirmCardAndGoesOnTheYes(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	const plugin, tool, deed, class = "google-services", "google_calendar_remove", "remove", "appointment"
	unheard := dialoguegate.Said{Force: "request", Quote: "none"}
	var carried int
	carry := func() metishome.Outcome {
		carried++
		return metishome.Outcome{Status: "done", Text: "Removed the invented rehearsal."}
	}
	args := map[string]any{"summary": "invented rehearsal"}
	ctx := dialoguegate.WithQuote(dialoguegate.WithForce(context.Background(), "request"), "none") // her voice's turn

	hold := func() (string, string) { // → the card's id, the words for the task
		t.Helper()
		if done, refusal := r.k.JudgeDeedAs(plugin, tool, deed, class, unheard); done != nil || refusal == "" {
			t.Fatalf("not doubted: %q", refusal)
		}
		text, asked := r.k.HoldDoubted(ctx, plugin, tool, deed, class, args, carry)
		cards := r.k.ConfirmCards()
		if !asked || len(cards) != 1 || !strings.Contains(text, "shall I?") {
			t.Fatalf("held: asked %v, %q, cards %v", asked, text, cards)
		}
		if p := cards[0].Premises; len(p) != 2 || !strings.Contains(p[1], "shall I?") || !strings.Contains(text, p[1]) {
			t.Fatalf("the card's question is not her rules' own: %q (said %q)", p, text)
		}
		if v := r.k.OpenCards(); !slices.ContainsFunc(v, func(c CardView) bool { return c.Card == cards[0].ID && c.Question == cards[0].Premises[1] }) {
			t.Fatalf("her screens' card: %v", v)
		}
		return cards[0].ID, text
	}

	id, _ := hold()
	if carried != 0 {
		t.Fatal("carried before the yes")
	}
	if err := r.k.ConfirmTap(id, ConfirmYes); err != nil {
		t.Fatal(err)
	}
	if carried != 1 || len(r.k.ConfirmCards()) != 0 {
		t.Fatalf("the yes: carried %d, cards %v", carried, r.k.ConfirmCards())
	}

	id, _ = hold()
	if err := r.k.ConfirmTap(id, ConfirmNo); err != nil {
		t.Fatal(err)
	}
	if carried != 1 {
		t.Fatalf("CONTROL: a no carried it (%d)", carried)
	}

	// F7: a yes in words says what became of it, for her voice to say (the gate's spent turn carries it)
	hold()
	if answered, became := r.k.ConfirmSays(ViaRoom, "Yes."); !answered || carried != 2 || !strings.Contains(became, "Done on the yes") {
		t.Fatalf("a yes in words: %v %q, carried %d", answered, became, carried)
	}
	hold()
	if answered, became := r.k.ConfirmSays(ViaRoom, "No."); !answered || carried != 2 || !strings.Contains(became, "nothing was done") {
		t.Fatalf("CONTROL: a no in words: %v %q, carried %d", answered, became, carried)
	}

	if done, refusal := r.k.JudgeDeed(plugin, tool, deed, class); done == nil || refusal != "" {
		t.Fatalf("CONTROL: the owner's own request refused: %q", refusal)
	} else {
		done(true)
	}
	if _, asked := r.k.HoldDoubted(ctx, plugin, tool, deed, class, args, carry); asked || len(r.k.ConfirmCards()) != 0 {
		t.Fatal("CONTROL: an admitted deed opened a card")
	}
	if _, refusal := r.k.JudgeDeedAs(plugin, tool, deed, class, dialoguegate.Said{Force: "question"}); refusal == "" {
		t.Fatal("CONTROL: a question's task removed it")
	}
	if _, asked := r.k.HoldDoubted(ctx, plugin, tool, deed, class, args, carry); asked || slices.ContainsFunc(r.k.Asking(), func(a string) bool { return strings.HasPrefix(a, "d-") }) {
		t.Fatal("CONTROL: a declined deed was held")
	}
}

// F4b (nina-controller's design: "one question per hold"): a hold a person's turn is behind asks its question once,
// in the call's own result; no note asks it again (the office harness, 2026-12-19: the remove of "water the plants"
// asked twice). CONTROL: a hold from a plugin's own task (no person's turn, no result anyone hears) is asked by the note.
func TestAHeldDeedAsksItsQuestionOnce(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	const plugin, tool, deed, class = "google-services", "google_calendar_remove", "remove", "appointment"
	args := map[string]any{"summary": "invented rehearsal"}
	carry := func() metishome.Outcome { return metishome.Outcome{Status: "done", Text: "Removed."} }
	notes := func() (n int) {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		for _, s := range r.v.notes {
			if strings.HasPrefix(s, "important+ask: ") && strings.Contains(s, tool) {
				n++
			}
		}
		return n
	}
	for _, c := range []struct {
		who   string
		ctx   context.Context
		notes int
	}{
		{"her voice's turn", dialoguegate.WithQuote(dialoguegate.WithForce(context.Background(), "request"), "none"), 0},
		{"a plugin's own task (CONTROL)", context.Background(), 1},
	} {
		before := notes()
		if done, refusal := r.k.JudgeDeedAs(plugin, tool, deed, class, dialoguegate.Said{Force: "request", Quote: "none"}); done != nil || refusal == "" {
			t.Fatalf("%s: not doubted: %q", c.who, refusal)
		}
		text, asked := r.k.HoldDoubted(c.ctx, plugin, tool, deed, class, args, carry)
		if !asked || !strings.Contains(text, "shall I?") || len(r.k.ConfirmCards()) != 1 {
			t.Fatalf("%s: held %v %q, cards %v", c.who, asked, text, r.k.ConfirmCards())
		}
		if got := notes() - before; got != c.notes {
			t.Fatalf("%s: %d notes asked it, want %d (%v)", c.who, got, c.notes, r.v.notes)
		}
		if err := r.k.ConfirmTap(r.k.ConfirmCards()[0].ID, ConfirmNo); err != nil {
			t.Fatal(err)
		}
	}
}
