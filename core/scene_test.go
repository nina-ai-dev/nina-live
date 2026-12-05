package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/habits"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

const scopedNightWords = "Get the flat ready for the night, but keep the living room bright for me."

func TestSceneToolRequiresWholeTurnScope(t *testing.T) {
	r := newRig(t, tasks.All)
	for _, from := range []string{FromVoice, FromTask} {
		scene := sceneTool(t, r.k, from)
		for _, words := range []string{
			"",
			scopedNightWords,
			"Get the flat ready for the night. Leave the living room lights on.",
			"Should I get the flat ready for the night?",
			"Set night mode if the windows are closed.",
		} {
			ctx := dialoguegate.WithPersonWords(context.Background(), words)
			status, _ := scene.Call(ctx, map[string]any{
				"intent": "NIGHT", "evidence": "Get the flat ready for the night",
			})
			if status != "refused" {
				t.Fatalf("%s scene for %q: %s, want refused", from, words, status)
			}
		}
		// The intent mapper also accepts an act name, and "scene" can select the NIGHT row.
		if status, _ := scene.Call(context.Background(), map[string]any{"intent": "scene"}); status != "refused" {
			t.Fatalf("%s generic scene act: %s, want refused", from, status)
		}
		ctx := dialoguegate.WithPersonWords(context.Background(), "Good night Nina, I'm off to sleep.")
		if status, text := scene.Call(ctx, map[string]any{"intent": "NIGHT"}); status != "done" {
			t.Fatalf("%s unqualified night scene: %s %s", from, status, text)
		}
		homeCall(t, r.k, "home_scenes", map[string]any{"intent": "HOME"})
	}
}

func sceneTool(t *testing.T, k *Core, from string) tasks.Tool {
	t.Helper()
	for _, tool := range k.HomeToolsFrom(from) {
		if tool.Name == "home_scenes" {
			return tool
		}
	}
	t.Fatalf("no scene tool for %s", from)
	return tasks.Tool{}
}

func TestSceneLightingExceptionsAndHabitReplay(t *testing.T) {
	for _, tt := range []struct {
		name, intent, except, words string
		lightsOff                   []string
		refused                     bool
	}{
		{"night except room", "NIGHT", "living room", scopedNightWords, []string{"l2"}, false},
		{"room scope survives the model naming a light", "NIGHT", "living room light", "Good night, but keep the living room bright.", []string{"l2"}, false},
		{"room alias and model light role", "AWAY", "l1", "Set away mode, except the lounge lights.", []string{"l2"}, false},
		{"light aliases resolve to one role", "AWAY", "floor lamp", "Set away mode, except the living room light.", []string{"l2", "l3"}, false},
		{"unnamed light in a room with just one", "AWAY", "bedroom", "Set away mode, except the bedroom light.", []string{"l1", "l3"}, false},
		{"unnamed light in a room with several", "AWAY", "floor lamp", "Set away mode, except the lounge light.", nil, true},
		{"light scope survives the model naming its room", "NIGHT", "living room", "Good night, but keep the reading lamp on.", []string{"l1", "l2"}, false},
		{"two lights in the same room are distinct", "AWAY", "floor lamp", "Set away mode, except the reading lamp.", nil, true},
		{"another room cannot stand for the named lamp", "AWAY", "bedroom", "Set away mode, except the reading lamp.", nil, true},
		{"multiple exceptions need a question", "AWAY", "floor lamp", "Set away mode, except the floor lamp and reading lamp.", nil, true},
		{"ambiguous alias needs a question", "AWAY", "living room", "Set away mode, except the shared lamp.", nil, true},
		{"away except light", "AWAY", "reading lamp", "Set away mode, except the reading lamp.", []string{"l1", "l2"}, false},
		{"night through habits", "NIGHT", "", "", []string{"l1", "l2", "l3"}, false},
		{"unknown exception", "NIGHT", "patio", "Set night mode, except the patio.", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mapPath := filepath.Join(t.TempDir(), "map.json")
			const fixture = `{
				"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r2":{"name":"living room","words":["living room","lounge"]}},
				"lights":{
					"l1":{"room":"r2","words":["floor lamp","living room light","shared lamp"],"entity":"light.test_floor"},
					"l2":{"room":"r1","words":["bedroom lamp"],"entity":"light.test_bedroom"},
					"l3":{"room":"r2","words":["reading lamp","shared lamp"],"entity":"light.test_reading"}
				}
			}`
			if err := os.WriteFile(mapPath, []byte(fixture), 0600); err != nil {
				t.Fatal(err)
			}
			rigMap = mapPath
			defer func() { rigMap = "" }()
			t.Setenv("METIS_HOME_MAP", mapPath)
			r := newRig(t, tasks.All)
			for _, light := range r.k.World.Home.M.Lights {
				_, err := r.k.World.Apply(semhome.Event{At: r.k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: *light.Entity, State: "on"}})
				if err != nil {
					t.Fatal(err)
				}
			}
			start := r.k.Log.Last()
			args := map[string]any{"intent": tt.intent}
			if tt.except == "" {
				r.k.Habits.Add(habits.Call{Tool: "home_scenes", Args: args, At: r.k.Cfg.Now()})
				homeCall(t, r.k, "home_habits", map[string]any{"intent": "AGAIN", "words": "night"})
			} else {
				args["except"] = tt.except
				ctx := dialoguegate.WithPersonWords(context.Background(), tt.words)
				status, text := sceneTool(t, r.k, FromVoice).Call(ctx, args)
				if args["except"] != tt.except {
					t.Errorf("the original proposal was mutated to %v", args["except"])
				}
				if tt.refused {
					if status != "refused" || !strings.HasSuffix(text, "?") {
						t.Fatalf("scene with an unknown exception returned %s %s, want a question", status, text)
					}
				} else if status != "done" {
					t.Fatalf("scene returned %s %s", status, text)
				}
			}
			var lightsOff []string
			var appliedMode string
			var observedOff time.Time
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				lightsOff = nil
				err := r.k.Log.Read(context.Background(), start+1, func(e nlog.Event) error {
					var event semhome.Event
					if err := json.Unmarshal(e.Data, &event); err != nil {
						return err
					}
					_, isLight := r.k.World.Home.M.Lights[event.ID]
					if event.Kind == "command" && isLight && event.Var == "power" && event.Value == "off" {
						lightsOff = append(lightsOff, event.ID)
					}
					if event.Kind == "set" && event.ID == "home" && event.Var == "mode" {
						appliedMode = event.Value
					}
					return nil
				}, "world")
				if err != nil {
					t.Fatal(err)
				}
				if len(lightsOff) >= len(tt.lightsOff) {
					if observedOff.IsZero() {
						observedOff = time.Now()
					} else if time.Since(observedOff) >= 200*time.Millisecond {
						break
					}
				}
			}
			slices.Sort(lightsOff)
			if !slices.Equal(lightsOff, tt.lightsOff) {
				_ = r.k.Log.Read(context.Background(), start+1, func(e nlog.Event) error {
					if strings.Contains(string(e.Data), "sweep") || strings.Contains(string(e.Data), "scene_light_scope") || e.Kind == "tick-error" {
						t.Logf("%s %s %s", e.Stream, e.Kind, e.Data)
					}
					return nil
				}, "tick", "reasoning", "world")
				t.Fatalf("lights swept %v, want %v", lightsOff, tt.lightsOff)
			}
			wantMode := strings.ToLower(tt.intent)
			if tt.refused {
				wantMode = ""
			}
			if appliedMode != wantMode {
				t.Fatalf("home mode applied %q, want %q", appliedMode, wantMode)
			}
		})
	}
}
