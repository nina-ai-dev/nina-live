package dialoguegate

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
)

type gateErr string

func (e gateErr) Error() string { return string(e) }

const errNoTick = gateErr("no card here takes ticks")

// ChoiceDone is the go of a card of several: the options ticked are the answer (core.CardDone).
const ChoiceDone = "done"

type choiceBook struct {
	open      map[string]metishome.ChoiceCard
	delivered map[string]string
	pending   []metishome.ChoiceCard
	reply     string // her reply to the note that asks the pending cards, until a renderer says it reached the person
}

// ChoiceMarker goes in the note to correlate playback with the exact generation.
func ChoiceMarker(c metishome.ChoiceCard) string {
	return "[choice " + c.ID + " " + c.Generation + "]"
}

// SetChoiceCards replaces the port's open generations. Its caller owns the floor.
func (g *Gate) SetChoiceCards(cards []metishome.ChoiceCard) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.choices.open = make(map[string]metishome.ChoiceCard, len(cards))
	for _, card := range cards {
		g.choices.open[card.ID] = card
	}
	for id, generation := range g.choices.delivered {
		if g.choices.open[id].Generation != generation {
			delete(g.choices.delivered, id)
		}
	}
	for _, card := range cards { // opened in this turn: its reply may ask it (begin)
		if g.choices.delivered[card.ID] != card.Generation && !slices.ContainsFunc(g.choices.pending, func(c metishome.ChoiceCard) bool {
			return c.ID == card.ID && c.Generation == card.Generation
		}) {
			g.choices.pending = append(g.choices.pending, card)
		}
	}
}

// cardOf: the open card whose generation this is, "" when none or more than one.
func (g *Gate) cardOf(generation string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := ""
	for _, c := range g.choices.open {
		if generation != "" && c.Generation == generation {
			if id != "" {
				return ""
			}
			id = c.ID
		}
	}
	return id
}

func (b *choiceBook) heard() map[string]string { return maps.Clone(b.delivered) }

// begin: a turn's reply may make heard every open card not heard yet (its note's, and any other turn's after it
// opened: her question in the turn the card opened, her asking again; choice-cards retest, 2026-12-18: the note's
// reply was "Kit Ora.", and "Did you mean Kit Ora or Kit Orr?" in the person's own turn never counted). The words
// tie a reply to a card: each option said in it (finish), the card's generation the one open.
func (b *choiceBook) begin(*Turn) {
	b.pending, b.reply = nil, ""
	for _, c := range b.open {
		if b.delivered[c.ID] != c.Generation {
			b.pending = append(b.pending, c)
		}
	}
}

func (b *choiceBook) finish(words string) {
	for _, c := range b.pending {
		if b.open[c.ID].Generation == c.Generation && allOptionsSpoken(c, words) {
			if b.delivered == nil {
				b.delivered = map[string]string{}
			}
			b.delivered[c.ID] = c.Generation
		}
	}
}

// reached: her reply reached the person on the channel they use, as the renderer that showed it says (fsttm-live's
// "delivered" event): her voice played it (the person's voice is on), or a screen drew it in the chat where they typed
// (it is off). One notion, by whichever renderer (the controller, 2026-12-18, choice-cards explore run 1: with her voice
// off, typed chat could never answer a card in words). A reply's cards are heard only when each option was said in it
// and it was delivered; a reply neither played nor drawn leaves them unheard. Only the reply to the note that asked
// them, before the next turn.
func (b *choiceBook) reached(said string) {
	if len(b.pending) == 0 || b.reply == "" || strings.Join(tokens(said), " ") != strings.Join(tokens(b.reply), " ") {
		return
	}
	b.finish(b.reply)
	b.pending, b.reply = nil, ""
}

// answerWords: words that, beside an option's own, only say it is the answer ("yes, Mara L.", "I mean that one").
var answerWords = []string{"yes", "yeah", "yep", "sure", "ok", "okay", "please", "i", "mean", "meant", "that", "this",
	"one", "the", "him", "her", "them", "da"}

// optionNamed: the one option of an open card that the words are made of: every word one of its meaning's or an
// answer word, at least one its meaning's (Pascal, 2026-12-13: "Yes, Mara L." was told her as the person's name).
func (b *choiceBook) optionNamed(words string) (metishome.ChoiceCard, metishome.ChoiceOption, bool) {
	var said []string
	for _, w := range tokens(words) {
		if !slices.Contains(answerWords, w) {
			said = append(said, w)
		}
	}
	if len(said) == 0 {
		return metishome.ChoiceCard{}, metishome.ChoiceOption{}, false
	}
	var card metishome.ChoiceCard
	var option metishome.ChoiceOption
	n := 0
	for _, c := range b.open {
		for _, o := range c.Options {
			meaning := tokens(o.Meaning)
			if !slices.ContainsFunc(said, func(w string) bool { return !slices.Contains(meaning, w) }) {
				card, option = c, o
				n++
			}
		}
	}
	return card, option, n == 1
}

func allOptionsSpoken(c metishome.ChoiceCard, words string) bool {
	speech := " " + strings.Join(tokens(words), " ") + " "
	for _, option := range c.Options {
		phrase := strings.Join(tokens(option.Meaning), " ")
		if phrase == "" || !strings.Contains(speech, " "+phrase+" ") {
			return false
		}
	}
	return len(c.Options) > 0
}

