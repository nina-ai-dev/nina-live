package dialoguegate

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/metis-lang-dev/metis-agent/go/pkg/metishome"
)

type choiceBook struct {
	open      map[string]metishome.ChoiceCard
	delivered map[string]string
	pending   []metishome.ChoiceCard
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
}

func (b *choiceBook) heard() map[string]string { return maps.Clone(b.delivered) }

func (b *choiceBook) begin(t *Turn) {
	b.pending = nil
	if t.Note {
		for _, c := range b.open {
			if strings.Contains(t.Words, ChoiceMarker(c)) {
				b.pending = append(b.pending, c)
			}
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
	if !slices.ContainsFunc(card.Options, func(o metishome.ChoiceOption) bool { return o.ID == p.Option }) {
		return Verdict{Rejected, "stale"}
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

// ShadowChoose interprets a reply through the dialogue gate, then sends it to
// the runtime's shadow observer. A shadow choice does not consume an offer.
func (g *Gate) ShadowChoose(observe func(metishome.ChoiceAnswer) error) ToolFunc {
	return func(_ context.Context, args map[string]any) map[string]any {
		t := g.current()
		p := Proposal{Kind: "answer", Tool: "choose", Card: str(args["card"]),
			Generation: str(args["generation"]), Option: str(args["option"]),
			Evidence: str(args["evidence"]), Also: strs(args["also"])}
		if t != nil {
			p.Turn = t.ID
		}
		v := g.Judge(t, p)
		g.rec("claim", p.Turn, map[string]any{"by": "voice", "proposal": p, "turn": t})
		if v.Outcome == Committed {
			a := metishome.ChoiceAnswer{Card: p.Card, Generation: p.Generation, Option: p.Option, Speaker: t.Speaker}
			if err := observe(a); err != nil {
				v = Verdict{Rejected, "stale"}
			}
		}
		g.rec("verdict", p.Turn, map[string]any{"tool": "choose", "outcome": v.Outcome, "reason": v.Reason, "enforced": false})
		if v.Outcome != Committed {
			return refusal(v)
		}
		return map[string]any{"status": "shadow", "gate": v.Outcome, "text": "The answer was recorded for review."}
	}
}
