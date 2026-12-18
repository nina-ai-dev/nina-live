package core

// Her choice cards as a person sees them (choice-cards s-eeceac6b, step 1 design): every open card of the one card
// system (a held call's question, a plan's ways, a tool's which-one, her director's remedy choices) projected once,
// host-side, into a view every renderer draws (her chat's card on every screen; a numbered list on a direct chat):
// the question and the options in plain words, an address or a name in full, no ids, no atoms. A view is sent on
// every change: opened, and closed with why (answered, by whom and how; lapsed; replaced by a newer one; withdrawn
// when its premise went), so a screen keeps a closed card in the conversation with its state in words. An open view
// is sent again every screenAgain for a screen opened since. Renderers never parse premises or meanings.

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
)

// CardView is one card as every screen and channel shows it.
type CardView struct {
	Card       string       `json:"card"`
	Generation string       `json:"generation"`
	Kind       string       `json:"kind"` // confirm | ways | which | remedy
	Question   string       `json:"question"`
	Options    []CardOption `json:"options"`
	None       string       `json:"none,omitempty"` // the option that closes it with none chosen, in words ("" none)
	To         []string     `json:"to,omitempty"`   // whom it asks (roles)
	Opened     float64      `json:"opened"`
	Until      float64      `json:"until,omitempty"`
	State      string       `json:"state"`            // open | answered | lapsed | replaced | withdrawn
	Chosen     string       `json:"chosen,omitempty"` // the option answered (its id)
	By         string       `json:"by,omitempty"`     // how: tapped | said | message
}

// CardOption is one option, as read: its words, and a detail on a second line (an address in full).
type CardOption struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// The ways a card was answered (CardView.By).
const (
	ByTap     = "tapped"
	BySaid    = "said"
	ByMessage = "message"
)

// Card states.
const (
	CardOpen      = "open"
	CardAnswered  = "answered"
	CardLapsed    = "lapsed"
	CardReplaced  = "replaced"
	CardWithdrawn = "withdrawn"
)

// confirmLabels: a held call's options in words a person reads (display only: never matched against words).
var confirmLabels = map[string]string{ConfirmYes: "Yes, this once", ConfirmNo: "No", ConfirmAlways: "Always for this"}

type closing struct{ state, chosen, by string }

type cardViews struct {
	mu     sync.Mutex
	open   map[string]CardView // by card and generation
	shut   map[string]closing  // why a card closes, marked before it does
	sentAt float64
}

func viewKey(card, generation string) string { return card + "\x00" + generation }

// markCard: why the card of this generation is closing (answered: its option and how; lapsed; replaced). Marked
// before its owner closes it; told when it is seen gone. A mark that closes nothing (an answer refused) is left to
// the next one.
func (k *Core) markCard(card, generation, state, chosen, by string) {
	k.views.mu.Lock()
	defer k.views.mu.Unlock()
	if k.views.shut == nil {
		k.views.shut = map[string]closing{}
	}
	k.views.shut[viewKey(card, generation)] = closing{state, chosen, by}
}

// unmarkCard: an answer marked and then refused (the card is still open).
func (k *Core) unmarkCard(card, generation string) {
	k.views.mu.Lock()
	defer k.views.mu.Unlock()
	delete(k.views.shut, viewKey(card, generation))
}

// openViews: every card open now, as read.
func (k *Core) openViews() []CardView {
	var out []CardView
	k.confirm.mu.Lock()
	for _, a := range k.confirm.open {
		v := CardView{Card: ConfirmCard + a.ID, Generation: a.ID, Kind: "confirm", Question: sentence("may I " + a.What),
			Opened: a.at, Until: a.at + confirmOpen}
		for _, id := range []string{ConfirmYes, ConfirmNo, ConfirmAlways} {
			v.Options = append(v.Options, CardOption{ID: id, Label: confirmLabels[id]})
		}
		out = append(out, v)
	}
	k.confirm.mu.Unlock()
	for _, c := range k.wayCards() {
		k.ways.mu.Lock()
		until := k.ways.until
		k.ways.mu.Unlock()
		v := CardView{Card: c.ID, Generation: c.Generation, Kind: "ways", Question: "Which way?", To: c.Addressees,
			Opened: until - waysOpen, Until: until}
		for _, o := range c.Options {
			v.Options = append(v.Options, CardOption{ID: o.ID, Label: o.Meaning})
		}
		out = append(out, v)
	}
	for _, c := range k.whichCards() {
		k.which.mu.Lock()
		w, until := k.which.w, k.which.until
		k.which.mu.Unlock()
		v := CardView{Card: c.ID, Generation: c.Generation, Kind: "which", Question: sentence(w.What), None: "None of these",
			To: c.Addressees, Opened: until - whichOpen, Until: until}
		for _, o := range w.Options {
			v.Options = append(v.Options, CardOption{ID: o.ID, Label: o.Label, Detail: o.Detail})
		}
		out = append(out, v)
	}
	if k.Home != nil {
		for _, c := range k.Home.ChoiceCards() {
			v := CardView{Card: c.ID, Generation: c.Generation, Kind: "remedy", Question: "Which one?", To: c.Addressees}
			for _, o := range c.Options {
				v.Options = append(v.Options, CardOption{ID: o.ID, Label: capital(o.Meaning)})
			}
			out = append(out, v)
		}
	}
	return out
}

