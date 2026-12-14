package tasks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
)

// With Trace, each request and its answer is one "turn" event: what was put before the transcript (HOME now), the
// transcript's size, her thinking, her calls and the stop reason (the maintainer, 2026-12-11: the loop's iterations
// stored with a benchmark's run, not only the person's side). CONTROL: without Trace, no turn event.
func TestEachTurnIsTracedWithWhatWasSent(t *testing.T) {
	for _, trace := range []bool{true, false} {
		f := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: "faux-trace"})
		f.SetResponses([]providers.FauxResponseStep{
			providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxThinking("the hall first"),
				providers.FauxToolCall("probe", map[string]any{"room": "hall"})}, ai.StopToolUse)),
			providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxText("The hall is lit.")}, ai.StopStop)),
		})
		key := filepath.Join(t.TempDir(), "faux.key")
		os.WriteFile(key, []byte("faux"), 0o600)
		l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
		if err != nil {
			t.Fatal(err)
		}
		r, err := New(Config{ModelValue: f.GetModel(), KeyFile: key, System: "test", Timeout: 5 * time.Second,
			Log: l, Now: func() float64 { return 1 }, Trace: trace, Mech: Mechanisms{Transform: true},
			World: func() []string { return []string{"hall light: off"} },
			Tools: []Tool{{Name: "probe", Description: "probe", Parameters: map[string]any{"type": "object"},
				Call: func(context.Context, map[string]any) (string, string) { return "done", "lit" }}}})
		if err != nil {
			t.Fatal(err)
		}
		task := r.Delegate("Light the hall.", Quiet)
		<-task.Done
		f.Unregister()
		var turns []map[string]any
		l.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "turn" && e.Key == task.ID {
				var d map[string]any
				json.Unmarshal(e.Data, &d)
				turns = append(turns, d)
			}
			return nil
		}, Stream)
		l.Close()
		if !trace {
			if len(turns) != 0 {
				t.Errorf("no trace: %d turn events", len(turns))
			}
			continue
		}
		if len(turns) != 2 {
			t.Fatalf("%d turn events, want 2: %v", len(turns), turns)
		}
		first, second := turns[0], turns[1]
		pre, _ := first["sent"].(map[string]any)["pre"].([]any)
		if first["thinking"] != "the hall first" || first["stop"] != string(ai.StopToolUse) || len(pre) != 1 ||
			first["calls"].([]any)[0].(map[string]any)["name"] != "probe" {
			t.Errorf("first turn: %v", first)
		}
		if second["text"] != "The hall is lit." || second["sent"].(map[string]any)["tool_results"] != float64(1) {
			t.Errorf("second turn: %v", second)
		}
	}
}

// Her memory before a task's requests (Mech.Recall: EARLIER) is for a task a person asked for. A task her rules started
// (a search, a wish's acting task: WithReading) gets none: its goal is her host's words, which find her own earlier
// pursuits, and her rules already steer each of its steps (the maintainer, 2026-12-14). CONTROL: the person's task has it.
func TestATaskHerRulesStartedIsNotGivenHerMemory(t *testing.T) {
	for _, reading := range []bool{false, true} {
		f := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: "faux-recall"})
		f.SetResponses([]providers.FauxResponseStep{
			providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxText("Done.")}, ai.StopStop)),
		})
		key := filepath.Join(t.TempDir(), "faux.key")
		os.WriteFile(key, []byte("faux"), 0o600)
		l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
		if err != nil {
			t.Fatal(err)
		}
		asked := 0
		r, err := New(Config{ModelValue: f.GetModel(), KeyFile: key, System: "test", Timeout: 5 * time.Second,
			Log: l, Now: func() float64 { return 100 }, Trace: true, Mech: Mechanisms{Recall: true},
			Recall: func(context.Context, string, float64) []string {
				asked++
				return []string{"Mon 1 Jan 10:00 · said · the hall was dark"}
			}})
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if reading {
			ctx = WithReading(ctx)
		}
		task := r.DelegateContext(ctx, "Light the hall.", Quiet)
		<-task.Done
		f.Unregister()
		earlier := 0
		l.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "turn" && e.Key == task.ID {
				var d map[string]any
				json.Unmarshal(e.Data, &d)
				pre, _ := d["sent"].(map[string]any)["pre"].([]any)
				for _, p := range pre {
					if s, _ := p.(string); len(s) > 7 && s[:7] == "EARLIER" {
						earlier++
					}
				}
			}
			return nil
		}, Stream)
		l.Close()
		if reading && (asked != 0 || earlier != 0) {
			t.Errorf("a task her rules started: her memory asked %d times, EARLIER put before %d requests", asked, earlier)
		}
		if !reading && (asked != 1 || earlier != 1) {
			t.Errorf("CONTROL: a person's task: her memory asked %d times, EARLIER put before %d requests (want 1, 1)", asked, earlier)
		}
	}
}

// What a task is given before its goal is logged with its tools: each declaration's size (name, description,
// parameters), the system prompt's, and their tokens at about four characters each (the user, 2026-12-14: "please
// check tokens they occupy").
func TestATasksToolsAreLoggedWithTheirSize(t *testing.T) {
	f := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: "faux-sizes"})
	defer f.Unregister()
	f.SetResponses([]providers.FauxResponseStep{
		providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxText("Done.")}, ai.StopStop)),
	})
	key := filepath.Join(t.TempDir(), "faux.key")
	os.WriteFile(key, []byte("faux"), 0o600)
	l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	params := map[string]any{"type": "object"}
	pj, _ := json.Marshal(params)
	r, err := New(Config{ModelValue: f.GetModel(), KeyFile: key, System: "a system prompt of forty characters long", Timeout: 5 * time.Second,
		Log: l, Now: func() float64 { return 1 },
		Tools: []Tool{{Name: "probe", Description: "reads a room", Parameters: params,
			Call: func(context.Context, map[string]any) (string, string) { return "done", "lit" }}}})
	if err != nil {
		t.Fatal(err)
	}
	task := r.Delegate("Light the hall.", Quiet)
	<-task.Done
	var got map[string]any
	l.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "tools" && e.Key == task.ID {
			json.Unmarshal(e.Data, &got)
		}
		return nil
	}, Stream)
	want := len("probe") + len("reads a room") + len(pj)
	if got == nil || got["chars"].(map[string]any)["probe"] != float64(want) || got["tools_chars"] != float64(want) ||
		got["system_chars"] != float64(40) || got["tokens"] != float64((want+40+3)/4) {
		t.Fatalf("its tools event: %v (want probe %d)", got, want)
	}
}
