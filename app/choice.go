package app

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"google.golang.org/genai"
)

// remedyChoices projects the offers of the ontology's remedy choice (nina-narratives ontology/remedy/offer.llp).
// The director owns the offer's scope and its withdrawal rules.
func remedyChoices(addressees []string) *metishome.ChoiceHooks {
	return &metishome.ChoiceHooks{Offers: func(v metishome.ChoiceView) []metishome.ChoiceOffer {
		groups := map[string]metishome.ChoiceOffer{}
		for _, atom := range slices.Sorted(maps.Keys(v.Counts)) {
			t, ok := dagent.ParseTerm(atom)
			if v.Counts[atom] == 0 || !ok || t.Pred != "offered" || len(t.Args) != 4 {
				continue
			}
			x := t.Args
			scope := x[2] + "=" + x[3]
			o := groups[scope]
			o.ID, o.Addressees = scope, addressees
			o.Premises = append(o.Premises, v.Member+":"+atom)
			o.Options = append(o.Options, metishome.ChoiceOption{
				ID: x[0] + "," + x[1], Meaning: strings.ReplaceAll(x[0]+" "+x[1], "_", " "),
				Reading: dagent.Term{Pred: "chosen", Args: x}.String(),
			})
			groups[scope] = o
		}
		var offers []metishome.ChoiceOffer
		for _, id := range slices.Sorted(maps.Keys(groups)) {
			offers = append(offers, groups[id])
		}
		return offers
	}}
}

func addChoiceTool(t dialogue.Tools, f dialoguegate.ToolFunc, live bool) dialogue.Tools {
	what := "Record the person's answer to an open choice card for review. Wait for their reply before calling. A shadow result means only that the answer was recorded."
	if live {
		what = "Give the person's answer to an open choice card: the way they chose among the ones you offered. Wait for their own " +
			"reply before calling, and never choose for them. Done means their answer is taken and your rules weigh it now: " +
			"nothing has happened yet."
	}
	properties := map[string]any{
		"card":       map[string]any{"type": "string", "description": "ID of the open card in context"},
		"generation": map[string]any{"type": "string", "description": "generation of the question the person heard"},
		"option":     map[string]any{"type": "string", "description": "exact ID of the option the person meant; on a card of several, \"done\" when they say to go ahead with the ones ticked"},
		"tick":       map[string]any{"type": "string", "enum": []string{"tick", "untick"}, "description": "only on a card of several: tick or untick that option (\"and the third one too\", \"not Erin\"); nothing is answered until done"},
	}
	schema := map[string]any{"type": "object", "properties": properties,
		"required": []string{"card", "generation", "option", "evidence"}}
	t.Decls = append(t.Decls, &genai.Tool{FunctionDeclarations: []*genai.FunctionDeclaration{{
		Name: "choose", Description: what,
		ParametersJsonSchema: withEvidence(schema),
	}}})
	t.Funcs["choose"] = dialogue.ToolFunc(f)
	return t
}

func publishChoices(v core.Voice, g *dialoguegate.Gate, live bool, several func(card, generation string) bool) func([]metishome.ChoiceCard) {
	open := "Open choice cards for review: "
	if live {
		open = "Open choices you have offered the person (answer with choose when they reply): "
	}
	shown := map[string]string{}
	return func(cards []metishome.ChoiceCard) {
		next := make(map[string]string, len(cards))
		for _, c := range cards {
			next[c.ID] = c.Generation
		}
		if maps.Equal(next, shown) {
			return
		}
		g.SetChoiceCards(cards)
		if len(cards) == 0 {
			v.Context("choices", "")
		} else {
			data, _ := json.Marshal(cards)
			v.Context("choices", open+string(data))
		}
		for _, c := range cards {
			if shown[c.ID] != c.Generation {
				var labels []string
				for _, opt := range c.Options {
					labels = append(labels, opt.Meaning)
				}
				ask := " Ask the person which of these options they want. Speak each option using these words: " + strings.Join(labels, " or ")
				if several != nil && several(c.ID, c.Generation) { // a card of several (choice-cards 7b)
					ask = " Several may be chosen: ask the person which of these they want. Speak each option using these words: " +
						strings.Join(labels, ", ") + ". For each they name, call choose with tick (or untick when they take one back); " +
						"when they say to go ahead, call choose with option done"
				}
				// a question to the person, not narration: +ask, so her narration level never holds it (fsttm-live dialog
				// Note.Ask; choice-cards explore run 1: at "important" no card was ever asked aloud)
				_ = v.Note("info+ask", dialoguegate.ChoiceMarker(c)+ask+". Keep the card marker silent. "+
					"Wait for their own words, and quote the answer when calling choose.")
			}
		}
		shown = next
	}
}

// tickedWords: what her model is told of a tick taken: the ones ticked now, and that nothing is done until the go.
func tickedWords(ticked []string) string {
	if len(ticked) == 0 {
		return "Nothing is ticked now. Nothing is done until they say to go ahead (choose with option done)."
	}
	return "Ticked now: " + strings.Join(ticked, ", ") + ". Nothing is done until they say to go ahead (choose with option done)."
}
