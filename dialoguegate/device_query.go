package dialoguegate

import (
	"context"
	"regexp"
	"strings"
)

const (
	changeVerb  = `(?:start(?:ing)?|stop(?:ping)?|turn(?:ing)?|switch(?:ing)?|set(?:ting)?|put(?:ting)?|boost(?:ing)?|enabl(?:e|ing)|disabl(?:e|ing)|play(?:ing)?|paus(?:e|ing)|resum(?:e|ing)|(?:un)?mut(?:e|ing)|dim(?:ming)?|brighten(?:ing)?|repeat(?:ing)?|lower(?:ing)?|rais(?:e|ing)|leav(?:e|ing)|keep(?:ing)?|do (?:the usual|it again))\b`
	namedDevice = `(?:[\p{L}\p{N}'-]+ ){0,5}(?:lights?|lamps?|fans?|ventilation|vents?|recuperators?|heaters?|music|radio|tv|television|glow)`
)

var (
	clauseBoundary = regexp.MustCompile(`[.,;!?？؟]|(?i:\b(?:and|but)\b)`)
	quotation      = regexp.MustCompile(`"[^"]*"|“[^”]*”`)
	hypothetical   = regexp.MustCompile(`^(?:if|suppose|imagine|hypothetically)\b`)
	stateInquiry   = regexp.MustCompile(`^(?:am|is|are|was|were|has|did|does|can|could|will|would|should|may|might|what|which|who|when|where|why|how|(?:do|have) (?:you|i|we|they|any)|check|read|tell me|show me|look up|find out|let me know)\b`)
	changeRequest  = regexp.MustCompile(`^(?:(?:can|could|will|would) you |do you mind |is it possible to |why don't you )?(?:please )?(?:mind )?` + changeVerb)
	requestedPower = regexp.MustCompile(`^(?:can|could|may) (?:i|we) (?:please )?(?:have|get) ` + namedDevice + ` (?:on|off|running|stopped)(?: please)?$`)
	devicePower    = regexp.MustCompile(`^` + namedDevice + ` (?:on|off)(?: please)?$`)
)

// CheckDeviceActuation requires an actuation proposal to agree with the whole turn's
// speech act. A model's quoted evidence cannot turn a request to read into a request to act.
func CheckDeviceActuation(ctx context.Context, tool string, args map[string]any) string {
	switch tool {
	case "home_air", "home_lights", "home_media", "home_glow", "home_scenes", "home_music", "home_habits":
	default:
		return ""
	}
	if VentilationQuery(tool, args) {
		return ""
	}
	source, _ := ctx.Value(personWordsKey{}).(string)
	if asksForInformation(source) {
		return "The person asked for information. Use a read-only query or the current readings to answer."
	}
	return ""
}

func asksForInformation(source string) bool {
	asked := strings.ContainsAny(source, "?？؟")
	source = quotation.ReplaceAllString(strings.ReplaceAll(source, "’", "'"), " ")
	conditional := false
	start := 0
	for _, boundary := range append(clauseBoundary.FindAllStringIndex(source, -1), []int{len(source), len(source)}) {
		clause := strings.Join(tokens(source[start:boundary[0]]), " ")
		clause = strings.TrimPrefix(strings.TrimPrefix(clause, "hey nina "), "nina ")
		clause = strings.TrimPrefix(clause, "please ")

		// In "if I asked you to, would you turn it off?" the second clause
		// still belongs to the hypothetical. An independent sentence or "but" ends it.
		conditional = conditional || hypothetical.MatchString(clause)
		inquiry := stateInquiry.MatchString(clause)
		if !conditional && (changeRequest.MatchString(clause) || requestedPower.MatchString(clause) || (!inquiry && devicePower.MatchString(clause))) {
			return false
		}
		asked = asked || conditional || inquiry
		separator := source[boundary[0]:boundary[1]]
		if strings.ContainsAny(separator, ".;!?？؟") || strings.EqualFold(separator, "but") {
			conditional = false
		}
		start = boundary[1]
	}
	return asked
}

// VentilationQuery is the air domain's state read.
func VentilationQuery(tool string, args map[string]any) bool {
	return tool == "home_air" && args["intent"] == "QUERY"
}
