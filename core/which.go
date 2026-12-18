package core

// Which one (the maintainer, 2026-12-13, nina-live docs/design/card-gestures.md, case A): a tool that finds several
// for what the person said (two Erins in her book, an address close to two contacts) does not pick, and does not say
// a list for the model to read back: it opens a card of them on the choice port her plan's ways use. Every screen
// shows it and the voice asks it; the person touches one, or says which (choose, judged by the dialogue gate). Her
// host then calls the tool again with that option's own arguments, which the tool gave with it: the model cannot
// supply them, and nothing on the card is read back as words. Choosing which is not a yes to the deed: the call made
// again is judged by her rules as the first was. One card at a time: a newer one replaces it; an answer, "none of
// these" or five minutes end it.

import (
	"fmt"
	"maps"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
)

// WhichCard is the id of the card a tool's several are offered on; whichOpen, how long it stays open (seconds);
// WhichNone, the option that closes it with none chosen (a screen's "none of these").
const (
	WhichCard = "which"
	whichOpen = 300.0
	WhichNone = "none"
)

// WhichOption is one of the several: as the person sees and hears it, and the arguments the tool is called again with.
type WhichOption struct {
	ID     string         `json:"id"`
	Label  string         `json:"label"`  // "Erin Cooper"
	Detail string         `json:"detail"` // "erin.cooper@example.org" or "…4567, in Elm Choir"
	Args   map[string]any `json:"-"`      // the call again: the tool's own, never the model's
}

// Which is a tool's several, as her host offers them.
type Which struct {
	What    string        // the question, in words: "which Erin"
	Tool    string        // whose call
	Options []WhichOption // two or more; one is a "did you mean"
	Role    string        // who asked (the card is theirs to answer)
	// Multiple: several may be chosen (choice-cards 7b): ticked, then the go; the call is made again once per option
	// ticked, each judged by her rules as the first was (several recipients, several items).
	Multiple bool
	// Again makes the call again with the chosen option's arguments, in the first call's context (its task, its
	// turn): its answer is what she says.
	Again func(args map[string]any) (string, error)
	// Pick: the several are an agent's contact points for a word going on a channel (a provider's choose answer that
	// says so): whether the card is asked at all is her rules' (core/pick.go), and her host fills in what they
	// concluded.
	Pick *Pick
}

// Pick is a which-one her rules decide (ontology/behavior/reach): the channel and the agent's class, from the
// provider's answer; Slot and Outcome, from her rules, when OfferWhich has asked them.
type Pick struct {
	Channel string // reach's: by_mail, by_phone
	Class   string // the agent's: person
	Slot    string // the point they ask: mail_address, phone_number
	Outcome PickOutcome
}

type which struct {
	mu     sync.Mutex
	n      int
	card   *metishome.ChoiceCard
	w      Which
	until  float64
	ticked map[string]bool // a card of several: its options ticked now (this generation's)
}

// OfferWhich opens the card; false when it cannot be answered here (no screen and no voice to ask, no option).
func (k *Core) OfferWhich(w Which) bool {
	if w.Pick != nil { // her rules first: several, the card; one, taken without asking; none, said (the caller's)
		w.Pick.Slot, w.Pick.Outcome = k.PickPoint(w.Pick.Channel, w.Pick.Class, len(w.Options))
		if w.Pick.Outcome != PickAsk && w.Pick.Outcome != PickUnknown {
			return false
		}
	}
	if (k.Cfg.OnChoiceCards == nil && k.Cfg.OnScreenChoices == nil) || len(w.Options) == 0 || w.Again == nil {
		return false
	}
	var shown []CardOption
	seen := map[string]bool{}
	for _, o := range w.Options {
		if o.ID == "" || o.ID == WhichNone || seen[o.ID] || o.Label == "" {
			return false
		}
		seen[o.ID] = true
		shown = append(shown, CardOption{ID: o.ID, Label: o.Label, Detail: o.Detail})
	}
	opts := choiceOptions(shown) // as she says them (SpokenForms): the label, its detail only where labels repeat
	role := w.Role
	if role == "" {
		role = k.AsksAs()
	}
	k.which.mu.Lock()
	if k.which.card != nil { // a newer which-one replaces the one asked
		k.markCard(k.which.card.ID, k.which.card.Generation, CardReplaced, "", "")
	}
	k.which.n++
	k.which.card = &metishome.ChoiceCard{Member: "which", Generation: fmt.Sprintf("which-%d", k.which.n),
		ChoiceOffer: metishome.ChoiceOffer{ID: WhichCard, Addressees: []string{role}, Options: opts, Premises: []string{w.Tool + ": " + w.What}}}
	k.which.w, k.which.until, k.which.ticked = w, k.Cfg.Now()+whichOpen, map[string]bool{}
	k.which.mu.Unlock()
	k.Log.Append(k.Cfg.Now(), "which", "offered", "", "", map[string]any{"tool": w.Tool, "what": w.What, "options": len(opts), "to": role}, 1)
	k.publishCards()
	return true
}

