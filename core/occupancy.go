package core

import (
	"encoding/json"
	"fmt"
	"slices"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// Occupancy: how many people are in her room, and how sure (nina-narratives methodology/OFFICE-SENSING.md 3.1; the
// filter is the world's: semhome occupancy.go, its ports occupied, company and count_sure). Two of its readings are
// her machine's own, posted to her panel: the radar (fsttm-live cmd/radar -nina, Presence) and the scanner's counts
// (the Bluetooth devices in her room's band, the addresses answering on the office network: counts only, never an
// address). Both are told to the world as the readings of her room: the map's her_room (the premises' word; none:
// neither is told, and the world has only its own radars).

// herRoom: the room of the map her radar and her scanner are in, and the radar entity the map gives it ("": none).
func (k *Core) herRoom() (room, entity string) {
	if k.World == nil || k.World.Home == nil || k.World.Home.M == nil {
		return "", ""
	}
	room = k.World.Home.M.HerRoom
	if room != "" {
		_ = json.Unmarshal(k.World.Home.M.Radar[room], &entity)
	}
	return room, entity
}

// radarToWorld: her radar's reading is her room's radar in the world (an on | off state of the entity the map gives
// it), when it changed.
func (k *Core) radarToWorld(present, was bool, first bool) {
	_, entity := k.herRoom()
	if entity == "" || !first && present == was {
		return
	}
	state := "off"
	if present {
		state = "on"
	}
	if _, err := k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: entity, State: state}}); err != nil && k.Log != nil {
		k.Log.Diagnostic(k.Cfg.Now(), "core", "radar", err.Error())
	}
}

// CountSources are the counts her scanner posts.
var CountSources = []string{"bluetooth", "network"}

// Count: her scanner counted N of SOURCE in her room (bluetooth: the devices in her room's band; network: the
// addresses answering on the office network). An error when the map names no room of hers.
func (k *Core) Count(source string, n int) error {
	if !slices.Contains(CountSources, source) {
		return fmt.Errorf("count: %q is none of %v", source, CountSources)
	}
	room, _ := k.herRoom()
	if room == "" {
		return fmt.Errorf("count: the map names no room of hers (her_room)")
	}
	_, err := k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "count", ID: room, Ref: source, Value: fmt.Sprint(n)})
	return err
}
