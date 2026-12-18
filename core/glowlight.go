package core

import (
	"slices"
	"sort"
)

const (
	// glowPackage: the glow's rules' package (nina-narratives devices/glow), whose host is her own
	glowPackage = "glow"
	// defaultGlowRoom: the room whose light the glow's rules drive when her config names none
	defaultGlowRoom = "bedroom"
)

// lightIn: the light of her home's map in a room (its slot, its name or one of its words), the first by slot; ""
// none (no map yet, or no light there).
func (k *Core) lightIn(room string) string {
	if k.World == nil || k.World.Home == nil || k.World.Home.M == nil {
		return ""
	}
	m := k.World.Home.M
	var slots []string
	for slot, l := range m.Lights {
		r := m.Rooms[l.Room]
		if l.Room == room || r.Name == room || slices.Contains(r.Words, room) {
			slots = append(slots, slot)
		}
	}
	if len(slots) == 0 {
		return ""
	}
	sort.Strings(slots)
	return slots[0]
}

// litIn: whether that light is lit as her world reads it, and whether her world knows.
func (k *Core) litIn(room string) (lit, known bool) {
	slot := k.lightIn(room)
	if slot == "" {
		return false, false
	}
	l, ok := k.World.Home.State().Lights[slot]
	return l.Lit, ok && l.OK
}
