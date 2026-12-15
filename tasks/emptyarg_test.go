package tasks

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
)

// A local model writes "" for an optional argument it leaves out. Where that parameter is one of a list, the call is
// taken as if the argument were not given, and the tool runs with the rest (rules-run-on step 5 reruns, 2026-12-15:
// her search's consider calls refused, "direction: expected one of [more less enough]"). A required one, or a list
// that has "", stays as it came. CONTROL: with no shim the call is refused and the tool never runs.
func TestAnEmptyOptionalChoiceIsNotGiven(t *testing.T) {
	params := map[string]any{"type": "object", "properties": map[string]any{
		"quality":   map[string]any{"type": "string", "enum": []any{"temperature", "humidity"}},
		"direction": map[string]any{"type": "string", "enum": []any{"more", "less", "enough"}},
		"called":    map[string]any{"type": "string"},
		"mood":      map[string]any{"type": "string", "enum": []any{"", "calm"}},
	}, "required": []any{"quality"}}
	args := map[string]any{"quality": "temperature", "direction": "", "called": "", "mood": ""}

	prep := emptyOptional(params)
	got := prep(args)
	if _, ok := got["direction"]; ok || got["quality"] != "temperature" || got["called"] != "" || got["mood"] != "" {
		t.Errorf("prepared %v: want direction left out, the rest as they came", got)
	}
	if args["direction"] != "" {
		t.Errorf("the call's own arguments were changed: %v", args)
	}
	if prep(map[string]any{"quality": "humidity", "direction": "more"}) != nil {
		t.Error("nothing to leave out, and a copy was made")
	}
	if emptyOptional(map[string]any{"type": "object"}) != nil {
		t.Error("a tool with no list has a shim")
	}

	for _, shim := range []bool{true, false} {
		var mu sync.Mutex
		var ran []map[string]any
		tool := Tool{Name: "consider", Description: "consider", Parameters: params,
			Call: func(_ context.Context, a map[string]any) (string, string) {
				mu.Lock()
				ran = append(ran, a)
				mu.Unlock()
				return "done", "noted"
			}}
		key := filepath.Join(t.TempDir(), "key")
		os.WriteFile(key, []byte("faux"), 0o600)
		name := map[bool]string{true: "faux-empty-arg", false: "faux-empty-arg-control"}[shim]
		p := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: name})
		t.Cleanup(p.Unregister)
		p.SetResponses([]providers.FauxResponseStep{
			providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("consider", args)}, ai.StopToolUse)),
			say("Noted."),
		})
		r, err := New(Config{ModelValue: p.GetModel(), KeyFile: key, System: "test", MaxTurns: 4, Timeout: 20 * time.Second,
			Tools: []Tool{tool}})
		if err != nil {
			t.Fatal(err)
		}
		if !shim {
			r.noArgShim = true
		}
		task := r.Delegate("note it", "important")
		<-task.Done
		mu.Lock()
		n := len(ran)
		mu.Unlock()
		if shim && (n != 1 || ran[0]["quality"] != "temperature") {
			t.Errorf("with the shim the tool ran %d times (%v): want once", n, ran)
		}
		if !shim && n != 0 {
			t.Errorf("CONTROL: with no shim the tool ran %d times: want the call refused", n)
		}
	}
}
