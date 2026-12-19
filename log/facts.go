package log

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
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
	facts, err := savedFacts(tx)
	if err != nil {
		return nil, err
	}
	matches := bestFacts(facts, source, subject)
	if len(matches) != 1 {
		return matches, nil
	}
	if err := unrecall(tx, matches[0]); err != nil {
		return nil, err
	}
	const selected = savedFact + ` AND ` + factText + ` = ?`
	if _, err := tx.Exec(`UPDATE events SET kind = 'forgotten', data = '{}' WHERE `+selected, matches[0]); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return matches, nil
}

// FactsLike: the saved notes ForgetFact would find for these words (one: the note it removes), none removed.
func (l *Log) FactsLike(source, subject string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	facts, err := savedFacts(l.db)
	if err != nil {
		return nil, err
	}
	return bestFacts(facts, source, subject), nil
}

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// savedFacts: the text of every saved note, each once.
func savedFacts(db querier) ([]string, error) {
	rows, err := db.Query(`SELECT DISTINCT ` + factText + ` FROM events WHERE ` + savedFact + ` AND ` + factText + ` <> '' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var facts []string
	for rows.Next() {
		var fact string
		if err := rows.Scan(&fact); err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, rows.Err()
}

// unrecall: a note forgotten leaves recall, and so do the person's words it was kept from (its source, as her
// conversation indexed them): asked again, recall would otherwise still find the note in them (S8, revisor
// 2026-12-18: "forget the spare key", then "where is the spare key?" was answered from the turn that kept it).
func unrecall(tx *sql.Tx, fact string) error {
	const selected = savedFact + ` AND ` + factText + ` = ?`
	if _, err := tx.Exec(`DELETE FROM episodes WHERE kind LIKE 'dialog.%' AND trim(text) IN (SELECT trim(json_extract(data, '$.source')) FROM events WHERE `+selected+`)`, fact); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM episodes WHERE kind = 'memory.fact' AND seq IN (SELECT seq FROM events WHERE `+selected+`)`, fact)
	return err
}

// FactSupported requires at least half the fact's distinct content words in the source.
func FactSupported(fact, source string) bool {
	words := factWords(fact)
	return len(words) > 0 && 2*factOverlap(words, factWords(source)) >= len(words)
}

// FactsAbout: the saved notes that share a content word with a question ("what does Ana like to drink?": "Ana prefers
// tea"), the most shared first, at most five; none when nothing kept touches it (nina-controller, Pocket 191: a question
// about a name never kept was answered "I remember Ana766 prefers tea", from other names' notes).
func (l *Log) FactsAbout(question string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	facts, err := savedFacts(l.db)
	if err != nil {
		return nil, err
	}
	q := factWords(question)
	type scored struct {
		fact string
		n    int
	}
	var hits []scored
	for _, f := range facts {
		if n := factOverlap(factWords(f), q); n > 0 {
			hits = append(hits, scored{f, n})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].n > hits[j].n })
	var out []string
	for i, h := range hits {
		if i == factsAboutMost {
			break
		}
		out = append(out, h.fact)
	}
	return out, nil
}

// namedWords: how many of a note's words the person must say to name it, the rest unsaid.
const namedWords = 2

// factsAboutMost: how many notes FactsAbout gives.
const factsAboutMost = 5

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
		// named: every word of the subject the person said is in the note ("You can forget the spare key now." names
		// "The spare key is under the invented blue pot.", though most of its words are not said: claudia, Pocket 193,
		// F2, refused "I have no saved note like that"); two words at least: one word names too little ("the note that
		// only says preferences" is not "preferences for hiking"), and memory asks which note is meant
		named := len(grounded) >= namedWords && factOverlap(words, grounded) == len(grounded)
		if overlap == 0 || 2*factOverlap(words, grounded) < len(subjectWords) || !named && 2*overlap < len(words) {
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
	if err := unrecall(tx, fact); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE events SET kind = 'forgotten', data = '{}' WHERE `+selected, fact); err != nil {
		return "", err
	}
	return fact, tx.Commit()
}
