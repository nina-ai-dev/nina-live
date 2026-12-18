package core

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// Her cards as read (choice-cards s-eeceac6b): a which-one opened is one view, its question and options in plain words
// (the address in full, "None of these"), whom it asks; a tap answers it (the view closes answered, the option and
// "tapped"), words through her model's choose (AnswerSaid: "said"); a newer one replaces it, its time lapses it; a view
// is sent once per change, not each beat nor on a timer (the panel keeps it with the conversation). CONTROLS: a tap for another generation, for an
// option not offered, or a refused answer by words, closes nothing; a closed card is told once.
func TestACardIsOneViewWhoseCloseSaysWhy(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1000.0
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return now }}}
	var views []CardView
	k.Cfg.OnCard = func(v CardView) { views = append(views, v) }
	k.Cfg.OnScreenChoices = func([]metishome.ChoiceCard) {}
	var calls []string
	two := func() Which {
		return Which{What: "which Erin", Tool: "mail_send", Role: "owner", Options: []WhichOption{
			{ID: "o1", Label: "Erin Cooper", Detail: "erin.cooper@example.org", Args: map[string]any{"to": "o1"}},
			{ID: "o2", Label: "Erin Shaw", Detail: "erin@shaw.example", Args: map[string]any{"to": "o2"}}},
			Again: func(a map[string]any) (string, error) { calls = append(calls, a["to"].(string)); return "sent", nil }}
	}
	last := func() CardView { return views[len(views)-1] }

	if !k.OfferWhich(two()) || len(views) != 1 {
		t.Fatalf("offered: %+v", views)
	}
	v := last()
	if v.Kind != "which" || v.Card != WhichCard || v.Generation != "which-1" || v.State != CardOpen || v.Question != "Which Erin?" ||
		v.None != "None of these" || len(v.To) != 1 || v.To[0] != "owner" || v.Opened != 1000 || v.Until != 1000+whichOpen ||
		len(v.Options) != 2 || v.Options[1] != (CardOption{ID: "o2", Label: "Erin Shaw", Detail: "erin@shaw.example"}) {
		t.Fatalf("the view: %+v", v)
	}
	k.publishCards()
	if len(views) != 1 {
		t.Fatalf("an unchanged view was sent again at once: %+v", views)
	}
	now += screenAgain
	k.publishCards()
	if len(views) != 1 {
		t.Fatalf("an open view was sent again on a timer (the panel keeps it with the conversation): %+v", views)
	}

	for _, c := range [][3]string{{WhichCard, "which-0", "o1"}, {WhichCard, "which-1", "o9"}, {WaysCard, "which-1", "o1"}} {
		if _, err := k.CardAnswer(c[0], c[1], c[2]); err == nil {
			t.Fatalf("CONTROL: %v taken", c)
		}
	}
	if len(calls) != 0 || len(views) != 1 {
		t.Fatalf("CONTROL: a refused tap closed something: calls %v, views %+v", calls, views)
	}
	if _, err := k.CardAnswer(WhichCard, "which-1", "o2"); err != nil {
		t.Fatal(err)
	}
	if v := last(); v.State != CardAnswered || v.Chosen != "o2" || v.By != ByTap || v.Generation != "which-1" || len(calls) != 1 {
		t.Fatalf("tapped: %+v, calls %v", v, calls)
	}
	n := len(views)
	k.publishCards()
	now += screenAgain
	k.publishCards()
	if len(views) != n {
		t.Fatalf("CONTROL: a closed card was told again: %+v", views[n:])
	}

	// replaced by a newer one
	k.OfferWhich(two())
	k.OfferWhich(two())
	if a, b := views[len(views)-2], last(); a.Generation != "which-2" || a.State != CardReplaced || b.Generation != "which-3" || b.State != CardOpen {
		t.Fatalf("replaced: %+v then %+v", a, b)
	}
	// words: her model's choose, judged by the gate, taken here; one refused first (the card stays open)
	take := func(opt string) func() (string, error) {
		return func() (string, error) {
			return k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-3", Option: opt, Speaker: "owner"})
		}
	}
	if _, err := k.AnswerSaid(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-3", Option: "o7"}, BySaid, take("o7")); err == nil {
		t.Fatal("CONTROL: an option not offered was taken")
	}
	if last().State != CardOpen {
		t.Fatalf("CONTROL: a refused answer closed it: %+v", last())
	}
	k.views.mu.Lock()
	_, stale := k.views.shut[viewKey(WhichCard, "which-3")]
	k.views.mu.Unlock()
	if stale { // left, it would say "answered" of a card that closes otherwise (withdrawn, by a path with no mark)
		t.Fatal("a refused answer's mark was left")
	}
	if _, err := k.AnswerSaid(metishome.ChoiceAnswer{Card: WhichCard, Generation: "which-3", Option: "o1"}, BySaid, take("o1")); err != nil {
		t.Fatal(err)
	}
	if v := last(); v.State != CardAnswered || v.Chosen != "o1" || v.By != BySaid {
		t.Fatalf("said: %+v", v)
	}
	// lapsed: nobody answered in time
	k.OfferWhich(two())
	now += whichOpen + 1
	k.publishCards()
	if v := last(); v.Generation != "which-4" || v.State != CardLapsed || v.Chosen != "" {
		t.Fatalf("lapsed: %+v", v)
	}
	if _, err := k.CardAnswer(WhichCard, "which-4", "o1"); !errors.Is(err, errNotOpen) {
		t.Fatalf("CONTROL: a late tap: %v", err)
	}
}

