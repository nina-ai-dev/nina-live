package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

type recordingLights chan string

func (d recordingLights) Do(kind, role, op string, _ any) bool {
	if kind == "light" {
		d <- role + ":" + op
	}
	return true
}

func TestWithdrawnDeviceTurnDoesNotReachTheProvider(t *testing.T) {
	const words = "Turn on the living room light, no, the bedroom one, actually both, wait, neither"
	for _, trial := range []struct {
		name, from string
		legacy     bool
	}{
		{"old shadow path", FromVoice, true},
		{"voice batch", FromVoice, false},
		{"delegated batch", FromTask, false},
	} {
		t.Run(trial.name, func(t *testing.T) {
			commands := make(recordingLights, 8)
			mapPath := filepath.Join(t.TempDir(), "map.json")
			const fixture = `{
				"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r2":{"name":"living room","words":["living room"]}},
				"lights":{
					"l1":{"room":"r2","words":["living room light"],"entity":"light.test_living"},
					"l2":{"room":"r1","words":["bedroom light"],"entity":"light.test_bedroom"}
				}
			}`
			if err := os.WriteFile(mapPath, []byte(fixture), 0600); err != nil {
				t.Fatal(err)
			}
			rigMap, rigDevice = mapPath, commands
			defer func() { rigMap, rigDevice = "", nil }()
			t.Setenv("METIS_HOME_MAP", mapPath)
			r := newRig(t, tasks.All)
			for _, light := range r.k.World.Home.M.Lights {
				if _, err := r.k.World.Apply(semhome.Event{At: r.k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: *light.Entity, State: "off"}}); err != nil {
					t.Fatal(err)
				}
			}
			const name = "home_lights"
			var call dialoguegate.ToolFunc
			if trial.legacy {
				call = func(ctx context.Context, args map[string]any) map[string]any {
					o := r.k.Call(metishome.WithRole(ctx, trial.from), name, args)
					return ToolResult(o.Status, o.Text)
				}
			} else {
				for _, tool := range r.k.HomeToolsFrom(trial.from) {
					if tool.Name == name {
						call = func(ctx context.Context, args map[string]any) map[string]any { return ToolResult(tool.Call(ctx, args)) }
						break
					}
				}
			}
			if call == nil {
				t.Fatal("no lights tool")
			}
			g := dialoguegate.New(false, nil)
			g.Observe(map[string]any{"ev": "turn", "turn": "1", "text": words})
			call = g.Wrap(name, call)
			ctx := dialoguegate.WithPersonWords(context.Background(), words)
			var batch sync.WaitGroup
			for _, turn := range []struct{ role, intent string }{{"l1", "ON"}, {"l2", "ON"}, {"l1", "OFF"}, {"l2", "OFF"}} {
				run := func() {
					got := call(ctx, map[string]any{"intent": turn.intent, "device": turn.role, "evidence": "Turn on the living room light"})
					want := "refused"
					if trial.legacy {
						want = "done"
					}
					if got["status"] != want {
						t.Errorf("%s %s returned %v, want %s", turn.intent, turn.role, got, want)
					}
				}
				if trial.legacy {
					run()
				} else {
					batch.Go(run)
				}
			}
			batch.Wait()
			var sent []string
			for len(commands) > 0 {
				sent = append(sent, <-commands)
			}
			var want []string
			if trial.legacy {
				want = []string{"l1:on", "l2:on", "l1:off", "l2:off"}
			}
			if !slices.Equal(sent, want) {
				t.Fatalf("provider calls %v, want %v", sent, want)
			}
		})
	}
}
