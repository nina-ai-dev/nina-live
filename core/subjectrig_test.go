package core

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// mapProvider is the rig's home provider, as a deployed one is (app/subject.go: a provider tells the world the home it
// found and carries the world's orders): its map's lights are the home it found (a light with no entity gets a
// synthetic one), and an order goes to the rig's device as the slot model's command (kind, role, op), its state read
// back into the world a moment later, as Home Assistant would report it. HOME-MODEL.md §10 step 7: her lights are
// the subject package `devices`, which acts only on what the world was told.
type mapProvider struct {
	found  *semhome.Discovered   // every light, whoever found it (the rig's own: no source)
	by     []*semhome.Discovered // one discovery a provider: the map's lights by their source ("rig": none)
	role   map[string]string     // entity → the map's light role (l1, l2)
	device func() metishome.Device
	core   **Core
	mu     sync.Mutex
	off    []string // the map's roles an order turned off, in order
}

// turnedOff: the map's roles its orders turned off so far.
func (p *mapProvider) turnedOff() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.off)
}

func newMapProvider(path string, device func() metishome.Device, core **Core) *mapProvider {
	p := &mapProvider{found: &semhome.Discovered{Source: "rig"}, role: map[string]string{}, device: device, core: core}
	m, err := semhome.LoadMap(path)
	if err != nil {
		return p
	}
	rooms := make([]string, 0, len(m.Rooms))
	for id := range m.Rooms {
		rooms = append(rooms, id)
	}
	sort.Strings(rooms)
	for _, id := range rooms {
		r := m.Rooms[id]
		p.found.Rooms = append(p.found.Rooms, semhome.DRoom{UID: id, Name: r.Name, Words: r.Words})
	}
	lights := make([]string, 0, len(m.Lights))
	for id := range m.Lights {
		lights = append(lights, id)
	}
	sort.Strings(lights)
	onoff := map[string]map[string]string{"power": {"off": "off", "*": "on"}}
	for _, id := range lights {
		l := m.Lights[id]
		entity := "light.rig_" + id
		if l.Entity != nil && *l.Entity != "" {
			entity = *l.Entity
		}
		name := id
		if len(l.Words) > 0 {
			name = l.Words[0]
		}
		p.role[entity] = id
		dev := semhome.DDevice{UID: entity, Name: name, Room: l.Room, Kind: "light", Entity: entity, Can: []string{"power"},
			Read: onoff, Words: l.Words}
		p.found.Devices = append(p.found.Devices, dev)
		src := l.Source
		if src == "" {
			src = "rig"
		}
		i := slices.IndexFunc(p.by, func(d *semhome.Discovered) bool { return d.Source == src })
		if i < 0 {
			p.by = append(p.by, &semhome.Discovered{Source: src, Rooms: p.found.Rooms})
			i = len(p.by) - 1
		}
		p.by[i].Devices = append(p.by[i].Devices, dev)
	}
	return p
}

func (p *mapProvider) Discovered(context.Context, bool) []*semhome.Discovered {
	return p.by
}

func (p *mapProvider) Carry(o semhome.Order) error {
	op := map[string]string{"turn_on": "on", "turn_off": "off"}[o.Act]
	role := p.role[o.Entity]
	if role == "" {
		role = strings.TrimPrefix(o.Entity, "light.")
	}
	if op == "off" {
		p.mu.Lock()
		p.off = append(p.off, role)
		p.mu.Unlock()
	}
	if d := p.device(); d != nil && !d.Do(o.Kind, role, op, o.Value) {
		return context.DeadlineExceeded
	}
	if op == "" {
		return nil
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		if k := *p.core; k != nil {
			k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: o.Entity, State: op}}))
		}
	}()
	return nil
}
