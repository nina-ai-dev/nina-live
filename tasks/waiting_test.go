package tasks

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
)

// A task that ends while a call of its waits on the person (a card asked) is told as waiting, in the call's own
// words, and what else its calls did; never its model's answer, which said it done (case 9, the office harness,
// 2026-12-18: "I have drafted that email" while the which-Erin card was open). CONTROL: a call that went through
// leaves its model's answer as it was.
func TestATaskWaitingOnThePersonIsToldAsWaitingNotDone(t *testing.T) {
	for _, waits := range []bool{true, false} {
		const asked = "Not done yet: which Erin? Ask the person which one: Erin Cooper, or Erin Shaw."
		draft := Tool{Name: "mail_draft", Description: "draft a mail", Parameters: map[string]any{"type": "object", "properties": map[string]any{"to": map[string]any{"type": "string"}}},
			Call: func(context.Context, map[string]any) (string, string) {
				if waits {
					return "pending", asked
				}
				return "done", "Drafted to Erin Cooper."
			}}
		look := Tool{Name: "contacts", Description: "look up", Parameters: map[string]any{"type": "object"},
			Call: func(context.Context, map[string]any) (string, string) {
				return "done", "Two found: Erin Cooper, Erin Shaw."
			}}
		name := map[bool]string{true: "faux-waiting", false: "faux-waiting-control"}[waits]
		p := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: name})
		t.Cleanup(p.Unregister)
		p.SetResponses([]providers.FauxResponseStep{
			providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("contacts", map[string]any{})}, ai.StopToolUse)),
			providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("mail_draft", map[string]any{"to": "Erin"})}, ai.StopToolUse)),
			say("I have drafted that email to Erin."),
		})
		var mu sync.Mutex
		var notes []string
		r, err := New(Config{ModelValue: p.GetModel(), KeyFile: keyFile(t), System: "test", MaxTurns: 6, Timeout: 20 * time.Second,
			Tools: []Tool{draft, look}, Note: func(_, text string) { mu.Lock(); notes = append(notes, text); mu.Unlock() }})
		if err != nil {
			t.Fatal(err)
		}
		task := r.Delegate("Draft a mail to Erin.", "important")
		<-task.Done
		mu.Lock()
		got := strings.Join(notes, "\n")
		mu.Unlock()
		if waits && (!strings.Contains(got, asked) || strings.Contains(got, "I have drafted") || !strings.Contains(got, "contacts")) {
			t.Errorf("waiting: %q", got)
		}
		if !waits && got != "I have drafted that email to Erin." {
			t.Errorf("CONTROL, gone through: %q", got)
		}
	}
}
