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
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// The ontology's table of ways in reads a member's level atoms as a quality's level: warm in any room is temperature
// high here, cold is low, neither is fair. CONTROLS: a room not known gives no level; a row with no reads (an
// ontology before step 5) is no carrier; high wins over low; no table, no levels.
func TestAMembersLevelsReadAsAQualitysLevel(t *testing.T) {
	ont := t.TempDir()
	os.WriteFile(filepath.Join(ont, "provides.yaml"), []byte(`
carriers:
  - {quality: temperature, sphere: here, map: "thermometer.temperature", reads: {member: comfort, high: {heat: warm}, low: {chill: cold}, fair: {heat: not_warm, chill: not_cold}}}
  - {quality: humidity, sphere: here, reads: {member: comfort, high: {damp: humid}, fair: {damp: dry}}}
  - {quality: temperature, sphere: outside, reads: {member: air, low: {outside: cold_out}, fair: {outside: mild_out}}}
  - {quality: presence, sphere: here, map: "presence"}
`), 0o600)
	cs := readCarriers(ont)
	if len(cs) != 3 {
		t.Fatalf("carriers (CONTROL: the row with no reads is none): %+v", cs)
	}
	temp, humid, out := cs[0], cs[1], cs[2]
	for _, c := range []struct {
		name  string
		c     carrier
		atoms map[string]bool
		want  string
	}{
		{"warm in one room", temp, map[string]bool{"heat(warm,r1)": true, "heat(not_warm,r2)": true, "chill(not_cold,r1)": true}, "high"},
		{"cold", temp, map[string]bool{"heat(not_warm,r1)": true, "chill(cold,r1)": true}, "low"},
		{"neither", temp, map[string]bool{"heat(not_warm,r1)": true, "chill(not_cold,r1)": true, "heat(warm,r1)": false}, "fair"},
		{"CONTROL: warm and cold in two rooms: high wins", temp, map[string]bool{"heat(warm,r1)": true, "chill(cold,r2)": true}, "high"},
		{"CONTROL: only half known", temp, map[string]bool{"heat(not_warm,r1)": true}, ""},
		{"CONTROL: nothing known", temp, map[string]bool{"heat(warm,r1)": false, "chill(cold,r1)": false}, ""},
		{"CONTROL: maybe is not high", humid, map[string]bool{"damp(maybe_humid,r1)": true}, ""},
		{"humid", humid, map[string]bool{"damp(humid,r1)": true}, "high"},
		{"cold outside", out, map[string]bool{"outside(cold_out,u1)": true}, "low"},
		{"mild outside", out, map[string]bool{"outside(mild_out,u1)": true}, "fair"},
	} {
		if got := levelOf(c.c, c.atoms); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if cs := readCarriers(t.TempDir()); cs != nil {
		t.Errorf("CONTROL: no table: %v", cs)
	}
	k := &Core{}
	if l := k.levelAtoms(); len(l) != 0 {
		t.Errorf("CONTROL: no world: %v", l)
	}
}

// In a home: a room's thermometer read by the world is the quality's level for her rules and her planner, and its
// change is told to her director as an edge, once. CONTROLS: the first look tells nothing; a look with no change
// tells nothing. Skipped with a catalog whose ontology has no reads in its table (before alignment step 5).
func TestARoomsThermometerIsALevelForHerRules(t *testing.T) {
	r := newRig(t, tasks.All)
	if len(r.k.carriers) == 0 || r.k.gate == nil {
		t.Skip("this catalog's ontology has no carriers' reads, or the ontology is off")
	}
	at := r.k.Cfg.Now()
	reads := func(celsius float64) {
		at += 600
		if _, err := r.k.World.Apply(semhome.Event{At: at, Kind: "ha_state",
			HA: &semhome.HAState{EntityID: "sensor.kitchen_vlad_s_echo_dot_temperature", State: strconv.FormatFloat(celsius, 'f', 1, 64)}}); err != nil {
			t.Fatal(err)
		}
	}
	told := func() (out []string) {
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "level" {
				var d struct{ Edge string }
				json.Unmarshal(e.Data, &d)
				out = append(out, d.Edge)
			}
			return nil
		}, "ontology")
		return
	}
	reads(20.3)
	reads(20.4)
	if got := r.k.levelAtoms(); !slices.Contains(got, "level_is(temperature,here,fair)") {
		t.Fatalf("20.3 degrees: %v", got)
	}
	r.k.tellLevels()
	if got := r.k.planWorld(); !slices.Contains(got, "level_is(temperature,here,fair)") {
		t.Fatalf("her planner's world: %v", got)
	}
	// it was high at the last look (the world itself takes a fast change of a reading for an outlier, so the look
	// before is set here): fair now is a change
	r.k.levelMu.Lock()
	r.k.levelWas = map[string]string{"temperature,here": "high"}
	r.k.levelMu.Unlock()
	r.k.tellLevels()
	r.k.tellLevels()
	deadline := time.Now().Add(10 * time.Second)
	for len(told()) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if got := told(); len(got) != 1 || got[0] != "became(temperature,here,fair)" {
		t.Fatalf("told her director (CONTROLS: not at the first look, not twice): %v", got)
	}
}

// A level last known high, not known for a while (a slow rise passes a borderline), then read fair, has changed: the
// last known level is kept through not knowing (localhost, 2026-12-11: humidity 41 → 79 % and no edge was told).
func TestALevelKnownAgainAfterABorderlineIsAnEdge(t *testing.T) {
	r := newRig(t, tasks.All)
	if len(r.k.carriers) == 0 || r.k.gate == nil {
		t.Skip("this catalog's ontology has no carriers' reads, or the ontology is off")
	}
	if _, known := r.k.levels()["temperature,here"]; known {
		t.Skip("the rig reads a temperature here from the start")
	}
	r.k.levelMu.Lock()
	r.k.levelWas = map[string]string{"temperature,here": "high"}
	r.k.levelMu.Unlock()
	r.k.tellLevels() // not known now: nothing told, the high kept
	at := r.k.Cfg.Now()
	for _, c := range []float64{20.3, 20.4} {
		at += 600
		if _, err := r.k.World.Apply(semhome.Event{At: at, Kind: "ha_state",
			HA: &semhome.HAState{EntityID: "sensor.kitchen_vlad_s_echo_dot_temperature", State: strconv.FormatFloat(c, 'f', 1, 64)}}); err != nil {
			t.Fatal(err)
		}
	}
	r.k.tellLevels()
	var told []string
	deadline := time.Now().Add(10 * time.Second)
	for len(told) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		told = nil
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "level" {
				var d struct{ Edge string }
				json.Unmarshal(e.Data, &d)
				told = append(told, d.Edge)
			}
			return nil
		}, "ontology")
	}
	if len(told) != 1 || told[0] != "became(temperature,here,fair)" {
		t.Fatalf("high, not known, fair: %v", told)
	}
}
