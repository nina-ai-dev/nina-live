package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/habits"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

var rigDevice metishome.Device

type refusingBedroomProvider struct {
	called chan string
}

func (d refusingBedroomProvider) Do(kind, role, op string, _ any) bool {
	if kind == "light" && op == "off" {
		select {
		case d.called <- role:
		default:
		}
	}
	return role == "l3"
}

func TestFailedProviderCommandReachesTheVoice(t *testing.T) {
	p := refusingBedroomProvider{called: make(chan string, 2)}
	mapPath := filepath.Join(t.TempDir(), "map.json")
	const fixture = `{
		"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r2":{"name":"study","words":["study"]}},
		"lights":{
			"l2":{"room":"r1","words":["bedroom light"],"entity":"light.test_bedroom"},
			"l3":{"room":"r2","words":["study light"],"entity":"light.test_study"}
		}
	}`
	if err := os.WriteFile(mapPath, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	rigMap = mapPath
	rigDevice = p
	defer func() { rigDevice, rigMap = nil, "" }()
	t.Setenv("METIS_HOME_MAP", mapPath)
	r := newRig(t, tasks.All)
	for id, light := range homeOf(r.k.World).M.Lights {
		if light.Entity == nil {
			t.Fatalf("the test home has no entity for %s", id)
		}
		if _, err := r.k.World.Apply(hev(semhome.Event{At: r.k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: *light.Entity, State: "on"}})); err != nil {
			t.Fatal(err)
		}
	}
	before := r.k.Log.Last()
	for _, tool := range r.k.HomeToolsFrom(FromVoice) {
		if tool.Name != "home_devices" { // the lights: her member devices (HOME-MODEL.md §10 step 7)
			continue
		}
		failed, succeeded := make(chan map[string]any, 1), make(chan map[string]any, 1)
		for _, trial := range []struct {
			words, role string
			result      chan<- map[string]any
		}{{"Turn off the bedroom light.", "bedroom light", failed}, {"Turn off the study light.", "study light", succeeded}} {
			go func() {
				ctx := dialoguegate.WithPersonWords(context.Background(), trial.words)
				trial.result <- ToolResult(tool.Call(ctx, map[string]any{"intent": "OFF", "device": trial.role}))
			}()
		}
		result, control := <-failed, <-succeeded
		if control["status"] != "done" || control["note"] != SentNote {
			t.Fatalf("the successful provider control was not reported as sent: %v", control)
		}
		called := make(map[string]bool)
		for range 2 {
			select {
			case role := <-p.called:
				called[role] = true
			default:
				t.Fatal("both requests must reach the provider")
			}
		}
		if !called["l2"] || !called["l3"] {
			t.Fatalf("wrong provider calls: %v", called)
		}
		words, _ := result["text"].(string)
		if result["status"] != "failed" || result["note"] != nil || !strings.Contains(words, "provider") {
			t.Errorf("the failing provider was reported as success: %v", result)
		}
		if err := r.k.Log.Read(context.Background(), before+1, func(e nlog.Event) error {
			var recorded habits.Call
			if err := json.Unmarshal(e.Data, &recorded); err != nil {
				return err
			}
			if recorded.Args["device"] == "bedroom light" {
				t.Error("the failed call was recorded as a replayable action")
			}
			return nil
		}, "call"); err != nil {
			t.Fatal(err)
		}
		var failureTold bool
		if err := r.k.Log.Read(context.Background(), before+1, func(e nlog.Event) error {
			var row struct{ Status, Text string }
			if err := json.Unmarshal(e.Data, &row); err != nil {
				return err
			}
			if row.Status == "failed" && row.Text == words {
				failureTold = true
			}
			return nil
		}, "reasoning"); err != nil {
			t.Fatal(err)
		}
		if !failureTold {
			t.Error("the provider failure did not reach reasoning")
		}
		return
	}
	t.Fatal("the fixture has no lights tool")
}
