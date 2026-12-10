package core

import (
	"context"
	"strings"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// TestTheNightSceneQuietsTheVentilation: the night scene reaches the air through her world (the scenes conclude the
// home's mode, the air sweeps each unit once per change): the running unit goes to its night preset, the stopped one
// is left as it is. No other test or scenario covered it (2026-12-11: metis-runtime's composed-scene test saw no air
// line, its harness having no world to carry the mode). CONTROL: before the scene, no night preset was asked.
func TestTheNightSceneQuietsTheVentilation(t *testing.T) {
	r := newRig(t, tasks.All)
	ctx := context.Background()
	if o := r.k.Home.Call(ctx, "home_air", map[string]any{"intent": "ON", "device": "lab ventilation"}); o.Status != "done" {
		t.Fatalf("the lab ventilation on: %+v", o)
	}
	night := func() (cmd bool, lines []string) {
		r.k.Log.Read(ctx, 0, func(e nlog.Event) error {
			d := string(e.Data)
			if e.Stream == "world" && e.Kind == "command" && strings.Contains(d, `"var":"preset","value":"night"`) {
				cmd = true
			}
			if e.Stream == "reasoning" && strings.Contains(d, `"rule":"sweep_night`) {
				lines = append(lines, d)
			}
			return nil
		})
		return
	}
	time.Sleep(2 * time.Second)
	r.k.World.Flush()
	if c, _ := night(); c {
		t.Fatal("CONTROL: a night preset before the scene")
	}
	if o := r.k.Home.Call(ctx, "home_scenes", map[string]any{"intent": "NIGHT"}); o.Status != "done" {
		t.Fatalf("the night scene: %+v", o)
	}
	var cmd bool
	var lines []string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		r.k.World.Flush()
		if cmd, lines = night(); cmd && len(lines) >= 2 {
			break
		}
	}
	joined := strings.Join(lines, "\n")
	if !cmd || !strings.Contains(joined, `"rule":"sweep_night[U=u2]"`) || !strings.Contains(joined, `"rule":"sweep_night_stopped[U=u1]"`) {
		t.Fatalf("the night preset asked %v; the air's lines:\n%s", cmd, joined)
	}
}
