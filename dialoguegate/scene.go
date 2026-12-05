package dialoguegate

import (
	"context"
	"regexp"
	"strings"
)

type personWordsKey struct{}

// WithPersonWords keeps a tool call's original utterance separate from the model's arguments.
func WithPersonWords(ctx context.Context, words string) context.Context {
	return context.WithValue(ctx, personWordsKey{}, words)
}

// These expressions find qualifiers in otherwise unrestricted scene requests. The current
// scene model represents one lighting exception and has no slot for conditions or timing.
var (
	sceneCondition = regexp.MustCompile(`\b(?:if|unless|provided that|only when|as long as|once|until|after|when|dacă|până când|wenn|falls|sofern|à condition que|sauf si|si solo|a menos que)\b`)
	sceneException = regexp.MustCompile(`\b(?:except(?: for)?|apart from|other than|excluding|without|but|don't (?:turn|switch)|sauf|mais|außer|aber|excepto|salvo|pero|în afară de|cu excepția|dar)\b`)
	keepLight      = regexp.MustCompile(`\b(keep|leave)\b.+\b(?:on|lit|bright|alone|untouched|unchanged|as they are|as it is)\b`)
	lightingLead   = regexp.MustCompile(`^(?:(?:please|do not turn off|don't turn off|leave|keep|the|of|for) )+`)
	lightingTail   = regexp.MustCompile(`(?: (?:on|bright|lit|alone|untouched|as it is|as they are|for me|please))+$`)
)

// CheckSceneSweep is enforced for model tool calls in every dialogue-gate mode. Callers pass
// the resolved card name, including for attended calls. Scheduled and replayed actions go
// straight to the domain and do not depend on a conversation turn.
func CheckSceneSweep(ctx context.Context, tool string, args map[string]any) string {
	if tool != "home_scenes" {
		return ""
	}
	switch str(args["intent"]) {
	case "HOME", "MOOD":
		return ""
	case "NIGHT", "AWAY":
	default:
		// The generic act "scene" can be mapped to the first sweep by the intent mapper.
		return "Which scene do you want to apply?"
	}
	source, _ := ctx.Value(personWordsKey{}).(string)
	words := strings.Join(tokens(strings.ReplaceAll(source, "’", "'")), " ")
	if words == "" || strings.HasSuffix(strings.TrimSpace(source), "?") && strings.HasPrefix(words, "should i ") {
		return "Do you want me to apply this scene to the whole home?"
	}
	if sceneCondition.MatchString(words) {
		return "Which scene should I apply once the condition is confirmed?"
	}
	exceptArg, validString := args["except"].(string)
	if args["except"] != nil && !validString {
		return "Which one room or light should I leave as it is when I apply the scene?"
	}
	except := strings.Join(tokens(exceptArg), " ")
	marker := sceneException.FindStringIndex(words)
	if marker == nil {
		if keep := keepLight.FindStringSubmatchIndex(words); keep != nil {
			marker = keep[2:4]
		}
	}
	if marker == nil && except == "" {
		return ""
	}
	if marker != nil && except != "" {
		clause := strings.TrimSpace(words[marker[1]:])
		clause = lightingLead.ReplaceAllString(clause, "")
		clause = lightingTail.ReplaceAllString(clause, "")
		// A room name can stand for its lighting, including a request that it stay bright.
		if clause == except || clause == except+" light" || clause == except+" lights" {
			return ""
		}
	}
	return "Which room or light should I leave as it is when I apply the scene?"
}
