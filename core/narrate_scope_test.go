package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/explain"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

func TestNarrationRequiresARecordedSubject(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	for i, row := range []struct{ domain, intent, slot, value string }{
		{"lights", "OFF", "device", "the kitchen lamp"},
		{"music", "PLAY", "genre", "jazz"},
		{"lights", "OFF", "device", "desk lamp"},
	} {
		if _, err := L.Append(100+10*float64(i), "dialog", "tool", "", "", map[string]any{
			"name": "home_" + row.domain, "args": map[string]any{"intent": row.intent, row.slot: row.value},
			"result": map[string]any{"status": "done"},
		}, 1); err != nil {
			t.Fatal(err)
		}
	}
	workspace := &explain.Workspace{Dir: root}
	if _, err := workspace.Drop("lights", map[string]any{"kind": "missing reading"}, "The light did not answer.", time.Unix(125, 0)); err != nil {
		t.Fatal(err)
	}
	var prompts []string
	k := &Core{Explain: &explain.Explainer{Log: L, WS: workspace, Now: func() float64 { return 150 },
		Ask: func(_ context.Context, _, prompt string) (string, error) {
			prompts = append(prompts, prompt)
			if strings.Contains(prompt, "front door") {
				return "Away locks the doors and sets the thermostat.", nil
			}
			return "That follows the recorded action.", nil
		}}}
	tool := k.ExplainTool()
	ctx := context.Background()
	const compare = "What is the difference between night mode and away mode in this home?"
	for _, trial := range []struct{ intent, focus, words string }{
		{"NARRATE", "last", compare},
		{"NARRATE", "recent", compare},
		{"NARRATE", "last", "Does this home lock the front door?"},
		{"NARRATE", "recent", "Does the home set the thermostat at night?"},
		{"SURPRISES", "recent", "Does this home lock the front door?"},
	} {
		source := dialoguegate.WithPersonWords(ctx, trial.words)
		status, answer := tool.Call(source, map[string]any{"intent": trial.intent, "focus": trial.focus, "question": "Why did you do that?"})
		if status != "refused" || !strings.Contains(answer, "nothing in my record") {
			t.Errorf("unsupported question %q through %s: %s %q", trial.words, trial.intent, status, answer)
		}
	}
	if len(prompts) != 0 {
		t.Fatalf("capability questions reached the narrator %d times", len(prompts))
	}
	if _, err := L.Append(140, "reasoning", "result", "scenes", "", map[string]string{
		"rule": "scene_set[S=night]", "text": "I switch the home to its night mode.", "status": "done",
	}, 1); err != nil {
		t.Fatal(err)
	}
	status, answer := tool.Call(dialoguegate.WithPersonWords(ctx, compare), map[string]any{"intent": "NARRATE", "focus": "recent"})
	if status != "done" || len(prompts) != 1 || !strings.Contains(prompts[0], "I switch the home to its night mode.") ||
		strings.Contains(prompts[0], "kitchen lamp") || strings.Contains(prompts[0], "jazz") || strings.Contains(prompts[0], "desk lamp") {
		t.Fatalf("the scene question did not stick to its recorded act: %s %q, %v", status, answer, prompts)
	}
	for _, trial := range []struct{ question, record string }{
		{"why did you turn off the kitchen lamp?", "kitchen lamp"},
		{"why did the music start?", "jazz"},
		{"why is it so dark in here?", "desk lamp"},
		{"why did you do that just now?", "I switch the home to its night mode."},
		{"why did you set night mode?", "I switch the home to its night mode."},
		{"de ce ai stins lumina?", "desk lamp"},
		{"what happened recently?", "I switch the home to its night mode."},
		{"what was that about?", "I switch the home to its night mode."},
		{"why's the radio on?", "jazz"},
		{"Hey Nina, why is it so dark?", "desk lamp"},
	} {
		before := len(prompts)
		source := dialoguegate.WithPersonWords(ctx, trial.question)
		status, answer := tool.Call(source, map[string]any{"intent": "NARRATE", "focus": "last", "question": "Why did you do that?"})
		if status != "done" || answer != "That follows the recorded action." || len(prompts) != before+1 || !strings.Contains(prompts[before], trial.record) {
			t.Errorf("recorded trace control %q: %s %q", trial.question, status, answer)
		}
	}
	if status, _ := tool.Call(ctx, map[string]any{"intent": "SURPRISES", "question": "What surprised you?"}); status != "done" || len(prompts) != 12 {
		t.Fatal("the workspace surprise control did not reach the narrator")
	}
}
