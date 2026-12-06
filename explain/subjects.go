package explain

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Terms describe the subject of a trace search. The remaining words must be
// supported by the same record. An unqualified reference can use the latest act.
const questionWords = " about again ago am an and are as at be been can could did do does done explain for from had has have happened home how i if in is it just last me my narrate of on or please put recently s so than that the there this to up us was were what when where which who why with would you your "

var domainWords = map[string][]string{
	"music":  {"music", "radio", "station", "song", "songs", "playing", "channel", "quiet"},
	"lights": {"light", "lights", "lamp", "lamps", "bright", "dark", "dim"},
	"light":  {"light", "lights", "lamp", "lamps", "bright", "dark", "dim"},
	"scenes": {"scene", "mode", "modes"},
	"timers": {"timer", "timers", "alarm", "alarms"},
}

func searchWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func recordedSubjects(question string, surprises bool) (terms []string, reference bool) {
	words := searchWords(question)
	reference = len(words) == 0
	deictic, past := false, false
	for _, word := range words {
		switch word {
		case "surprise", "surprises", "surprised":
			if surprises {
				reference = true
				continue
			}
		case "why", "happened", "recently", "last", "did", "narrate":
			reference = true
		case "that", "it":
			deictic = true
		case "was", "were":
			past = true
		}
		if !strings.Contains(questionWords, " "+word+" ") {
			terms = append(terms, word)
		}
	}
	return terms, reference || deictic && past
}

func containsSubjects(terms []string, domain, text string) bool {
	tags := make(map[string]bool)
	for _, word := range searchWords(domain + " " + text) {
		tags[word] = true
	}
	for _, word := range domainWords[domain] {
		tags[word] = true
	}
	for _, term := range terms {
		if !tags[term] {
			return false
		}
	}
	return true
}

// AskedSurprise checks for a surprise subject in the records the narrator uses.
func (x *Explainer) AskedSurprise(question string) bool {
	terms, reference := recordedSubjects(question, true)
	if len(terms) == 0 {
		return reference
	}
	if x.WS == nil {
		return false
	}
	for i, surprise := range x.WS.List() {
		if i == 20 {
			break
		}
		reading, _ := json.Marshal(surprise.Reading)
		if containsSubjects(terms, surprise.Member, surprise.Words+" "+string(reading)+" "+surprise.Status+" "+surprise.Verdict) {
			return true
		}
	}
	return false
}
