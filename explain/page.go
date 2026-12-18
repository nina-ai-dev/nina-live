package explain

// Her Surprises page (the user, 2026-12-19, on the house's card: 68 open since Dec 4, bare "unexpected", one moment
// listed four times, a person's talk about her features as a surprise): what the page shows is made here, the same
// on every screen. One sentence each (what she expected, what happened); the same thing at the same moment once,
// with a count; an entry closes when the person has seen it (a tap: <id>.seen, a file's existence like taken) or
// after a week; and only a surprise about her world: a "heard, believed" the voice gave about nothing of her home
// (no key) is no surprise of the home's.

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PageDays: a surprise older than this is closed (no longer on her page).
const PageDays = 7

// Entry is one line of her Surprises page.
type Entry struct {
	IDs    []string `json:"ids"`    // the surprises folded into it, newest first (a tap closes them all)
	TS     string   `json:"ts"`     // the newest's
	Member string   `json:"member"` // the domain, or conversation, or world
	Words  string   `json:"words"`  // one sentence
	Count  int      `json:"count"`
	Status string   `json:"status"` // open, taken or ruled (the loop's)
}

// Seen closes surprises for her page: the person has seen them.
func (w *Workspace) Seen(ids []string) error {
	for _, id := range ids {
		if id == "" || strings.ContainsAny(id, "/\\") || strings.HasPrefix(id, ".") {
			continue
		}
		p := filepath.Join(w.Dir, "surprises", id)
		if _, err := os.Stat(p + ".json"); err != nil {
			continue
		}
		if err := os.WriteFile(p+".seen", nil, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (w *Workspace) seen(id string) bool {
	_, err := os.Stat(filepath.Join(w.Dir, "surprises", id+".seen"))
	return err == nil
}

// Sentence: a surprise in one sentence, or "" when it is none of her world's.
func Sentence(s Surprise) string {
	r := s.Reading
	str := func(k string) string { v, _ := r[k].(string); return strings.TrimSpace(v) }
	if w := strings.TrimSpace(s.Words); w != "" {
		return w
	}
	if str("kind") == "heard" {
		if str("key") == "" { // about nothing of her home: no surprise of the home's
			return ""
		}
		out := "Told: " + str("heard")
		if b := str("believed"); b != "" {
			out += "; she believed " + b
		}
		return out + "."
	}
	if why := str("why"); why != "" {
		if key := str("key"); key != "" {
			return key + ": " + why + "."
		}
		return why + "."
	}
	return "Her " + s.Member + " rules met something they did not expect (no detail was recorded)."
}

// Page: her Surprises page now: the open, unseen surprises of the last PageDays days, each in a sentence, the same
// sentence of the same member in the same minute once.
func (w *Workspace) Page(now time.Time) []Entry {
	var out []Entry
	at := map[string]int{}
	for _, s := range w.List() { // newest first
		t, err := time.Parse(time.RFC3339, s.TS)
		if err != nil || now.Sub(t) > PageDays*24*time.Hour || w.seen(s.ID) {
			continue
		}
		words := Sentence(s)
		if words == "" {
			continue
		}
		k := s.Member + "\x00" + words + "\x00" + t.UTC().Format("200601021504")
		if i, ok := at[k]; ok {
			out[i].IDs = append(out[i].IDs, s.ID)
			out[i].Count++
			continue
		}
		at[k] = len(out)
		out = append(out, Entry{IDs: []string{s.ID}, TS: s.TS, Member: s.Member, Words: words, Count: 1, Status: s.Status})
	}
	return out
}
