package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/nina-ai-dev/nina-live/agenda"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// keptNotNamed: a kept thing is done, put off or asked again only on the person's words that name it, or right after
// she brought it up ("you can drop it"). The office harness, 2026-12-19: "Nina, good morning." was read as DONE "call
// the invented plumber", and the reminder was gone. "": it may go (the person's words not known, or nothing kept so).
func (k *Core) keptNotNamed(ctx context.Context, words string) string {
	said := dialoguegate.PersonWords(ctx)
	if strings.TrimSpace(said) == "" {
		return ""
	}
	var items []string
	for _, ws := range k.Cognition.Kept() {
		items = append(items, ws)
	}
	sort.Strings(items)
	kept := agenda.Match(items, words)
	if kept == "" || namesKept(said, kept) || namesKept(k.herLastReply(ctx), kept) {
		return ""
	}
	return fmt.Sprintf("Not changed: the person's words did not name %q, and you did not just bring it up; it is still "+
		"kept. If they meant it, ask them which one.", kept)
}

// namesKept: whether words say one of a kept thing's own words (of four letters or more: "the", "to" name nothing).
func namesKept(words, kept string) bool {
	split := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	said := split(words)
	for _, w := range split(kept) {
		if len([]rune(w)) >= 4 && slices.Contains(said, w) {
			return true
		}
	}
	return false
}

// herLastReply: what she said last, in her words ("": nothing in the recent log).
func (k *Core) herLastReply(ctx context.Context) string {
	said := ""
	_ = k.Log.Read(ctx, max(0, k.Log.Last()-400), func(e nlog.Event) error {
		if e.Kind == "reply_done" {
			var d struct {
				Said string `json:"said"`
			}
			if json.Unmarshal(e.Data, &d) == nil && d.Said != "" {
				said = d.Said
			}
		}
		return nil
	}, "dialog")
	return said
}