func (b *choiceBook) check(t *Turn, p Proposal) Verdict {
	card, ok := b.open[p.Card]
	if !ok || card.Generation != p.Generation {
		return Verdict{Rejected, "stale"}
	}
	if !slices.ContainsFunc(card.Options, func(o metishome.ChoiceOption) bool { return o.ID == p.Option }) &&
		!(p.Option == ChoiceDone && p.Several && p.Tick == "") {
		return Verdict{Rejected, "stale"}
	}
	if p.Tick != "" && (!p.Several || p.Tick != "tick" && p.Tick != "untick") {
		return Verdict{Rejected, "this card takes one answer"}
	}
	if t.ChoiceHeard[p.Card] != p.Generation {
		return Verdict{Clarify, "not heard"}
	}
	switch t.Role {
	case "owner", "member", "guest":
		if t.Speaker != "" && slices.Contains(card.Addressees, t.Speaker) {
			return Verdict{Committed, ""}
		}
	}
	return Verdict{Clarify, "who is answering"}
}

// choiceRefused: a choose the gate did not take, told plainly (choice-cards explore run 1, defect 4: on a note's turn
// her own choose was refused, and she told the person "I've noted your preference"): the gate's refusal, and that
// nothing was answered, why, and whether the card is still open (answered, card_open, reason), so her words follow it.
//
// A turn spent as the answer to her question (Turn.Spent: her registry took its yes) was answered already, by those
// words: it says so, with what became of it (claudia, Pocket 184, S6: "Yes." after her question removed the entry,
// her choose was refused "nothing was answered", and she said "that choice hasn't been processed").
func (g *Gate) choiceRefused(v Verdict, p Proposal, t *Turn) map[string]any {
	g.mu.Lock()
	c, ok := g.choices.open[p.Card]
	open := ok && c.Generation == p.Generation
	spent, became := t != nil && t.Spent, ""
	g.mu.Unlock()
	if spent {
		became = g.becameOf(t)
	}
	r := refusal(v)
	r["answered"], r["card_open"], r["reason"] = spent, open, v.Reason
	if spent && became != "" {
		r[AnswerField] = became
	}
	return r
}

// ShadowChoose interprets a reply through the dialogue gate, then sends it to
// the runtime's shadow observer. A shadow choice does not consume an offer.
func (g *Gate) ShadowChoose(observe func(metishome.ChoiceAnswer) error) ToolFunc {
	return g.choose(func(a metishome.ChoiceAnswer) (string, error) { return "", observe(a) }, true)
}

// Choose is the port live: the person's answer, judged as in shadow (the card open, its generation the one they
// heard, the option one of its own, an addressee answering), is handed to the runtime, which gives it to the member
// as a reading at the next beat. Her rules then own what follows: the premise checked again, and agency's judgement of
// the way chosen as of any idea of hers. Who answers, where the voice names nobody: the gate's Here (the person here
// and their role, as a spoken yes is taken: core Yes). What submit says is what she is told of the answer taken
// ("": it is her rules' to weigh, the remedy choice).
func (g *Gate) Choose(submit func(metishome.ChoiceAnswer) (string, error)) ToolFunc {
	return g.choose(submit, false)
}

func (g *Gate) choose(hand func(metishome.ChoiceAnswer) (string, error), shadow bool) ToolFunc {
	return func(_ context.Context, args map[string]any) map[string]any {
		t := g.current()
		p := Proposal{Kind: "answer", Tool: "choose", Card: str(args["card"]),
			Generation: str(args["generation"]), Option: str(args["option"]),
			Evidence: str(args["evidence"]), Also: strs(args["also"]), Tick: str(args["tick"])}
		if p.Card == "" { // the live model leaves the card out though it is required (Pascal, 2026-12-13): the
			p.Card = g.cardOf(p.Generation) // generation names it, when one open card has it
		}
		p.Several = g.Several != nil && g.Several(p.Card, p.Generation)
		if t != nil {
			p.Turn = t.ID
			if !shadow && g.Here != nil { // the voice names nobody: the person here answers
				g.mu.Lock()
				if t.Speaker == "" {
					t.Speaker, t.Role = g.Here()
				}
				g.mu.Unlock()
			}
		}
		v := g.Judge(t, p)
		var told string
		g.rec("claim", p.Turn, map[string]any{"by": "voice", "proposal": p, "turn": t})
		if v.Outcome == Committed {
			a := metishome.ChoiceAnswer{Card: p.Card, Generation: p.Generation, Option: p.Option, Speaker: t.Speaker}
			var err error
			if p.Tick != "" && !shadow { // a tick: nothing is answered yet
				if g.Tick == nil {
					err = errNoTick
				} else {
					told, err = g.Tick(a, p.Tick == "tick")
				}
			} else {
				told, err = hand(a)
			}
			if err != nil {
				v = Verdict{Rejected, "stale"}
				if p.Several { // why, for her words: nothing ticked yet, the card gone
					v.Reason = err.Error()
				}
			}
		}
		g.rec("verdict", p.Turn, map[string]any{"tool": "choose", "outcome": v.Outcome, "reason": v.Reason, "enforced": !shadow})
		if v.Outcome != Committed {
			return g.choiceRefused(v, p, t)
		}
		if shadow {
			return map[string]any{"status": "shadow", "gate": v.Outcome, "text": "The answer was recorded for review."}
		}
		if told != "" {
			return map[string]any{"status": "done", "gate": v.Outcome, "text": told}
		}
		return map[string]any{"status": "done", "gate": v.Outcome, "text": "Their answer is taken. Nothing is done yet: your rules weigh " +
			"the way they chose now, and you will be told what comes of it. Say only that you are on it."}
	}
}
