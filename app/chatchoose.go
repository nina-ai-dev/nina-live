package app

// A direct chat's answer to her open cards (choice-cards step 2, the controller's review: numbered lists in direct
// chats only, never in groups; a held call's question is never answered by a group). A direct message's task is told
// the cards open now, numbered, as the person is to see them (chat.Hooks.Cards); her model, reading the person's reply
// ("2", "1 3", "the work one"), calls chat_choose with the option ids it means and the person's own words as the
// quote. Her host reads no words: the quote must be found in the message behind the task (its provenance, as the voice
// gate finds a quote in the heard turn), the card open in that generation, the person one it asks. A card of several
// takes the set: exactly those ticked, then its go.

import (
	"context"
	"fmt"
	"strings"

	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/tasks"
	"github.com/nina-ai-dev/nina-live/chat"
)

// cardsHooks: her open cards, for a direct chat's task (nil: none offered there).
type cardsHooks struct {
	open   func() []core.CardView
	answer func(card, generation, option, role, by string) (string, error)
	tick   func(card, generation, option string, on bool, role string) error
}

// chatCards: the cards open now as a direct chat's task is told them: each numbered, its options numbered; "" none
// (a held call's question is not among them: a direct chat answers it as before, core ConfirmFrom).
func chatCards(open []core.CardView) string {
	var b strings.Builder
	n := 0
	for _, v := range open {
		if v.Kind == "confirm" || v.State != core.CardOpen {
			continue
		}
		n++
		fmt.Fprintf(&b, "\nOpen question %d: %s (card %s, generation %s)", n, v.Question, v.Card, v.Generation)
		for i, o := range v.Options {
			line := o.Label
			if o.Detail != "" {
				line += " (" + o.Detail + ")"
			}
			fmt.Fprintf(&b, "\n  %d. %s [option %s]", i+1, line, o.ID)
		}
		if v.None != "" {
			fmt.Fprintf(&b, "\n  or %s [option %s]", v.None, core.WhichNone)
		}
		if v.Multiple {
			b.WriteString("\n  Several may be chosen.")
		}
	}
	if n == 0 {
		return ""
	}
	return "\nQuestions she has open for them:" + b.String() + "\nIf their message answers one, call chat_choose with its " +
		"card, generation and the option ids they meant, quoting their own words; never choose for them. If you ask it, " +
		"write the options numbered, without the ids, and end with: Answer with the number (for one that takes several: Answer with the numbers, e.g. 1 3)."
}

// chatChoose: chat_choose, a direct chat's answer to one of her open cards.
func (p *procs) chatChoose() tasks.Tool {
	return tasks.Tool{Name: "chat_choose", Domain: "chat",
		Description: "Give the answer the person wrote, in this direct chat, to one of her open questions (listed with the " +
			"message): the card, its generation, and the ids of the options they meant (one; or several for a question that " +
			"takes several), with their own words as the quote. Only their own answer: never choose for them.",
		Parameters: map[string]any{"type": "object", "required": []string{"card", "generation", "options", "quote"}, "properties": map[string]any{
			"card":       map[string]any{"type": "string"},
			"generation": map[string]any{"type": "string"},
			"options":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "the option ids they meant"},
			"quote":      map[string]any{"type": "string", "description": "their words that answer it, exactly as written"}}},
		Call: p.chatChooseCall}
}

func (p *procs) chatChooseCall(ctx context.Context, a map[string]any) (string, string) {
	if p.cards == nil {
		return "refused", "No question of hers takes an answer here."
	}
	tr, ok := p.turnOfTask(ctx)
	if !ok || tr.Via != chat.ViaDirect {
		return "refused", "Not taken: only a person's own direct chat answers her questions, never a group."
	}
	card, _ := a["card"].(string)
	gen, _ := a["generation"].(string)
	quote, _ := a["quote"].(string)
	var opts []string
	if l, ok := a["options"].([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				opts = append(opts, strings.TrimSpace(s))
			}
		}
	}
	if !quoted(tr.Words, quote) {
		return "refused", "Not taken: the quote is not in their message. Quote their own words that answer it."
	}
	var v *core.CardView
	for _, o := range p.cards.open() {
		if o.Card == card && o.Generation == gen {
			v = &o
		}
	}
	if v == nil || v.Kind == "confirm" {
		return "refused", "Not taken: that question is no longer open."
	}
	role := "member"
	if tr.Owner {
		role = "owner"
	}
	if len(opts) == 0 || !v.Multiple && len(opts) != 1 {
		return "refused", "Not taken: give the one option they meant."
	}
	if v.Multiple && !(len(opts) == 1 && opts[0] == core.WhichNone) { // the set: exactly those ticked, then the go
		want := map[string]bool{}
		for _, o := range opts {
			want[o] = true
		}
		for _, o := range v.Options {
			if err := p.cards.tick(card, gen, o.ID, want[o.ID], role); err != nil {
				return "refused", "Not taken: " + err.Error() + "."
			}
			delete(want, o.ID)
		}
		if len(want) > 0 {
			return "refused", "Not taken: not one of the options."
		}
		opts = []string{core.CardDone}
	}
	said, err := p.cards.answer(card, gen, opts[0], role, core.ByMessage)
	if err != nil {
		return "refused", "Not taken: " + err.Error() + "."
	}
	if strings.TrimSpace(said) == "" {
		said = "Their answer is taken."
	}
	return "done", said
}

// quoted: the quote is in the message (letters and digits, case and spacing aside): its provenance, not a reading.
func quoted(message, quote string) bool {
	norm := func(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
	q := norm(quote)
	return q != "" && strings.Contains(norm(message), q)
}

// directCards: her open cards as a direct chat's goal lists them ("" none).
func (p *procs) directCards() string {
	if p.cards == nil {
		return ""
	}
	return chatCards(p.cards.open())
}
