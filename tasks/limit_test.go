package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
)

// limitRig: a runner over a faux model answering steps, its tools a lookup (JSON), a hold (done) and a
// refusal, its notes kept
type limitRig struct {
	r     *Runner
	model *providers.FauxProviderRegistration
	mu    sync.Mutex
	notes []string
}

func newLimitRig(t *testing.T, provider string, max int, steps ...providers.FauxResponseStep) *limitRig {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte("faux"), 0o600)
	p := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: provider})
	t.Cleanup(p.Unregister)
	p.SetResponses(steps)
	g := &limitRig{model: p}
	obj := map[string]any{"type": "object"}
	r, err := New(Config{ModelValue: p.GetModel(), KeyFile: key, System: "test", MaxTurns: max, Timeout: 20 * time.Second,
		Note: func(_, text string) { g.mu.Lock(); g.notes = append(g.notes, text); g.mu.Unlock() },
		Tools: []Tool{
			{Name: "lookup", Description: "lookup", Parameters: obj,
				Call: func(context.Context, map[string]any) (string, string) { return "done", `{"journeys":[{"id":"x"}]}` }},
			{Name: "hold", Description: "hold", Parameters: obj,
				Call: func(context.Context, map[string]any) (string, string) {
					return "done", "Held (journey_x): it is read again before its time. You are told if it is disrupted."
				}},
			{Name: "nope", Description: "nope", Parameters: obj,
				Call: func(context.Context, map[string]any) (string, string) { return "refused", "Not done: nobody asked." }},
		}})
	if err != nil {
		t.Fatal(err)
	}
	g.r = r
	return g
}

func (g *limitRig) run(t *testing.T) (*Task, string) {
	t.Helper()
	task := g.r.Delegate("look up the next train and hold it", "important")
	<-task.Done
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.notes) != 1 {
		t.Fatalf("notes %q", g.notes)
	}
	return task, g.notes[0]
}

func call(name string) providers.FauxResponseStep {
	return providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall(name, map[string]any{})}, ai.StopToolUse))
}

func say(text string) providers.FauxResponseStep {
	return providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxText(text)}, ai.StopStop))
}

// 2026-12-10: a task that held a journey on its last turn said "I couldn't finish that task". Stopped at its
// own limit, its note says so and names what its calls did; the closing turn is not asked for
func TestATaskStoppedAtItsLimitSaysWhatItDid(t *testing.T) {
	g := newLimitRig(t, "faux_limit", 4, call("lookup"), call("lookup"), call("nope"), call("hold"), say("Held."))
	task, note := g.run(t)
	if !errors.Is(task.Err, ErrTurnLimit) {
		t.Fatalf("err %v", task.Err)
	}
	for _, want := range []string{"stopped at its limit of 4 turns", "lookup ×2",
		"hold (Held (journey_x): it is read again before its time.)", "1 other call(s) failed or were refused", "Not reached"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note %q lacks %q", note, want)
		}
	}
	if strings.Contains(note, "couldn't finish") || task.Result == "Held." {
		t.Fatalf("note %q result %q", note, task.Result)
	}
	if n := g.model.PendingResponseCount(); n != 1 { // 2026-12-10, CI: an abort raced the next request, "Held." was asked
		t.Fatalf("the closing turn was asked for (%d answers left of 1)", n)
	}
}

// control: stopped at its limit with nothing done, it says nothing of it is done
func TestATaskStoppedAtItsLimitWithNothingDoneSaysSo(t *testing.T) {
	g := newLimitRig(t, "faux_limit_none", 2, call("nope"), call("nope"), say("Done."))
	task, note := g.run(t)
	if !errors.Is(task.Err, ErrTurnLimit) || !strings.Contains(note, "nothing of it is done") || strings.Contains(note, "What it did") {
		t.Fatalf("err %v note %q", task.Err, note)
	}
}

// control: a run whose last turn, at the limit, has no calls ends by itself: its answer is its note
func TestATaskAnsweringOnItsLastTurnIsDone(t *testing.T) {
	// (its answer says only what its call returned: an answer naming a train or a time its calls did not is held,
	// grounded.go)
	g := newLimitRig(t, "faux_limit_last", 2, call("hold"), say("Held: journey_x is read again before its time."))
	task, note := g.run(t)
	if task.Err != nil || note != "Held: journey_x is read again before its time." {
		t.Fatalf("err %v note %q", task.Err, note)
	}
}

// control: a real error still says it failed
func TestATaskThatFailsStillSaysSo(t *testing.T) {
	boom := providers.FauxStatic(providers.FauxAssistantMessage(nil, ai.StopError,
		providers.FauxMessageOptions{ErrorMessage: "invalid request: the schema"}))
	g := newLimitRig(t, "faux_limit_err", 4, call("hold"), boom)
	task, note := g.run(t)
	if task.Err == nil || errors.Is(task.Err, ErrTurnLimit) || note != "I couldn't finish that task." {
		t.Fatalf("err %v note %q", task.Err, note)
	}
}
