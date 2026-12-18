package core

// The join of her planner and the choice port (plan-and-choose step 3, 2026-12-09): a plan with several ways is a
// question for the person, so the ways are one card on the port her remedy choices use, asked in their own words and
// answered through choose, judged by the same gate (the card open, heard in full, an addressee answering). Choosing a
// way does nothing and allows nothing: she is given its steps to take through their own tools, each asked of her
// rules then. One card at a time: a newer plan replaces it, an answer or ten minutes end it. A single way has no
// card: there is nothing to choose, and a step that needs a yes is asked back by its own tool when it is taken.

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/plan"
)

// WaysCard is the id of the card a plan's ways are offered on; waysOpen, how long it stays open (seconds).
const (
	WaysCard = "ways"
	waysOpen = 600.0
)

type ways struct {
	mu    sync.Mutex
	n     int
	card  *metishome.ChoiceCard
	plans []plan.Found
	goal  string
	until float64
	// what her screens were last sent of the cards a touch answers, and when (publishCards: sent on a change, and
	// again every screenAgain while one is open, for a screen opened since; never every beat)
	screen   string
	screenAt float64
}

// screenAgain: how often an open card is sent again to her screens (s), for a screen that opened after it.
const screenAgain = 10.0

// wayLabel: a way as the person hears it, its steps in order ("begin dehumidifying, then end washing").
func wayLabel(p plan.Found) string {
	var steps []string
	for _, s := range p.Steps {
		steps = append(steps, s.Option.String())
	}
	return strings.Join(steps, ", then ")
}

// offerWays opens the card for a plan's ways (two or more), addressed to who asked; false where no card can be
// answered here (no choose tool), or the ways cannot be told apart by their words.
func (k *Core) offerWays(r plan.Result, role string) bool {
	if k.Cfg.OnChoiceCards == nil || len(r.Plans) < 2 || role == "" {
		return false
	}
	seen := map[string]bool{}
	var shown []CardOption
	for i, p := range r.Plans {
		l := wayLabel(p)
		if l == "" || seen[l] {
			return false
		}
		seen[l] = true
		shown = append(shown, CardOption{ID: fmt.Sprintf("way%d", i+1), Label: l})
	}
	opts := choiceOptions(shown)
	k.ways.mu.Lock()
	if k.ways.card != nil { // a newer plan's ways replace the ones asked
		k.markCard(k.ways.card.ID, k.ways.card.Generation, CardReplaced, "", "")
	}
	k.ways.n++
	k.ways.card = &metishome.ChoiceCard{Member: "plan", Generation: fmt.Sprintf("ways-%d", k.ways.n),
		ChoiceOffer: metishome.ChoiceOffer{ID: WaysCard, Addressees: []string{role}, Options: opts, Premises: []string{"plan:" + r.Goal}}}
	k.ways.plans, k.ways.goal, k.ways.until = r.Plans, r.Goal, k.Cfg.Now()+waysOpen
	k.ways.mu.Unlock()
	k.Log.Append(k.Cfg.Now(), "plan", "offered", "", "", map[string]any{"goal": r.Goal, "ways": len(opts), "to": role}, 1)
	k.publishCards()
	return true
}

// wayCards: the card open now (none, or one).
func (k *Core) wayCards() []metishome.ChoiceCard {
	k.ways.mu.Lock()
	defer k.ways.mu.Unlock()
	if k.ways.card == nil {
		return nil
	}
	if k.Cfg.Now() > k.ways.until { // nobody answered: no longer asked
		k.markCard(k.ways.card.ID, k.ways.card.Generation, CardLapsed, "", "")
		k.ways.card, k.ways.plans = nil, nil
		return nil
	}
	c := *k.ways.card
	c.Options = append([]metishome.ChoiceOption(nil), c.Options...)
	return []metishome.ChoiceCard{c}
}

// screenDue: the cards are to be sent to her screens now: they changed since last sent, or one is open and was sent
// screenAgain ago or more.
func (k *Core) screenDue(cards []metishome.ChoiceCard) bool {
	b, _ := json.Marshal(cards)
	now := k.Cfg.Now()
	k.ways.mu.Lock()
	defer k.ways.mu.Unlock()
	if string(b) == k.ways.screen && (len(cards) == 0 || now-k.ways.screenAt < screenAgain) {
		return false
	}
	k.ways.screen, k.ways.screenAt = string(b), now
	return true
}

// publishCards: every open card, her director's, her plan's and a tool's which-one, to whoever shows them (the voice,
// the gate); her plan's and the which-one also to her screens, where a touch answers them.
func (k *Core) publishCards() {
	mine := append(k.wayCards(), k.whichCards()...)
	if k.Cfg.OnScreenChoices != nil && k.screenDue(mine) {
		k.Cfg.OnScreenChoices(mine) // logged and drawn: on a change, not each beat (Pascal, 2026-12-13: once a second)
	}
	k.publishViews()
	if k.Cfg.OnChoiceCards == nil {
		return
	}
	var cards []metishome.ChoiceCard
	if k.Home != nil {
		cards = k.Home.ChoiceCards()
	}
	k.Cfg.OnChoiceCards(append(cards, mine...))
}

// TakeWay: the person chose a way (the gate has judged the answer). The card closes, and its steps are what she is
// told: nothing is done by it.
func (k *Core) TakeWay(a metishome.ChoiceAnswer) (string, error) {
	k.ways.mu.Lock()
	c := k.ways.card
	if c == nil || a.Card != WaysCard || a.Generation != c.Generation || k.Cfg.Now() > k.ways.until {
		k.ways.mu.Unlock()
		return "", fmt.Errorf("the ways are no longer offered")
	}
	var chosen *plan.Found
	for i, o := range c.Options {
		if o.ID == a.Option && i < len(k.ways.plans) {
			chosen = &k.ways.plans[i]
		}
	}
	if chosen == nil {
		k.ways.mu.Unlock()
		return "", fmt.Errorf("no such way")
	}
	goal := k.ways.goal
	k.ways.card, k.ways.plans = nil, nil
	k.ways.mu.Unlock()
	var steps []string
	for i, s := range chosen.Steps {
		steps = append(steps, fmt.Sprintf("%d. %s", i+1, s.Option))
	}
	k.Log.Append(k.Cfg.Now(), "plan", "chosen", "", "", map[string]any{"goal": goal, "way": a.Option, "steps": steps, "by": a.Speaker}, 1)
	k.publishCards()
	text := "They chose this way: " + strings.Join(steps, "; ") + ". Choosing it has done nothing and allows nothing: take " +
		"each step now, in this order, through its own tool, and say what each one's answer is; a step that is refused " +
		"or asked back stays so."
	if h := stepsHow([]plan.Found{*chosen}, k.stepTools()); h != "" {
		text += "\n" + h
	}
	return text, nil
}
