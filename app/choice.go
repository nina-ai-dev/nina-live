package app

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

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
			if v.Counts[atom] == 0 || !strings.HasPrefix(atom, "offered(") || !strings.HasSuffix(atom, ")") {
				continue
			}
			args := strings.TrimSuffix(strings.TrimPrefix(atom, "offered("), ")")
			x := strings.Split(args, ",")
			if len(x) != 4 {
				continue
			}
			scope := x[2] + "=" + x[3]
			o := groups[scope]
			o.ID, o.Addressees = scope, addressees
			o.Premises = append(o.Premises, v.Member+":"+atom)
			o.Options = append(o.Options, metishome.ChoiceOption{
				ID: x[0] + "," + x[1], Meaning: strings.ReplaceAll(x[0]+" "+x[1], "_", " "),
				Reading: "chosen(" + args + ")",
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
		"option":     map[string]any{"type": "string", "description": "exact ID of the option the person meant"},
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

func publishChoices(v core.Voice, g *dialoguegate.Gate, live bool) func([]metishome.ChoiceCard) {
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
				_ = v.Note("info", dialoguegate.ChoiceMarker(c)+" Ask the person which of these options they want. "+
					"Speak each option using these words: "+strings.Join(labels, " or ")+". Keep the card marker silent. "+
					"Wait for their own words, and quote the answer when calling choose.")
			}
		}
		shown = next
	}
}
