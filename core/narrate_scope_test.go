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
	for i, row := range []struct{ domain, rule, text string }{
		{"scenes", "scene_set", "I switch the home to its night mode."},
		{"music", "play", "I play the radio."},
		{"lights", "sweep_off", "I turn the test room light off."},
	} {
		if _, err := L.Append(100+10*float64(i), "reasoning", "result", row.domain, "",
			map[string]string{"rule": row.rule, "text": row.text, "status": "done"}, 1); err != nil {
			t.Fatal(err)
		}
	}
	workspace := &explain.Workspace{Dir: root}
	if _, err := workspace.Drop("lights", map[string]any{"kind": "missing reading"}, "The light did not answer.", time.Unix(125, 0)); err != nil {
		t.Fatal(err)
	}
	var prompts []string
	k := &Core{Explain: &explain.Explainer{Log: L, WS: workspace, Now: func() float64 { return 130 },
		Ask: func(_ context.Context, _, prompt string) (string, error) {
			prompts = append(prompts, prompt)
			if strings.Contains(strings.ToLower(prompt), "difference between") || strings.Contains(prompt, "front door") {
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
	for _, trial := range []struct{ question, record string }{
		{"what happened recently?", "I turn the test room light off."},
		{"why did you switch to night mode?", "I switch the home to its night mode."},
		{"why is it so dark?", "I turn the test room light off."},
		{"what was that about?", "I turn the test room light off."},
		{"why's the radio on?", "I play the radio."},
		{"Hey Nina, why is it so dark?", "I turn the test room light off."},
	} {
		before := len(prompts)
		source := dialoguegate.WithPersonWords(ctx, trial.question)
		status, answer := tool.Call(source, map[string]any{"intent": "NARRATE", "focus": "last", "question": "Why did you do that?"})
		if status != "done" || answer != "That follows the recorded action." || len(prompts) != before+1 || !strings.Contains(prompts[before], trial.record) {
			t.Errorf("recorded trace control %q: %s %q", trial.question, status, answer)
		}
	}
	if status, _ := tool.Call(ctx, map[string]any{"intent": "SURPRISES", "question": "What surprised you?"}); status != "done" || len(prompts) != 7 {
		t.Fatal("the workspace surprise control did not reach the narrator")
	}
}
