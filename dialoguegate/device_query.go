package dialoguegate

import (
	"context"
	"regexp"
	"strings"
)

var (
	stateInquiry  = regexp.MustCompile(`^(?:is|are|was|were|has|did|does|what|which|who|when|where|why|(?:do|have) (?:you|i|we|they|any)|how (?:is|are|much|many|long|warm|cold|hot|bright|loud)|check|read|tell me|show me|look up|find out|let me know|(?:can|could|will|would) you (?:please )?(?:check|tell me|show me|read|find out|let me know))\b`)
	changeRequest = regexp.MustCompile(`^(?:(?:can|could|will|would) you )?(?:please )?(?:mind )?(?:start|stop|turn|switch|set|put|boost|enable|disable|play|pause|resume|mute|unmute|dim|brighten|repeat|lower|raise|starting|stopping|turning|switching|setting|putting|playing|dimming)\b`)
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
	words := strings.Join(tokens(source), " ")
	words = strings.TrimPrefix(strings.TrimPrefix(words, "hey nina "), "nina ")
	words = strings.TrimPrefix(words, "please ")
	if stateInquiry.MatchString(words) || strings.ContainsAny(source, "?？؟") && !changeRequest.MatchString(words) {
		return "The person asked for information. Use a read-only query or the current readings to answer."
	}
	return ""
}

// VentilationQuery is the air domain's state read.
func VentilationQuery(tool string, args map[string]any) bool {
	return tool == "home_air" && args["intent"] == "QUERY"
}
