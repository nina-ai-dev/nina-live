package core

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// lateAnswers: the person's requests her voice asked of her rules that the rules had not decided when the call gave
// up ("pending": the turn was cut, or the rules took longer than the call waited; claudia's voice explorer,
// 2026-12-18, case 9: "make a quiet working scene" came back pending in 297 ms, and the person heard nothing). Two
// things follow, for every domain alike:
//   - the call's answer to her voice says it as asked, not done, and not silence (PendingAsked);
//   - the rules' outcome, when it comes, is an answer to the person: said to them past the narration knob (a note
//     marked +ask), never only context, as every other rules result is.
//
// A task's calls are not here: a task follows its own pending calls up (tasks FollowUp).
type lateAnswers struct {
	mu    sync.Mutex
	asked map[string]*lateAsk // the request's id (its proposal) → what is known of it
}

type lateAsk struct {
	words   string // what the person said, the request in their words
	pending bool   // the call answered pending: the outcome is theirs to hear
	told    string // the outcome, when the rules gave it before the call knew it was pending
}

// PendingAsked: what her voice is told of a request her rules have not decided yet.
const PendingAsked = "Asked, not decided yet: the home's rules have not answered. Tell the person you have asked for " +
	"it, and that you will tell them what became of it; do not say it is done, and do not ask for it again."

// lateWords: the outcome of a request answered late, as her voice is told it (say it to the person).
func lateWords(words, status, text string) string {
	asked := "Your earlier request"
	if q := strings.TrimSpace(words); q != "" {
		asked = fmt.Sprintf("Your earlier request (the person said: “%s”)", q)
	}
	return fmt.Sprintf("%s is now answered by the home's rules: %s: %s Tell the person what became of it, in a few "+
		"words, as done only if it is done.", asked, status, strings.TrimSpace(text))
}

// expect: before her voice's call, its id (a proposal of its own when it has none) is noted with the person's words.
// A task's call: none (ctx unchanged, id "").
func (k *Core) lateExpect(ctx context.Context, words string) (context.Context, string) {
	if tasks.TaskOf(ctx) != "" {
		return ctx, ""
	}
	id := metishome.ProposalID(ctx)
	if id == "" {
		ctx, id = metishome.BeginProposal(ctx)
	}
	k.late.mu.Lock()
	defer k.late.mu.Unlock()
	if k.late.asked == nil {
		k.late.asked = map[string]*lateAsk{}
	}
	k.late.asked[id] = &lateAsk{words: words}
	return ctx, id
}

// lateCalled: the call's outcome. Not pending: the voice has it, nothing is owed. Pending: it is said as asked, and its
// outcome is owed to the person (said at once if the rules gave it meanwhile).
func (k *Core) lateCalled(id string, o metishome.Outcome) metishome.Outcome {
	if id == "" {
		return o
	}
	k.late.mu.Lock()
	a := k.late.asked[id]
	if a == nil || !o.Pending() {
		delete(k.late.asked, id)
		k.late.mu.Unlock()
		return o
	}
	a.pending = true
	told := a.told
	if told != "" {
		delete(k.late.asked, id)
	}
	k.late.mu.Unlock()
	if told != "" {
		k.View.Say("home", lateLevel, told)
	}
	o.Text = PendingAsked
	return o
}

// lateLevel: an outcome owed to the person is a question's kind of note: past the narration knob (fsttm-live +ask).
const lateLevel = "important+ask"

// lateReasoning: a rules result for a request noted by lateExpect. Its call still waiting: kept, in case the call
// answers pending. Its call answered pending: said to the person. True when it was the person's.
func (k *Core) lateReasoning(r metishome.Reasoning) bool {
	id := r.Request()
	if id == "" || !r.Final() {
		return false
	}
	k.late.mu.Lock()
	a := k.late.asked[id]
	if a == nil {
		k.late.mu.Unlock()
		return false
	}
	said := lateWords(a.words, r.Status, r.Text)
	if !a.pending {
		a.told = said // the call may yet answer pending (it gave up as this came)
		k.late.mu.Unlock()
		return false
	}
	delete(k.late.asked, id)
	k.late.mu.Unlock()
	k.View.Say(r.Domain, lateLevel, said)
	return true
}