// sentence: words as a question's sentence: its first letter capital, a question mark at its end.
func sentence(s string) string {
	s = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), "?."))
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "?"
}

// capital: words with their first letter capital.
func capital(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// publishViews: the views that changed since last sent, each told (OnCard): a card opened; a card gone, with why
// (its mark; withdrawn without one). The open ones again every screenAgain.
func (k *Core) publishViews() {
	if k.Cfg.OnCard == nil {
		return
	}
	now := k.Cfg.Now()
	cur := k.openViews()
	var send, shut []CardView
	k.views.mu.Lock()
	if k.views.open == nil {
		k.views.open = map[string]CardView{}
	}
	again := now-k.views.sentAt >= screenAgain
	seen := map[string]bool{}
	for _, v := range cur {
		key := viewKey(v.Card, v.Generation)
		seen[key] = true
		was, had := k.views.open[key]
		if had && v.Opened == 0 {
			v.Opened = was.Opened
		} else if v.Opened == 0 {
			v.Opened = now
		}
		v.State = CardOpen
		if !had || !sameView(was, v) || again {
			send = append(send, v)
		}
		k.views.open[key] = v
	}
	for key, v := range k.views.open {
		if seen[key] {
			continue
		}
		delete(k.views.open, key)
		c, ok := k.views.shut[key]
		delete(k.views.shut, key)
		if !ok {
			c = closing{state: CardWithdrawn}
		}
		v.State, v.Chosen, v.By = c.state, c.chosen, c.by
		shut = append(shut, v)
	}
	if again && len(cur) > 0 {
		k.views.sentAt = now
	}
	k.views.mu.Unlock()
	asked := func(a, b CardView) int { // in the order asked: a screen draws them so
		switch {
		case a.Opened < b.Opened:
			return -1
		case a.Opened > b.Opened:
			return 1
		}
		return strings.Compare(a.Generation, b.Generation)
	}
	slices.SortStableFunc(shut, asked)
	slices.SortStableFunc(send, asked)
	for _, v := range append(shut, send...) { // the closed first: a newer card is told after the one it replaces
		k.Cfg.OnCard(v)
	}
}

func sameView(a, b CardView) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// CardAnswer: a tap on one of her screens answers a card (a person in the room: ViaRoom; a touch on a shared screen is
// any present person's). No words are read: the card, its generation and the option are what was touched. The card
// must be open in that generation and the option one of its own; the person here answers in their role, and a card
// that names whom it asks takes only them. → what she is to say of it ("" nothing), or why it was not taken.
func (k *Core) CardAnswer(card, generation, option string) (string, error) {
	var v *CardView
	for _, o := range k.openViews() {
		if o.Card == card && o.Generation == generation {
			v = &o
		}
	}
	if v == nil {
		return "", errNotOpen
	}
	if !slices.ContainsFunc(v.Options, func(o CardOption) bool { return o.ID == option }) && (v.None == "" || option != WhichNone) {
		return "", errNotAnOption
	}
	role := k.AsksAs()
	if len(v.To) > 0 && !slices.Contains(v.To, role) {
		return "", errNotAsked
	}
	k.markCard(card, generation, CardAnswered, option, ByTap)
	var said string
	var err error
	switch v.Kind {
	case "confirm":
		err = k.ConfirmTap(card, option)
	case "ways":
		said, err = k.TakeWay(metishome.ChoiceAnswer{Card: card, Generation: generation, Option: option, Speaker: role})
	case "which":
		said, err = k.TakeWhich(metishome.ChoiceAnswer{Card: card, Generation: generation, Option: option, Speaker: role})
	default:
		err = k.Home.Choose(metishome.ChoiceAnswer{Card: card, Generation: generation, Option: option, Speaker: role})
	}
	if err != nil {
		k.unmarkCard(card, generation)
		return "", err
	}
	k.publishViews()
	return said, nil
}

// AnswerSaid: an answer by words (her model's choose, judged by the dialogue gate) taken by take: how it was answered
// is marked for its view (by: BySaid, or ByMessage on a channel), and unmarked when take refuses it.
func (k *Core) AnswerSaid(a metishome.ChoiceAnswer, by string, take func() (string, error)) (string, error) {
	k.markCard(a.Card, a.Generation, CardAnswered, a.Option, by)
	said, err := take()
	if err != nil {
		k.unmarkCard(a.Card, a.Generation)
		return said, err
	}
	k.publishViews()
	return said, nil
}

// markUnlessMarked: markCard, where no answer is marked yet (a tap marked first keeps its own).
func (k *Core) markUnlessMarked(card, generation, state, chosen, by string) {
	k.views.mu.Lock()
	_, had := k.views.shut[viewKey(card, generation)]
	k.views.mu.Unlock()
	if !had {
		k.markCard(card, generation, state, chosen, by)
	}
}

var (
	errNotOpen     = cardErr("that question is no longer asked")
	errNotAnOption = cardErr("not one of the options")
	errNotAsked    = cardErr("that question asks someone else")
)

type cardErr string

func (e cardErr) Error() string { return string(e) }
