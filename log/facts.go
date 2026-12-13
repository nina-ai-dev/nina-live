package log

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const savedFact = `stream = 'memory' AND kind = 'fact'`
const factText = `trim(json_extract(data, '$.fact'))`

// RememberFact saves the fact and its source and indexes both for recall in one transaction.
func (l *Log) RememberFact(at float64, fact, source string) error {
	data, err := json.Marshal(map[string]string{"fact": fact, "source": source})
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM events WHERE `+savedFact+` AND `+factText+` = ?)`, fact).Scan(&exists); err != nil || exists {
		return err
	}
	ev := Event{Seq: l.last + 1, At: at, Stream: "memory", Kind: "fact", Data: data, V: 1}
	if err := insertEvent(tx, ev); err != nil {
		return err
	}
	if err := indexEpisode(tx, ev, "the person asked me to remember: "+fact+"\nSource: "+source); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.publish(ev)
	return nil
}

// ForgetFact removes a single best matching saved note and its recall entries.
// A tie leaves all notes in place. Empty markers preserve event numbering.
func (l *Log) ForgetFact(source, subject string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, err := l.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT DISTINCT ` + factText + ` FROM events WHERE ` + savedFact + ` AND ` + factText + ` <> '' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	var facts []string
	for rows.Next() {
		var fact string
		if err := rows.Scan(&fact); err != nil {
			rows.Close()
			return nil, err
		}
		facts = append(facts, fact)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	matches := bestFacts(facts, source, subject)
	if len(matches) != 1 {
		return matches, nil
	}
	const selected = savedFact + ` AND ` + factText + ` = ?`
	if _, err := tx.Exec(`DELETE FROM episodes WHERE kind = 'memory.fact' AND seq IN (SELECT seq FROM events WHERE `+selected+`)`, matches[0]); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE events SET kind = 'forgotten', data = '{}' WHERE `+selected, matches[0]); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return matches, nil
}

// FactSupported requires at least half the fact's distinct content words in the source.
func FactSupported(fact, source string) bool {
	words := factWords(fact)
	return len(words) > 0 && 2*factOverlap(words, factWords(source)) >= len(words)
}

func bestFacts(facts []string, source, subject string) []string {
	sourceWords := factWords(source)
	subjectWords := factWords(subject)
	grounded := make(map[string]bool)
	for word := range subjectWords {
		if sourceWords[word] {
			grounded[word] = true
		}
	}
	var best []string
	var bestOverlap, bestSize int
	for _, fact := range facts {
		words := factWords(fact)
		overlap := factOverlap(words, sourceWords)
		if overlap == 0 || 2*overlap < len(words) || 2*factOverlap(words, grounded) < len(subjectWords) {
			continue
		}
		// With the same overlap, prefer the note with fewer unmatched words.
		if overlap > bestOverlap || overlap == bestOverlap && len(words) < bestSize {
			best = best[:0]
			bestOverlap, bestSize = overlap, len(words)
		}
		if overlap == bestOverlap && len(words) == bestSize {
			best = append(best, fact)
		}
	}
	return best
}

func factOverlap(fact, source map[string]bool) int {
	var count int
	for word := range fact {
		if source[word] {
			count++
		}
	}
	return count
}

func factWords(text string) map[string]bool {
	words := make(map[string]bool)
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if utf8.RuneCountInString(word) >= 3 {
			words[word] = true
		}
	}
	return words
}

// Fact: one saved note, as her Keep panel shows it (docs/design/google-panels.md): its event's number, when, its text.
type Fact struct {
	Seq  int64
	At   float64
	Fact string
}

// Facts: her saved notes, newest first; words given, only those holding every one of them (case ignored).
func (l *Log) Facts(words string) ([]Fact, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rows, err := l.db.Query(`SELECT seq, at, ` + factText + ` FROM events WHERE ` + savedFact + ` AND ` + factText + ` <> '' ORDER BY seq DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	want := strings.Fields(strings.ToLower(words))
	var out []Fact
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.Seq, &f.At, &f.Fact); err != nil {
			return nil, err
		}
		low, all := strings.ToLower(f.Fact), true
		for _, w := range want {
			all = all && strings.Contains(low, w)
		}
		if all {
			out = append(out, f)
		}
	}
	return out, rows.Err()
}

// ForgetFactSeq removes exactly the saved note of that event and its recall entries (her Keep panel's remove: the
// person chose it, so no matching); its text, or an error when no saved note has that number.
func (l *Log) ForgetFactSeq(seq int64) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, err := l.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var fact string
	if err := tx.QueryRow(`SELECT `+factText+` FROM events WHERE `+savedFact+` AND seq = ?`, seq).Scan(&fact); err != nil {
		return "", fmt.Errorf("no saved note %d", seq)
	}
	// the same text kept twice is one note (RememberFact keeps it once): every copy goes, as ForgetFact does
	const selected = savedFact + ` AND ` + factText + ` = ?`
	if _, err := tx.Exec(`DELETE FROM episodes WHERE kind = 'memory.fact' AND seq IN (SELECT seq FROM events WHERE `+selected+`)`, fact); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE events SET kind = 'forgotten', data = '{}' WHERE `+selected, fact); err != nil {
		return "", err
	}
	return fact, tx.Commit()
}
