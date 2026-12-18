package core

// A pick (choice-cards step 2, design §7; nina-narratives ontology/behavior/pick and behavior/reach): a value only the
// person can choose, asked by her rules. The first is reach's: a word of hers going on a channel to an agent whose
// contact point was not named (a mail to Erin, who has two addresses). Her host gives her rules what LLP cannot count,
// how many points the provider has for it, and goes by what they conclude: several, the card is asked (picking);
// one, it is taken without asking (addressed_point); none, she says so (unreachable_on). The values themselves ride
// beside the atoms, the provider's, never her model's words. Rules that do not know reach decide nothing here: the
// caller goes on as it did (the which card).

import (
	"fmt"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
)

// PickOutcome is what her rules concluded of a pick.
type PickOutcome int

const (
	PickUnknown PickOutcome = iota // her rules do not know it (no reach in her ontology), or concluded nothing of it
	PickAsk                        // several: the person is asked (picking)
	PickSole                       // one: it is the one (addressed_point), no card
	PickNone                       // none: there is nothing to choose from (unreachable_on)
)

// pickCount: the provider's count in pick's terms.
func pickCount(n int) string {
	switch {
	case n <= 0:
		return "no_candidate"
	case n == 1:
		return "one_candidate"
	}
	return "several_candidates"
}

// pickSlot: the slot her rules ask of a word on the channel to a K (reach's ask_point concludes ask_pick(S, K)
// while the world has not counted): "" when they ask none.
func (k *Core) pickSlot(channel, class string) string {
	base := []string{fmt.Sprintf("sending(%s,%s)", channel, class), fmt.Sprintf("unaddressed(%s,%s)", channel, class)}
	out, err := k.considerHeld(k.gate, base...)
	if err != nil {
		return ""
	}
	for _, a := range out {
		t, ok := dagent.ParseTerm(a)
		if ok && t.Pred == "ask_pick" && len(t.Args) == 2 && t.Args[1] == class {
			return t.Args[0]
		}
	}
	return ""
}

// PickPoint: her rules on a word going on channel (reach's: by_mail, by_phone) to an agent of class (person) whose
// contact point was not named, when the provider has n of them. → the slot asked (mail_address) and the outcome.
func (k *Core) PickPoint(channel, class string, n int) (string, PickOutcome) {
	if k.gate == nil || !k.knows("sending(") || !atomName(channel) || !atomName(class) {
		return "", PickUnknown
	}
	slot := k.pickSlot(channel, class)
	if slot == "" {
		return "", PickUnknown
	}
	out, err := k.considerHeld(k.gate, fmt.Sprintf("sending(%s,%s)", channel, class),
		fmt.Sprintf("unaddressed(%s,%s)", channel, class), fmt.Sprintf("candidates(%s,%s,%s)", slot, class, pickCount(n)))
	if err != nil {
		if k.Log != nil {
			k.Log.Diagnostic(k.Cfg.Now(), "core", "pick: her rules on a contact point", err.Error())
		}
		return slot, PickUnknown
	}
	switch {
	case concluded(out, fmt.Sprintf("picking(%s,%s)", slot, class)):
		return slot, PickAsk
	case concluded(out, fmt.Sprintf("addressed_point(%s,%s)", channel, class)):
		return slot, PickSole
	case concluded(out, fmt.Sprintf("unreachable_on(%s,%s)", channel, class)):
		return slot, PickNone
	}
	return slot, PickUnknown
}

// PickTaken: whether her rules take the person's choice on an open pick (pick_taken, then reach's addressed_point):
// the call goes again with the chosen point only then.
func (k *Core) PickTaken(channel, class, slot string) bool {
	if k.gate == nil || !atomName(channel) || !atomName(class) || !atomName(slot) {
		return false
	}
	out, err := k.considerHeld(k.gate, fmt.Sprintf("asked_point(%s,%s)", channel, class),
		fmt.Sprintf("picking(%s,%s)", slot, class), fmt.Sprintf("picked(%s,%s)", slot, class))
	return err == nil && concluded(out, fmt.Sprintf("addressed_point(%s,%s)", channel, class))
}