// A held call's question as read: "May I …?", its options "Yes, this once", "No", "Always for this"; a tap answers it
// (tapped), the person's words in the room (ConfirmFrom: said); nobody answering lapses it. CONTROL: a tap that is not
// an option closes nothing.
func TestAQuestionBeforeAHeldCallIsAViewToo(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	var views []CardView
	r.k.Cfg.OnCard = func(v CardView) { views = append(views, v) }
	held := func(id string) Held {
		return Held{ID: id, Demander: "provider", Plugin: "google", Tool: "google_doc_share", Deed: "publish", Class: "record",
			What: "share the document Plans with erin.cooper@example.org", Answer: func(string) (string, error) { return "done", nil }}
	}
	last := func() CardView { return views[len(views)-1] }
	if r.k.HoldForConfirmation(held("c-1")) != "asked" || len(views) == 0 {
		t.Fatalf("not asked: %+v", views)
	}
	v := last()
	if v.Kind != "confirm" || v.Card != ConfirmCard+"c-1" || v.Generation != "c-1" || v.State != CardOpen ||
		v.Question != "May I share the document Plans with erin.cooper@example.org?" || len(v.Options) != 3 ||
		v.Options[0] != (CardOption{ID: ConfirmYes, Label: "Yes, this once"}) || v.Options[2].Label != "Always for this" {
		t.Fatalf("the view: %+v", v)
	}
	if _, err := r.k.CardAnswer(ConfirmCard+"c-1", "c-1", "maybe"); err == nil || last().State != CardOpen {
		t.Fatalf("CONTROL: not an option: %v, %+v", err, last())
	}
	if _, err := r.k.CardAnswer(ConfirmCard+"c-1", "c-1", ConfirmYes); err != nil {
		t.Fatal(err)
	}
	if v := last(); v.State != CardAnswered || v.Chosen != ConfirmYes || v.By != ByTap {
		t.Fatalf("tapped: %+v", v)
	}
	r.k.HoldForConfirmation(held("c-2"))
	if !r.k.ConfirmFrom(ViaRoom, "no") {
		t.Fatal("the room's no was not taken")
	}
	if v := last(); v.Generation != "c-2" || v.State != CardAnswered || v.Chosen != ConfirmNo || v.By != BySaid {
		t.Fatalf("said: %+v", v)
	}
}
