package explain

import (
	"slices"
	"strings"
	"unicode"
)

var domainWords = map[string][]string{
	"music":  {"music", "radio", "station", "song", "songs", "playing", "channel", "quiet"},
	"lights": {"light", "lights", "lamp", "lamps", "bright", "dark", "dim", "lumina", "lumină", "lumini"},
	// her member for the home's devices, the lights' since HOME-MODEL.md §10 step 7 ("lights" stays for older logs)
	"devices": {"light", "lights", "lamp", "lamps", "bright", "dark", "dim", "lumina", "lumină", "lumini", "device", "devices"},
	"light":   {"light", "lights", "lamp", "lamps", "bright", "dark", "dim", "lumina", "lumină", "lumini"},
	"scenes":  {"scene", "mode", "modes", "night", "away"},
	"timers":  {"timer", "timers", "alarm", "alarms"},
}

func searchWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// bareReference is used only when no subject matched. It preserves short
// references to something just done, such as "why?" and "what was that about?".
func bareReference(words []string) bool {
	if len(words) >= 2 && slices.Equal(words[len(words)-2:], []string{"just", "now"}) {
		words = words[:len(words)-2]
	}
	return len(words) == 0 || len(words) == 1 && (words[0] == "why" || words[0] == "narrate") ||
		len(words) <= 5 && (slices.Contains(words, "that") || slices.Contains(words, "happened"))
}

func subjectScore(words []string, domain string, values []string) int {
	subjects := make(map[string]bool)
	if domain != "home" {
		for _, word := range searchWords(domain) {
			subjects[word] = true
		}
	}
	for _, word := range domainWords[domain] {
		subjects[word] = true
	}
	for _, value := range values {
		for _, word := range searchWords(value) {
			switch word {
			case "a", "an", "the", "of", "and", "in":
			default:
				subjects[word] = true
			}
		}
	}
	score := 0
	for _, word := range words {
		if subjects[word] {
			score++
			delete(subjects, word)
		}
	}
	return score
}

func callSubjectValues(args any) []string {
	slots, _ := args.(map[string]any)
	var values []string
	for key, value := range slots {
		switch key {
		case "intent", "evidence", "also", "words", "note", "text", "goal":
			continue
		}
		if value, ok := value.(string); ok {
			values = append(values, value)
		}
	}
	return values
}

func ruleSubjectValues(rule string) []string {
	_, bindings, _ := strings.Cut(strings.TrimSuffix(rule, "]"), "[")
	var values []string
	for _, binding := range strings.Split(bindings, ",") {
		if _, value, ok := strings.Cut(binding, "="); ok {
			values = append(values, value)
		}
	}
	return values
}

// NamedSubject reports whether the question matched this act's subjects.
func (l Line) NamedSubject(question string) bool {
	return subjectScore(searchWords(question), l.Domain, l.subjects) > 0
}

// AskedSurprise checks for a surprise subject in the records the narrator uses.
func (x *Explainer) AskedSurprise(question string) bool {
	words := searchWords(question)
	if bareReference(words) || len(words) <= 4 && slices.ContainsFunc(words, func(word string) bool {
		return word == "surprise" || word == "surprises" || word == "surprised"
	}) {
		return true
	}
	if x.WS == nil {
		return false
	}
	for i, surprise := range x.WS.List() {
		if i == 20 {
			break
		}
		if subjectScore(words, surprise.Member, callSubjectValues(surprise.Reading)) > 0 {
			return true
		}
	}
	return false
}
