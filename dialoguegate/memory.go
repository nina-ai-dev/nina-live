package dialoguegate

import (
	"context"
	"strings"
)

// MemoryFact returns the person's own words when the turn authorizes this exact write.
// A model-supplied fact is evidence of neither a request nor its subject.
func MemoryFact(ctx context.Context, wakeName, verb, fact string) (string, bool) {
	words := memoryTurn(ctx, wakeName)
	var polite bool
	words, polite = afterMemoryPrefix(words, "can you", "could you", "would you", "poți să", "poti sa")
	if strings.HasSuffix(words, "?") && !polite {
		return "", false
	}
	words, _ = afterMemoryPrefix(words, "please", "te rog să", "te rog sa", "te rog")
	var requested bool
	switch verb {
	case "KEEP":
		subject, explicit := afterMemoryPrefix(words, "remember that", "keep in mind", "note down",
			"ține minte că", "tine minte ca", "reține că")
		if explicit {
			words, requested = subject, true
		} else if !strings.HasSuffix(words, "?") {
			words, requested = afterMemoryPrefix(words, "remember", "ține minte", "tine minte", "reține")
			_, interrogative := afterMemoryPrefix(words, "what", "when", "where", "whether", "who", "how", "why",
				"ce", "când", "cand", "unde", "dacă", "daca", "cum", "cine")
			requested = requested && !interrogative
		}
	case "FORGET":
		words, requested = afterMemoryPrefix(words, "forget the note that only says", "forget the note that says",
			"forget the saved fact", "forget the note", "forget", "uită nota care spune doar", "uită nota", "uită", "uita")
	}
	words = memorySubject(words)
	return words, requested && words != "" && strings.EqualFold(words, memorySubject(fact))
}

// MusicOpinion checks both the subject and polarity of a reported preference.
func MusicOpinion(ctx context.Context, wakeName, station string, liked bool) bool {
	words := memoryTurn(ctx, wakeName)
	if strings.HasSuffix(words, "?") {
		return false
	}
	var stated bool
	if liked {
		words, stated = afterMemoryPrefix(words, "i like", "i love", "i enjoy", "îmi place", "imi place", "ador")
	} else {
		words, stated = afterMemoryPrefix(words, "i don't like", "i do not like", "i dislike", "i hate", "nu îmi place", "nu imi place", "nu-mi place")
	}
	if !stated {
		return false
	}
	subject := memorySubject(words)
	switch strings.ToLower(subject) {
	case "this", "this station", "this music", "this song", "the music playing now", "postul ăsta", "muzica asta":
		return true
	}
	return subject != "" && strings.EqualFold(subject, station)
}

func memoryTurn(ctx context.Context, wakeName string) string {
	words := strings.Join(strings.Fields(strings.ReplaceAll(PersonWords(ctx), "’", "'")), " ")
	if name := strings.Join(strings.Fields(wakeName), " "); name != "" {
		words, _ = afterMemoryPrefix(words, "hey "+name, name)
	}
	words, _ = afterMemoryPrefix(words, "please", "te rog să", "te rog sa", "te rog")
	return words
}

func afterMemoryPrefix(words string, prefixes ...string) (string, bool) {
	for _, prefix := range prefixes {
		if len(words) > len(prefix) && strings.EqualFold(words[:len(prefix)], prefix) &&
			strings.ContainsRune(" ,:", rune(words[len(prefix)])) {
			return strings.TrimLeft(words[len(prefix):], " ,:"), true
		}
	}
	return words, false
}

func memorySubject(words string) string {
	words = strings.TrimSpace(strings.ReplaceAll(words, "’", "'"))
	words = strings.TrimRight(words, ".!?")
	for _, quote := range [][2]string{{`"`, `"`}, {"“", "”"}, {"'", "'"}, {"‘", "'"}} {
		if content, quoted := strings.CutPrefix(words, quote[0]); quoted {
			if content, closed := strings.CutSuffix(content, quote[1]); closed {
				return strings.TrimSpace(content)
			}
		}
	}
	return strings.TrimSpace(words)
}
