package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/timers"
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
	// her home domain's doubted request: the same (its quote rides in its arguments, from her home tool's call)
	for i, c := range []struct {
		who   string
		args  map[string]any
		notes int
	}{
		{"her voice's turn", map[string]any{"summary": "invented rehearsal", "force": "request", "quote": "none"}, 0},
		{"a step with no turn behind it (CONTROL)", map[string]any{"summary": "invented rehearsal"}, 1},
	} {
		before := notes()
		q := metishome.Request{ID: fmt.Sprintf("q%d", i), Domain: "agenda", Verb: "home_agenda", Args: c.args}
		r.k.askRules(q, ontolink.Ticket{Deed: deed, Class: class})
		if !slices.Contains(r.k.Asking(), "r-"+q.ID) {
			t.Fatalf("%s: no card (%v)", c.who, r.k.Asking())
		}
		n := 0
		r.v.mu.Lock()
		for _, s := range r.v.notes[before:] {
			if strings.HasPrefix(s, "important+ask: ") {
				n++
			}
		}
		r.v.mu.Unlock()
		if n != c.notes {
			t.Fatalf("%s: %d notes asked it, want %d", c.who, n, c.notes)
		}
		if err := r.k.ConfirmTap(ConfirmCard+"r-"+q.ID, ConfirmNo); err != nil {
			t.Fatal(err)
		}
	}
}

// The second yes (nina-controller's design; the office harness, 2026-12-19: after "Yes, remove it." did not count,
// "Yes." went as a new request): while a hold's question is open her words go to it first; a yes that does not count
// is refused again with the same words, and the one question still waits, never a second. CONTROL: with no question
// open, the same words answer nothing (a new request, the voice's as any turn).
func TestASecondYesThatDoesNotCountGoesToTheSameQuestion(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	var yeses int
	h := Held{ID: "x-1", Demander: "rules", Plugin: "google-services", Tool: "google_calendar_remove", Deed: "remove",
		Class: "appointment", What: "remove the appointment: summary “invented rehearsal”",
		Answer: func(choice string) (string, error) {
			if choice == ConfirmNo {
				return "", nil
			}
			yeses++
			return "", ErrNotTheirs // an office: not the administrator's yes
		}}
	if got := r.k.HoldForConfirmation(h); got != "asked" {
		t.Fatalf("held: %s", got)
	}
	var first string
	for i, words := range []string{"Yes, remove it.", "Yes."} {
		answered, became := r.k.ConfirmSays(ViaRoom, words)
		if !answered || !strings.Contains(became, "does not count") || !slices.Equal(r.k.Asking(), []string{"x-1"}) {
			t.Fatalf("%q: answered %v %q, open %v", words, answered, became, r.k.Asking())
		}
		if i == 0 {
			first = became
		} else if became != first {
			t.Fatalf("the second yes in other words: %q, first %q", became, first)
		}
	}
	if yeses != 2 || len(r.k.ConfirmCards()) != 1 {
		t.Fatalf("yeses %d, cards %v", yeses, r.k.ConfirmCards())
	}
	if answered, _ := r.k.ConfirmSays(ViaRoom, "No."); !answered || len(r.k.Asking()) != 0 {
		t.Fatalf("the no: %v, open %v", answered, r.k.Asking())
	}
	if answered, became := r.k.ConfirmSays(ViaRoom, "Yes."); answered || became != "" || yeses != 2 {
		t.Fatalf("CONTROL: no question open, and \"Yes.\" answered one: %v %q", answered, became)
	}
}

// A timer asked for a while (claudia's harness, 2026-12-18: "do you want it for a while?", then "Yes, set it and
// leave it." got nothing): her rules ask whether to set it and leave it so, and that hold goes through her one confirm
// card like every other (nina-controller, 2026-12-19), so it is an open question by itself (QuestionOpen), asked once
// (her voice's turn: in the call's result, no note), and the yes sets it. CONTROL: a refusal that asks nothing (the
// same timer, only asked about) opens no card.
func TestATimerForAWhileIsAskedOnTheConfirmCard(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || r.k.Timers == nil {
		t.Skip("no ontology or no timers")
	}
	var home *tasks.Tool
	for _, h := range r.k.HomeTools() {
		if h.Name == "home_timers" {
			home = &h
		}
	}
	if home == nil {
		t.Skip("no timers card")
	}
	said := func(force string) context.Context {
		return dialoguegate.WithQuote(dialoguegate.WithForce(context.Background(), force), "heard")
	}
	timer := map[string]any{"intent": "SET", "minutes": 20, "subject": "invented pasta", "for_minutes": 20}

	status, text := home.Call(said("question"), timer) // CONTROL first: only asked about
	if status == "done" || len(r.k.Asking()) != 0 {
		t.Fatalf("CONTROL: a refusal that asks nothing: %s %q, open %v", status, text, r.k.Asking())
	}
	notes := len(r.v.notes)
	status, text = home.Call(said("request"), timer)
	if status == "done" || !strings.Contains(text, "leave it so") {
		t.Fatalf("a timer for a while: %s %q", status, text)
	}
	var open []string
	for i := 0; i < 50 && len(open) == 0; i++ { // asked on its own goroutine, out of the service's lock
		time.Sleep(20 * time.Millisecond)
		open = r.k.Asking()
	}
	if len(open) != 1 || !strings.HasPrefix(open[0], "i-") || !r.k.QuestionOpen() {
		t.Fatalf("no card for it: open %v, question open %v", open, r.k.QuestionOpen())
	}
	if q := r.k.ConfirmCards()[0].Premises; !strings.Contains(strings.Join(q, " "), "leave it so") {
		t.Fatalf("the card's question: %q", q)
	}
	r.v.mu.Lock()
	for _, n := range r.v.notes[notes:] {
		if strings.HasPrefix(n, "important+ask: ") {
			t.Errorf("asked twice: %q", n)
		}
	}
	r.v.mu.Unlock()
	if err := r.k.ConfirmTap(ConfirmCard+open[0], ConfirmYes); err != nil {
		t.Fatal(err)
	}
	if len(r.k.Asking()) != 0 || !slices.ContainsFunc(r.k.Timers.Items(), func(it timers.Item) bool { return strings.Contains(it.Text, "pasta") }) {
		t.Fatalf("the yes: open %v, timers %v", r.k.Asking(), r.k.Timers.Items())
	}
}
