package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

func TestVentilationStateQuestionDoesNotStartIt(t *testing.T) {
	const question = "Is the bedroom ventilation running?"
	for _, tt := range []struct {
		name, words, intent, evidence, want, from string
		legacy, shadow, enforce, wantOn           bool
	}{
		{"control reproduces ON in shadow", question, "ON", "", "done", FromVoice, true, true, false, true},
		{"shadow cannot authorize ON", question, "ON", "", "refused", FromVoice, false, true, false, false},
		{"quoted state words do not authorize ON", question, "ON", "bedroom ventilation running", "refused", FromVoice, false, true, false, false},
		{"off mode and unpunctuated transcript", "Is the bedroom ventilation running", "ON", "", "refused", FromVoice, false, false, false, false},
		{"delegated state inquiry", "Could you check whether the bedroom vent is running?", "ON", "", "refused", FromTask, false, false, false, false},
		{"read in shadow", question, "QUERY", "", "done", FromVoice, false, true, false, false},
		{"read in enforce with evidence", question, "QUERY", question, "done", FromVoice, false, false, true, false},
		{"direct change phrased politely", "Could you turn on the bedroom ventilation?", "ON", "", "done", FromVoice, false, true, false, true},
		{"polite request after a preamble", "It's stuffy in here, is it possible to turn on the bedroom ventilation?", "ON", "", "done", FromVoice, false, true, false, true},
		{"hypothetical followed by a modal", "If I asked you to, would you turn on the bedroom ventilation?", "ON", "turn on the bedroom ventilation", "refused", FromVoice, false, true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, tasks.All)
			const name = "home_air"
			var call dialoguegate.ToolFunc
			if tt.legacy {
				// The previous shadow path sent the model's arguments straight to Metis.
				call = func(ctx context.Context, args map[string]any) map[string]any {
					o := r.k.Call(metishome.WithRole(ctx, FromVoice), name, args)
					return ToolResult(o.Status, o.Text)
				}
			} else {
				for _, tool := range r.k.HomeToolsFrom(tt.from) {
					if tool.Name == name {
						call = func(ctx context.Context, args map[string]any) map[string]any {
							return ToolResult(tool.Call(ctx, args))
						}
						break
					}
				}
			}
			if call == nil {
				t.Fatal("the fixture has no ventilation tool")
			}
			var verdict map[string]any
			if tt.shadow || tt.enforce {
				g := dialoguegate.New(tt.enforce, func(kind, _ string, data any) {
					if kind == "verdict" {
						verdict = data.(map[string]any)
					}
				})
				g.Observe(map[string]any{"ev": "turn", "turn": "1", "text": tt.words})
				call = g.Wrap(name, call)
			}
			before := r.k.Log.Last()
			ctx, cancel := context.WithTimeout(dialoguegate.WithPersonWords(context.Background(), tt.words), 5*time.Second)
			defer cancel()
			result := call(ctx, map[string]any{"intent": tt.intent, "device": "bedroom ventilation", "evidence": tt.evidence})
			if tt.legacy && (verdict["outcome"] != "clarify" || verdict["reason"] != "no evidence" || verdict["enforced"] != false) {
				t.Fatalf("control did not reproduce the shadow verdict: %v", verdict)
			}
			var turnedOn, commanded bool
			if err := r.k.Log.Read(ctx, before+1, func(e nlog.Event) error {
				var event semhome.Event
				if err := json.Unmarshal(e.Data, &event); err != nil {
					return err
				}
				commanded = commanded || event.Kind == "command"
				turnedOn = turnedOn || event.Kind == "command" && event.ID == "u1" && event.Var == "power" && event.Value == "on"
				return nil
			}, "world"); err != nil {
				t.Fatal(err)
			}
			if result["status"] != tt.want || turnedOn != tt.wantOn {
				t.Fatalf("got %v and ventilation command %v, want %s and command %v", result, turnedOn, tt.want, tt.wantOn)
			}
			if tt.intent == "QUERY" {
				words, _ := result["text"].(string)
				if commanded || !strings.Contains(words, "is stopped") || result["note"] != nil {
					t.Fatalf("reading should report stopped without any device command: %v, command=%v", result, commanded)
				}
				if err := r.k.Log.Read(ctx, before+1, func(e nlog.Event) error {
					t.Errorf("a read was recorded as a replayable call: %s", e.Kind)
					return nil
				}, "call"); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
