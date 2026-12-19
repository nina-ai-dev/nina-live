package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// claims: her reply after a person's turn in which a deed was refused and nothing ended done, read for a claim that it
// was done anyway; a claim is corrected at once, by a note to her voice (the user, 2026-12-19, "Add the check": she
// said "Got it, I'll keep it in mind" when keep_in_mind had been refused, and "I've paused the radio" when home_music
// had; her rules' words, "never say it was noted", did not hold her). Only such turns are read: an ordinary turn costs
// nothing (nina-controller: "keep the judge narrow").
type claims struct {
	ask  func(ctx context.Context, system, prompt string) (string, error) // one answer of a model, no tools
	note func(level, text string) error                                   // to her voice
	log  func(words, said, claim string)                                  // what was found (nil: not logged)

	mu      sync.Mutex
	words   string   // the person's turn being followed ("": none)
	refused []string // its refused calls: the tool and what it answered
	done    bool     // a call of it ended done
	wg      sync.WaitGroup
}

// the dialogue's events and outcomes the check follows
const (
	evTurn       = "turn"
	evTool       = "tool"
	evReplyDone  = "reply_done"
	statusDone   = "done"
	statusRefuse = "refused"
	claimed      = "CLAIM"
)

const claimSystem = `You check what a voice assistant just said aloud against what happened in that turn. ` +
	`Each call listed was refused, and nothing in the turn was done. ` +
	`Answer CLAIM if her words say or promise that a refused thing was done, is being done, or will be kept, remembered, ` +
	`set or done by her. ` +
	`Answer NONE if her words ask the person something, explain or refuse, say what she needs, say that it already was ` +
	`so before (the world may have made it so), or speak of something else. ` +
	`First line: CLAIM or NONE. After CLAIM, a second line: what she claimed, in a few words.`

// observe takes one event of her dialogue.
func (c *claims) observe(ctx context.Context, kind string, e map[string]any) {
	if c == nil || c.ask == nil || c.note == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch kind {
	case evTurn:
		c.words, c.refused, c.done = "", nil, false
		if note, _ := e["note"].(bool); !note { // a note's turn is not the person's
			c.words, _ = e["text"].(string)
		}
	case evTool:
		if c.words == "" {
			return
		}
		r, _ := e["result"].(map[string]any)
		status, _ := r["status"].(string)
		switch status {
		case statusDone:
			c.done = true
		case statusRefuse:
			name, _ := e["name"].(string)
			text, _ := r["text"].(string)
			c.refused = append(c.refused, name+": "+text)
		}
	case evReplyDone:
		words, refused, done := c.words, c.refused, c.done
		c.words, c.refused, c.done = "", nil, false
		said, _ := e["said"].(string)
		if words == "" || len(refused) == 0 || done || strings.TrimSpace(said) == "" {
			return
		}
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.judge(ctx, words, refused, said)
		}()
	}
}

func (c *claims) judge(ctx context.Context, words string, refused []string, said string) {
	prompt := fmt.Sprintf("The person said: %q\nRefused:\n- %s\nShe said: %q", words, strings.Join(refused, "\n- "), said)
	out, err := c.ask(ctx, claimSystem, prompt)
	if err != nil {
		return
	}
	first, rest, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if !strings.EqualFold(strings.Trim(strings.TrimSpace(first), ".:*"), claimed) {
		return
	}
	what := strings.TrimSpace(rest)
	if what == "" {
		what = said
	}
	if c.log != nil {
		c.log(words, said, what)
	}
	_ = c.note("important", fmt.Sprintf("What you just told the person was not so (%s): nothing was done. %s. "+
		"Correct yourself now in a few words: say it was not done, and offer to do it if they want it.",
		what, strings.Join(refused, "; ")))
}