// whichCards: the card open now (none, or one).
func (k *Core) whichCards() []metishome.ChoiceCard {
	k.which.mu.Lock()
	defer k.which.mu.Unlock()
	if k.which.card == nil {
		return nil
	}
	if k.Cfg.Now() > k.which.until { // nobody answered: no longer asked
		k.markCard(k.which.card.ID, k.which.card.Generation, CardLapsed, "", "")
		k.which.card = nil
		return nil
	}
	c := *k.which.card
	c.Options = append([]metishome.ChoiceOption(nil), c.Options...)
	return []metishome.ChoiceCard{c}
}

// TakeWhich: the person chose one (said, and judged by the gate; or touched): the card closes and the tool is called
// again with that option's arguments. WhichNone closes it with nothing done.
func (k *Core) TakeWhich(a metishome.ChoiceAnswer) (string, error) {
	k.which.mu.Lock()
	p := k.which.w.Pick
	k.which.mu.Unlock()
	// a pick's choice goes on only when her rules take it (outside the lock: they are asked on her home's loop)
	if p != nil && p.Outcome == PickAsk && a.Option != WhichNone && !k.PickTaken(p.Channel, p.Class, p.Slot) {
		return "", fmt.Errorf("her rules did not take that choice")
	}
	k.which.mu.Lock()
	c := k.which.card
	if c == nil || a.Card != WhichCard || a.Generation != c.Generation || k.Cfg.Now() > k.which.until {
		k.which.mu.Unlock()
		return "", fmt.Errorf("that question is no longer asked")
	}
	w := k.which.w
	if w.Multiple && a.Option == CardDone { // the go: the ticked ones, in the card's order
		var set []WhichOption
		for _, o := range w.Options {
			if k.which.ticked[o.ID] {
				set = append(set, o)
			}
		}
		if len(set) == 0 {
			k.which.mu.Unlock()
			return "", errNothingTicked
		}
		k.which.card = nil
		k.which.mu.Unlock()
		k.publishCards()
		return k.whichAgain(w, set, a.Speaker)
	}
	var chosen *WhichOption
	for i, o := range w.Options {
		if o.ID == a.Option {
			chosen = &w.Options[i]
		}
	}
	if chosen == nil && a.Option != WhichNone {
		k.which.mu.Unlock()
		return "", fmt.Errorf("not one of the options")
	}
	k.which.card = nil
	k.which.mu.Unlock()
	k.publishCards()
	if chosen == nil {
		k.Log.Append(k.Cfg.Now(), "which", "none", "", "", map[string]any{"tool": w.Tool, "by": a.Speaker}, 1)
		return "None of them: nothing was done.", nil
	}
	k.Log.Append(k.Cfg.Now(), "which", "chosen", "", "", map[string]any{"tool": w.Tool, "option": chosen.ID, "by": a.Speaker}, 1)
	res, err := w.Again(maps.Clone(chosen.Args))
	if err != nil {
		k.Log.Append(k.Cfg.Now(), "which", "failed", "", "", map[string]any{"tool": w.Tool, "error": err.Error()}, 1)
		return "", err
	}
	return "They chose " + chosen.Label + ". " + res, nil
}

// tickWhich: an option of the open card of several ticked or unticked.
func (k *Core) tickWhich(generation, option string, on bool) error {
	k.which.mu.Lock()
	defer k.which.mu.Unlock()
	c := k.which.card
	if c == nil || c.Generation != generation || k.Cfg.Now() > k.which.until {
		return errNotOpen
	}
	if !k.which.w.Multiple {
		return errNotSeveral
	}
	if on {
		k.which.ticked[option] = true
	} else {
		delete(k.which.ticked, option)
	}
	return nil
}

// whichAgain: the call made again once per option of the set, each judged by her rules as the first; what each
// answered, said in turn. A refusal of one does not stop the rest.
func (k *Core) whichAgain(w Which, set []WhichOption, by string) (string, error) {
	var names, said []string
	ids := []string{}
	for _, o := range set {
		names, ids = append(names, o.Label), append(ids, o.ID)
	}
	k.Log.Append(k.Cfg.Now(), "which", "chosen", "", "", map[string]any{"tool": w.Tool, "options": ids, "by": by}, 1)
	failed := 0
	for _, o := range set {
		res, err := w.Again(maps.Clone(o.Args))
		if err != nil {
			failed++
			k.Log.Append(k.Cfg.Now(), "which", "failed", "", "", map[string]any{"tool": w.Tool, "option": o.ID, "error": err.Error()}, 1)
			said = append(said, o.Label+": "+err.Error())
			continue
		}
		if res = strings.TrimSpace(res); res != "" {
			said = append(said, res)
		}
	}
	if failed == len(set) {
		return "", fmt.Errorf("%s", strings.Join(said, "; "))
	}
	return "They chose " + strings.Join(names, ", ") + ". " + strings.Join(said, " "), nil
}

// WhichTap: an option touched on one of her screens (a person in the room, in the role a spoken answer is taken in):
// what the call made again answered is said through her view port, as a late outcome is.
func (k *Core) WhichTap(generation, option string) error {
	res, err := k.TakeWhich(metishome.ChoiceAnswer{Card: WhichCard, Generation: generation, Option: option, Speaker: k.AsksAs()})
	if err != nil {
		return err
	}
	if k.View != nil && strings.TrimSpace(res) != "" {
		k.View.Say("which", "info", res)
	}
	return nil
}
