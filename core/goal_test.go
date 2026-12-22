package core

import (
	"context"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A goal for a room's air is the person's word, kept by the world when comfort's rules take it: the rules say
// whether (a room with a thermometer, on a request), the world keeps the degree and who, and nothing is switched.
func TestAGoalForARoomIsKeptByTheWorld(t *testing.T) {
	r := newRig(t, tasks.All)
	for i := 0; i < 3; i++ {
		if _, err := r.k.World.Apply(hev(semhome.Event{At: r.k.Cfg.Now(), Kind: "ha_state",
			HA: &semhome.HAState{EntityID: "sensor.kitchen_echo_dot_temperature", State: "20.3"}})); err != nil {
			t.Fatal(err)
		}
	}
	goal := func(room string) (float64, bool) {
		w := homeOf(r.k.World).W
		w.Lock()
		defer w.Unlock()
		return w.Goal(room, "temperature")
	}
	call := func(force string, args map[string]any) (string, string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if force != "" {
			ctx = dialoguegate.WithForce(ctx, force)
		}
		for _, tool := range r.k.HomeToolsFrom(FromVoice) {
			if tool.Name == "home_comfort" {
				return tool.Call(ctx, args)
			}
		}
		t.Fatalf("no comfort card among %d", len(r.k.HomeToolsFrom(FromVoice)))
		return "", ""
	}
	aim := map[string]any{"intent": "AIM", "room": "kitchen", "value": 22.0}
	if status, text := call("question", aim); status != "refused" {
		t.Fatalf("a question set a goal: %s %s", status, text)
	}
	if status, text := call("request", map[string]any{"intent": "AIM", "room": "kitchen"}); status != "refused" {
		t.Fatalf("a goal with no number: %s %s", status, text)
	}
	if status, text := call("request", map[string]any{"intent": "AIM", "room": "bedroom", "value": 22.0}); status != "refused" {
		t.Fatalf("a goal for a room with no thermometer: %s %s", status, text)
	}
	if _, ok := goal("r4"); ok {
		t.Fatal("a refused goal was kept")
	}
	before := r.k.Log.Last()
	if status, text := call("request", aim); status != "done" {
		t.Fatalf("the goal: %s %s", status, text)
	}
	if z, ok := goal("r4"); !ok || z != 22 {
		t.Fatalf("the world's goal for the kitchen: %v %v", z, ok)
	}
	if r.k.commanded(context.Background(), before) {
		t.Fatal("a goal switched something")
	}
	if status, text := call("request", map[string]any{"intent": "UNAIM", "room": "kitchen"}); status != "done" {
		t.Fatalf("taking it back: %s %s", status, text)
	}
	if _, ok := goal("r4"); ok {
		t.Fatal("the goal stayed after it was taken back")
	}
}
