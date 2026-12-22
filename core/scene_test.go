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

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/habits"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A scene is set on a request, and only then: what the turn was is its interpreter's word, with the call.
func TestASceneIsSetOnlyOnARequest(t *testing.T) {
	r := newRig(t, tasks.All)
	for _, from := range []string{FromVoice, FromTask} {
		scene := sceneTool(t, r.k, from)
		for _, force := range []string{"question", "condition", "supposition", "withdrawal"} {
			ctx := dialoguegate.WithForce(context.Background(), force)
			if status, _ := scene.Call(ctx, map[string]any{"intent": "NIGHT"}); status != "refused" {
				t.Fatalf("%s scene on a %s: %s, want refused", from, force, status)
			}
		}
		// The intent mapper also accepts an act name, and "scene" can select the NIGHT row.
		if status, _ := scene.Call(context.Background(), map[string]any{"intent": "scene"}); status != "refused" {
			t.Fatalf("%s generic scene act: %s, want refused", from, status)
		}
		ctx := dialoguegate.WithForce(context.Background(), dialoguegate.Request)
		if status, text := scene.Call(ctx, map[string]any{"intent": "NIGHT"}); status != "done" {
			t.Fatalf("%s night scene on a request: %s %s", from, status, text)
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
		// The exception is the call's own (its "except"), resolved in the home's map: a room, a light, or a question.
		// No words are read here to correct it: what the person excepted is the interpreter's to say.
		{"a room", "NIGHT", "living room", "", []string{"l2"}, false},
		{"a room by another of its names", "AWAY", "lounge", "", []string{"l2"}, false},
		{"a room with one light", "AWAY", "bedroom", "", []string{"l1", "l3"}, false},
		{"a light", "AWAY", "reading lamp", "", []string{"l1", "l2"}, false},
		{"a light by another of its names", "AWAY", "floor lamp", "", []string{"l2", "l3"}, false},
		{"a name two lights share needs a question", "AWAY", "shared lamp", "", nil, true},
		{"a room with its article", "NIGHT", "the living room", "", []string{"l2"}, false},
		{"a room's lights, both of them (one plural)", "NIGHT", "the living room lights", "", []string{"l2"}, false},
		{"night through habits", "NIGHT", "", "", []string{"l1", "l2", "l3"}, false},
		{"unknown exception", "NIGHT", "patio", "", nil, true},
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
			for _, light := range homeOf(r.k.World).M.Lights {
				_, err := r.k.World.Apply(hev(semhome.Event{At: r.k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: *light.Entity, State: "on"}}))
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
				ctx := dialoguegate.WithForce(context.Background(), dialoguegate.Request)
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
				// the lights a scene turns off are her member devices' orders, carried by the home's provider (HOME-MODEL.md
				// §10 step 7: the scene's dark mode is the world's occurrence on the home, less what was excepted)
				lightsOff = r.home.turnedOff()
				err := r.k.Log.Read(context.Background(), start+1, func(e nlog.Event) error {
					var event semhome.Event
					if err := json.Unmarshal(e.Data, &event); err != nil {
						return err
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
					if strings.Contains(string(e.Data), "sweep") || e.Kind == "focus" || e.Kind == "act" || e.Kind == "tick-error" {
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

// A slot whose words call things of the home (the scenes card's except: {calls: home, many, verbs, ask}) is checked
// against the home the world found, by the card's declaration and no tool's or verb's name in Go (adhoc-to-rules H3;
// the table of dialoguegate's TestASweepsExceptionIsAPlaceOfTheHome, moved): each part calls one thing, or is one
// plural that calls all it names; else the card's question. On a verb the slot does not go with it is dropped; the
// words go on as said. CONTROL: no home found asks, and the call's own args are never changed.
func TestASlotThatCallsTheHomeIsChecked(t *testing.T) {
	ask := "Which room or light should I leave as it is when I apply the scene?"
	slots := map[string]dagent.SlotCalls{"except": {Calls: "home", Many: true, Verbs: []string{"NIGHT", "AWAY"}, Ask: ask}}
	home := map[string][]string{"living room": {"r2"}, "the bedroom": {"r1"}, "shared lamp": {"l1", "l3"}, "kitchen lights": {"k1", "k2"}}
	calls := func(w string) ([]string, bool) { return home[w], strings.HasSuffix(w, "lights") }
	for _, c := range []struct {
		intent, except string
		want           any // the except passed on (nil: none)
		asked          bool
	}{
		{"NIGHT", "", "", false},
		{"NIGHT", "living room", "living room", false},
		{"AWAY", "the bedroom", "the bedroom", false},
		{"NIGHT", "the patio", nil, true},
		{"AWAY", "shared lamp", nil, true},                   // two things, one name: which?
		{"NIGHT", "kitchen lights", "kitchen lights", false}, // two things, one plural: both
		{"NIGHT", "living room, the bedroom", "living room, the bedroom", false},
		{"NIGHT", " living room ,  ", "living room", false},
		{"NIGHT", "living room, the patio", nil, true},
		{"MOOD", "the patio", nil, false}, // not its verb: dropped, not asked
		{"", "the patio", nil, false},
	} {
		args := map[string]any{"intent": c.intent, "except": c.except}
		got, q := checkSlotCalls(slots, args, calls)
		if (q != "") != c.asked || c.asked && q != ask {
			t.Errorf("%s %q: question %q", c.intent, c.except, q)
			continue
		}
		if args["except"] != c.except {
			t.Errorf("%s %q: the call's own args changed to %v", c.intent, c.except, args["except"])
		}
		if !c.asked {
			if v, has := got["except"]; c.want == nil && has || c.want != nil && v != c.want {
				t.Errorf("%s %q: except passed on as %v (%v), want %v", c.intent, c.except, v, has, c.want)
			}
		}
	}
	if _, q := checkSlotCalls(slots, map[string]any{"intent": "NIGHT", "except": "living room"}, nil); q != ask {
		t.Errorf("CONTROL: no home found: %q", q)
	}
	if _, q := checkSlotCalls(map[string]dagent.SlotCalls{"except": {Calls: "home"}}, map[string]any{"intent": "NIGHT", "except": "the patio"}, calls); q != "Which except do you mean?" {
		t.Errorf("a card without its ask: %q", q)
	}
}
