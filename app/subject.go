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
	"encoding/json"
	"fmt"
	stdlog "log"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-core/world"
	"github.com/nina-ai-dev/nina-live/homedomain"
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

// providersDiscovered: each of her providers' home as the world takes it: the one it told itself (its `home`, step
// 6), else its device list read as one (discoveredOf: a provider that does not tell it yet). fresh: each asked again
// now (a rediscovery), else as its last discovery found it. A provider not reached is left out: the world keeps what
// it last said of it.
func providersDiscovered(homes []*remoteHome) func(context.Context, bool) []*semhome.Discovered {
	return func(ctx context.Context, fresh bool) []*semhome.Discovered {
		var out []*semhome.Discovered
		fresh = fresh && !(len(homes) > 0 && homes[0].takeFound())
		for _, h := range homes {
			if fresh {
				h.fetchHome(ctx)
			}
			h.mu.Lock()
			found, home, ok := h.found, h.foundHome, h.foundOK
			h.mu.Unlock()
			if !ok {
				continue
			}
			if d := toldHome(h.name, home); d != nil {
				out = append(out, d)
				continue
			}
			d, _ := discoveredOf(h.name, found)
			out = append(out, d)
		}
		return out
	}
}

// toldHome: a provider's own `home` as the world's discovered event, under its name in her configuration (nil: it
// told none).
func toldHome(source string, home json.RawMessage) *semhome.Discovered {
	if len(home) == 0 || string(home) == "null" {
		return nil
	}
	var d semhome.Discovered
	if err := json.Unmarshal(home, &d); err != nil {
		stdlog.Printf("home: %s's home: %v", source, err)
		return nil
	}
	d.Source = source
	return &d
}

// fetchHome: its discovery asked again, for its home only (the slot model's map it answers too is not taken here).
func (h *remoteHome) fetchHome(ctx context.Context) {
	if err := h.ready(ctx); err != nil {
		stdlog.Printf("home: %s: %v", h.name, err)
		return
	}
	var d struct {
		Devices []homeDevice    `json:"devices"`
		Home    json.RawMessage `json:"home"`
		Kinds   []foundKind     `json:"kinds"`
	}
	if err := h.call(ctx, homeToolPrefix+"discover", map[string]any{}, &d); err != nil {
		stdlog.Printf("home: %s: its discovery again: %v", h.name, err)
		h.mu.Lock()
		h.foundOK = false
		h.mu.Unlock()
		return
	}
	h.setFound(d.Devices, d.Home, d.Kinds)
}

// setFound: what its discovery found, kept for her home and her world, and its devices' kinds declared by their
// labels (adapterport.go declareFound): a deed of its tools that depends on a device's kind is then that kind's.
func (h *remoteHome) setFound(devices []homeDevice, home json.RawMessage, kinds []foundKind) {
	h.mu.Lock()
	h.found, h.foundHome, h.foundKinds, h.foundOK = devices, home, kinds, true
	h.mu.Unlock()
	declareFound(h.name, kinds, stdlog.Printf)
}

// rediscoveries: the channel its providers' asks come on (the first's; a further provider's go to it).
func (h *remoteHome) rediscoveries() <-chan string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rediscover == nil {
		h.rediscover = make(chan string, 8)
	}
	return h.rediscover
}

// ask: its home to be discovered again (name: the provider that asks). Never waits: an ask while one waits is the same.
func (h *remoteHome) ask(name string) {
	root := h
	if h.first != nil {
		root = h.first
	}
	root.mu.Lock()
	c := root.rediscover
	root.mu.Unlock()
	if c == nil {
		return
	}
	select {
	case c <- name:
	default:
	}
}

// asked: the same, from its own process's new start.
func (h *remoteHome) asked(name string) { h.ask(name) }

// homeOf is her world's home (nil: no world, or a world about something else).
func homeOf(w *world.World) *semhome.Home {
	if w == nil {
		return nil
	}
	if d, ok := w.Dom.(*homedomain.Domain); ok {
		return d.Home
	}
	return nil
}
