package core

import (
	"fmt"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// With her rules (ontology/behavior/reach over behavior/pick, composed in her director): a word to a person with no
// contact point named is asked as a card when the provider has several, taken without asking when it has one, and
// said when it has none, on both channels (mail addresses, phone numbers). The person's choice on the card is taken
// by her rules. CONTROLS: a channel her rules do not know decides nothing; a choice with no pick asked is not taken.
func TestAContactPointIsPickedByHerRules(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if !r.k.knows("sending(") {
		t.Skip("the director has no reach member")
	}
	for _, c := range []struct{ channel, slot string }{{"by_mail", "mail_address"}, {"by_phone", "phone_number"}} {
		for n, want := range map[int]PickOutcome{0: PickNone, 1: PickSole, 2: PickAsk, 5: PickAsk} {
			slot, got := r.k.PickPoint(c.channel, "person", n)
			if got != want || slot != c.slot {
				t.Errorf("%s, %d points: %q %v, want %q %v", c.channel, n, slot, got, c.slot, want)
			}
		}
		if !r.k.PickTaken(c.channel, "person", c.slot) {
			t.Errorf("%s: the person's choice not taken", c.channel)
		}
	}
	if slot, got := r.k.PickPoint("by_pigeon", "person", 2); got != PickUnknown || slot != "" {
		t.Errorf("CONTROL: a channel her rules do not know: %q %v", slot, got)
	}
	if r.k.PickTaken("by_mail", "person", "phone_number") {
		t.Error("CONTROL: a choice of a slot the channel does not use was taken")
	}
}

// The card of a pick (her rules asked it): every screen's view says kind pick, the person's tap is taken by her rules
// and the call goes again with the chosen address; one address is no card (the caller is told it is the one), and
// none is no card either. CONTROLS: a which-one with no pick is kind which; "none of these" calls nothing.
func TestAPickIsTheWhichCardAskedByHerRules(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if !r.k.knows("sending(") {
		t.Skip("the director has no reach member")
	}
	var views []CardView
	r.k.Cfg.OnCard = func(v CardView) { views = append(views, v) }
	r.k.Cfg.OnScreenChoices = func([]metishome.ChoiceCard) {}
	var calls []string
	offer := func(pick *Pick, addrs ...string) Which {
		w := Which{What: "which address for Erin", Tool: "mail_send", Role: "owner", Pick: pick,
			Again: func(a map[string]any) (string, error) { calls = append(calls, a["to"].(string)); return "Sent.", nil }}
		for i, a := range addrs {
			w.Options = append(w.Options, WhichOption{ID: fmt.Sprintf("o%d", i+1), Label: "Erin Cooper", Detail: a, Args: map[string]any{"to": a}})
		}
		return w
	}
	p := &Pick{Channel: "by_mail", Class: "person"}
	if !r.k.OfferWhich(offer(p, "erin@work.example", "erin@home.example")) || p.Outcome != PickAsk || p.Slot != "mail_address" {
		t.Fatalf("several: %+v", p)
	}
	if v := views[len(views)-1]; v.Kind != "pick" || len(v.Options) != 2 {
		t.Fatalf("the view: %+v", v)
	}
	gen := views[len(views)-1].Generation
	if _, err := r.k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: gen, Option: "o2", Speaker: "owner"}); err != nil || len(calls) != 1 || calls[0] != "erin@home.example" {
		t.Fatalf("the tap: %v %v", err, calls)
	}
	one := &Pick{Channel: "by_phone", Class: "person"}
	if r.k.OfferWhich(offer(one, "+10000000001")) || one.Outcome != PickSole || len(calls) != 1 {
		t.Errorf("one: %+v, calls %v", one, calls)
	}
	none := &Pick{Channel: "by_mail", Class: "person"}
	if r.k.OfferWhich(offer(none)) || none.Outcome != PickNone {
		t.Errorf("none: %+v", none)
	}
	if !r.k.OfferWhich(offer(nil, "a@example.org", "b@example.org")) || views[len(views)-1].Kind != "which" {
		t.Fatalf("CONTROL: no pick: %+v", views[len(views)-1])
	}
	q := &Pick{Channel: "by_mail", Class: "person"}
	r.k.OfferWhich(offer(q, "erin@work.example", "erin@home.example"))
	if _, err := r.k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: views[len(views)-1].Generation, Option: WhichNone, Speaker: "owner"}); err != nil || len(calls) != 1 {
		t.Errorf("CONTROL: none of these: %v %v", err, calls)
	}
}
