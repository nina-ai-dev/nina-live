package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// herRoomRig: the home's rig with its map's her_room set to ROOM ("": the catalog's map as it is).
func herRoomRig(t *testing.T, room string) *rig {
	if room == "" {
		return newRig(t, tasks.All)
	}
	b, err := os.ReadFile(filepath.Join("..", "catalog", "world", "home.map.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["her_room"] = room
	b, _ = json.Marshal(m)
	old := rigMap
	rigMap = filepath.Join(t.TempDir(), "home.map.json")
	t.Cleanup(func() { rigMap = old })
	if err := os.WriteFile(rigMap, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METIS_HOME_MAP", rigMap)
	return newRig(t, tasks.All)
}

// Her radar and her scanner's counts are her room's readings in the world, the room the map's her_room names: the
// radar's someone is that room's presence, and a count starts its occupancy (semhome occupancy.go). CONTROL: a map
// that names no room of hers (the catalog's): the radar changes no room of the world, and a count is refused.
func TestHerRadarAndCountsAreHerRoomsReadings(t *testing.T) {
	presence := func(t *testing.T, r *rig) float64 {
		v, ok := r.k.World.Var("r4.presence")
		if !ok {
			t.Fatal("no r4.presence")
		}
		return v.Odds
	}
	t.Run("her room", func(t *testing.T) {
		r := herRoomRig(t, "r4") // the kitchen: its radar entity is the map's
		if r.k.World == nil {
			t.Skip("no world")
		}
		r.k.Presence(Presence{Present: true, Distance: 2})
		if p := presence(t, r); p < 3.9 { // a radar's on is believed at once (semhome: OnLogit)
			t.Fatalf("her radar saw somebody: r4.presence %v", p)
		}
		if err := r.k.Count("bluetooth", 8); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.k.World.Var("r4.occupancy"); !ok {
			t.Fatal("a count started no occupancy in her room")
		}
		if err := r.k.Count("wifi", 3); err == nil {
			t.Fatal("a count of no source taken")
		}
	})
	t.Run("CONTROL: no room of hers", func(t *testing.T) {
		c := herRoomRig(t, "")
		if c.k.World == nil {
			t.Skip("no world")
		}
		c.k.Presence(Presence{Present: true, Distance: 2})
		if p := presence(t, c); p >= 3.9 {
			t.Fatalf("her radar is the kitchen's: r4.presence %v", p)
		}
		if err := c.k.Count("bluetooth", 8); err == nil {
			t.Fatal("a count was taken")
		}
	})
}
