package core

import (
	"slices"
	"sort"

	"github.com/nina-ai-dev/nina-live/world"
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
	p, ok := k.World.Places()
	if !ok {
		return ""
	}
	rooms := map[string]world.Place{}
	for _, r := range p.Places() {
		rooms[r.ID] = r
	}
	var slots []string
	for _, l := range p.Fixtures("light") {
		r := rooms[l.Place]
		if l.Place == room || r.Name == room || slices.Contains(r.Words, room) {
			slots = append(slots, l.Slot)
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
	p, _ := k.World.Places()
	return p.Lit(slot)
}
