package app

// Her home on the subject model (nina-narratives methodology/HOME-MODEL.md §10 step 5; metis-runtime metishome
// subject.go): a package whose rules name no device reads the home from the semantic world, as its providers found
// it, and its deeds' orders go to the provider of each device. EXPERIMENT: no composition of hers has a subject
// package yet (step 7); with none, nothing here is told to her world.
//
// The providers do not tell the world their home themselves yet (step 6). Until they do, each one's device list
// (nina_home_discover's devices: kind, entity, name, room, temperature, humidity) is read as its `discovered`
// event: a light is a device that is switched on and off; a thermometer is its room's temperature and humidity; a
// ventilation unit stays the slot model's (the world has no kind for its several entities yet). One event per
// provider: a discovery replaces only its own source's entries.

import (
	"context"
	"fmt"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// discoveredOf: a provider's devices as the world's discovered event takes them, and what it left out.
func discoveredOf(source string, devices []homeDevice) (*semhome.Discovered, []string) {
	d := &semhome.Discovered{Source: source}
	rooms := map[string]int{} // a room's word → its index in d.Rooms
	var left []string
	room := func(word string) string {
		w := strings.ToLower(strings.TrimSpace(word))
		if w == "" {
			return ""
		}
		if _, ok := rooms[w]; !ok {
			rooms[w] = len(d.Rooms)
			d.Rooms = append(d.Rooms, semhome.DRoom{UID: w, Name: word})
		}
		return w
	}
	onoff := map[string]map[string]string{"power": {"off": "off", "*": "on"}}
	for _, x := range devices {
		r := room(x.Room)
		switch {
		case x.Kind == "light" && x.Entity != "":
			name := strings.TrimSpace(x.Name)
			if name == "" {
				name = x.Entity
			}
			d.Devices = append(d.Devices, semhome.DDevice{UID: x.Entity, Name: name, Room: r, Kind: "light", Entity: x.Entity,
				Can: []string{"power"}, Read: onoff})
		case x.Kind == "thermometer" && x.Temperature != "" && r != "":
			rm := &d.Rooms[rooms[r]]
			if rm.Temperature == "" {
				rm.Temperature, rm.Humidity = x.Temperature, x.Humidity
			}
		default:
			left = append(left, fmt.Sprintf("%s: %s %s (no kind of the world's for it yet)", source, x.Kind, x.Name))
		}
	}
	return d, left
}

// orderOps: an order's act as nina_home_do's op (the slot model's words), beside the act itself.
var orderOps = map[string]string{"turn_on": "on", "turn_off": "off"}

// providerCarrier carries each of the world's orders to the provider that gave its device (its source): its
// nina_home_do with the order (act, entity, what, value) and, for a provider that knows only the slot model's
// commands, its op. An entry whose provider is not hers is nobody's: not carried (no first-provider fallback).
type providerCarrier struct{ by map[string]*remoteHome }

func (c providerCarrier) Carry(o semhome.Order) error {
	h := c.by[o.Source]
	if h == nil {
		return fmt.Errorf("no provider %q for %s", o.Source, o.Handle)
	}
	ctx, cancel := callCtx()
	defer cancel()
	var a struct {
		OK bool `json:"ok"`
	}
	args := map[string]any{"kind": o.Kind, "role": o.Handle, "entity": o.Entity, "act": o.Act, "op": orderOps[o.Act]}
	if o.What != "" {
		args["what"], args["value"] = o.What, o.Value
	}
	if err := h.call(ctx, homeToolPrefix+"do", args, &a); err != nil {
		return err
	}
	if !a.OK {
		return fmt.Errorf("%s did not take %s on %s", o.Source, o.Act, o.Entity)
	}
	return nil
}

var _ metishome.Carrier = providerCarrier{}

// providersDiscovered: what each of her providers found at its last discovery, as the world takes it.
func providersDiscovered(homes []*remoteHome) func(context.Context) []*semhome.Discovered {
	return func(context.Context) []*semhome.Discovered {
		var out []*semhome.Discovered
		for _, h := range homes {
			h.mu.Lock()
			found, ok := h.found, h.foundOK
			h.mu.Unlock()
			if !ok {
				continue // not reached: the world keeps what it last said
			}
			d, _ := discoveredOf(h.name, found)
			out = append(out, d)
		}
		return out
	}
}
