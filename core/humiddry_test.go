package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A person's word about a level stands until a sensor's reading of it changes after it (step 5 case 3, localhost
// 2026-12-15): "it's damp in here" while the kitchen read 78 %, the dehumidifier on, the kitchen read dry at 58 %, and
// the word still stood over the reading in every question to her rules: the deed was judged no_effect and the wish
// given up. A word said after the reading moved still stands over it. CONTROL: with the word kept regardless of
// the reading's later change (levelMovedSince false), the dried kitchen is still high to her rules.
func TestAWordStandsUntilTheReadingMovesAfterIt(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "catalog", "world", "home.map.json"))
	if err != nil {
		t.Skip("no world map in this catalog")
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	m["thermometers"] = map[string]any{"r4": map[string]any{"temperature": "sensor.kitchen_echo_dot_temperature",
		"humidity": "sensor.kitchen_echo_dot_humidity"}}
	b, _ = json.Marshal(m)
	old := rigMap
	rigMap = filepath.Join(t.TempDir(), "home.map.json")
	t.Cleanup(func() { rigMap = old })
	if err := os.WriteFile(rigMap, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METIS_HOME_MAP", rigMap)
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || len(r.k.carriers) == 0 || r.k.gate == nil {
		t.Skip("no ontology to read, no carriers' reads, or the ontology is off")
	}
	read := func(pct float64) {
		if _, err := r.k.World.Apply(hev(semhome.Event{At: r.k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{
			EntityID: "sensor.kitchen_echo_dot_humidity", State: strconv.FormatFloat(pct, 'f', 1, 64)}})); err != nil {
			t.Fatal(err)
		}
		r.k.World.Flush()
		time.Sleep(20 * time.Millisecond)
		r.k.tellLevels()
	}
	asked := func() string { // the humidity here in the world her rules are asked with (gate.go: levels, then what stands)
		for _, a := range r.k.loopWorld(r.k.levelAtoms()) {
			if n, x := atomOf(a); n == "level_is" && len(x) == 3 && x[0] == "humidity" && x[1] == "here" {
				return x[2]
			}
		}
		return ""
	}
	say := func(level string) {
		if status, text := tool.Call(context.Background(), map[string]any{"what": "is", "quality": "humidity",
			"level": level}); status != "done" {
			t.Fatalf("said humidity %s: %s: %s", level, status, text)
		}
	}
	read(78)
	read(78)
	if got := r.k.levels()["humidity,here"]; got != "high" {
		t.Skipf("78 %% does not read high in this catalog (%q)", got)
	}
	say("high")
	if got := asked(); got != "high" {
		t.Fatalf("damp, said and read: %q", got)
	}
	for pct := 77.0; pct >= 58; pct-- {
		read(pct)
	}
	if got := r.k.levels()["humidity,here"]; got != "fair" {
		t.Fatalf("58 %%: read %q", got)
	}
	if got := asked(); got != "fair" {
		t.Fatalf("dried after the word: her rules are asked with humidity %q (the word stood over the newer reading)", got)
	}
	// said again after it dried: the person's word is the newer now, and stands
	say("high")
	if got := asked(); got != "high" {
		t.Fatalf("said damp after it read dry: %q", got)
	}
	if !slices.Contains(r.k.loopWorld(nil), "level_is(humidity,here,high)") {
		t.Fatalf("the word said last does not stand: %v", r.k.loopWorld(nil))
	}
}
