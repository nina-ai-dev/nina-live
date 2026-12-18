package app

// Her home from several providers (the user, 2026-12-05: "the Nina persona keeps abstract interfaces which those
// plugins fill in as data providers"). The home is hers: its map (rooms and devices under
// their names for the rules, with their words), her world built over it, her rules' commands. Every listed plugin that declares
// home: true provides some of it. The first is the map's own (Home Assistant's discovery: its areas, lights, units);
// each further one brings its devices, which join the map:
//
//	nina_home_discover {prev, overrides (JSON)} → {devices: [{kind, entity, name, room, temperature, humidity}], summary}
//	nina_home_do       {kind, role, op, value, entity} → {ok}
//
// A device's room is a word (the room the person gave it): the map's room of that name or word, else a new
// room named so. A light takes a new name (its own again when the last map had it); a thermometer is
// its room's unless the room has one already. Each entry it brings carries its provider (source), so her rules'
// commands to it go to that provider (homeRouter), and a provider that cannot be reached at her start keeps its
// entries from the last map. Its readings come as any home's do: home_event (a semantic-world home event) to her
// world, under the entities it gave.

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// homeDevice is one device a provider brings to her home's map.
type homeDevice struct {
	Kind        string `json:"kind"` // light | thermometer | unit (a ventilation unit: its prefix names its entities)
	Entity      string `json:"entity"`
	Name        string `json:"name"`
	Room        string `json:"room"`
	Temperature string `json:"temperature"`
	Humidity    string `json:"humidity"`
	// Prefix: a unit's entities are fan.<prefix>_supply_fan, fan.<prefix>_extract_fan, switch.<prefix>_heater,
	// switch.<prefix>_winter, sensor.<prefix>_outside_temperature (the world's ventilation unit, its readings)
	Prefix string `json:"prefix"`
}

// mergeHome adds a provider's devices to the map (its JSON, every member kept as it is), and says what it did.
// prev: the last map, for slots and, when devices is nil (the provider not reached), its entries carried over.
func mergeHome(m map[string]any, prev map[string]any, source string, devices []homeDevice, reached bool) []string {
	var notes []string
	obj := func(m map[string]any, k string) map[string]any {
		o, _ := m[k].(map[string]any)
		if o == nil {
			o = map[string]any{}
			if m != nil {
				m[k] = o
			}
		}
		return o
	}
	rooms, lights, therms := obj(m, "rooms"), obj(m, "lights"), obj(m, "thermometers")
	if !reached { // its entries from the last map, and their rooms
		pr := obj(prev, "rooms")
		carry := func(slot string) {
			if _, ok := rooms[slot]; !ok && pr[slot] != nil {
				rooms[slot] = pr[slot]
			}
		}
		for k, v := range obj(prev, "lights") {
			if e, _ := v.(map[string]any); e != nil && e["source"] == source {
				if _, taken := lights[k]; !taken {
					lights[k] = e
					carry(fmt.Sprint(e["room"]))
				}
			}
		}
		for k, v := range obj(prev, "thermometers") {
			if e, _ := v.(map[string]any); e != nil && e["source"] == source {
				if _, taken := therms[k]; !taken {
					therms[k] = e
					carry(k)
				}
			}
		}
		return []string{source + ": not reached; its devices as the last map had them"}
	}
	// reached: what it brings now is all of its. Its entries the map started with (a devices-only provider's map is
	// the last one) go first, so a device it moved to another room is not also left in the old one (the user,
	// 2026-12-18: the T&H sensor moved from the kitchen to the living room read in both). Their slots come back
	// from the last map below, by entity or prefix. Every kind of device the map has: an entry names its source.
	for _, member := range m {
		es, _ := member.(map[string]any)
		for slot, v := range es {
			if e, _ := v.(map[string]any); e != nil && e["source"] == source {
				delete(es, slot)
			}
		}
	}
	room := func(word string) string {
		w := strings.ToLower(strings.TrimSpace(word))
		if w == "" {
			return ""
		}
		for _, k := range sortedKeys(rooms) {
			r, _ := rooms[k].(map[string]any)
			if strings.EqualFold(fmt.Sprint(r["name"]), w) {
				return k
			}
			ws, _ := r["words"].([]any)
			for _, x := range ws {
				if strings.EqualFold(fmt.Sprint(x), w) {
					return k
				}
			}
		}
		pr := obj(prev, "rooms") // a room of its own the last map gave a slot
		for k, v := range pr {
			if r, _ := v.(map[string]any); r != nil && strings.EqualFold(fmt.Sprint(r["name"]), w) {
				if _, taken := rooms[k]; !taken {
					rooms[k] = r
					return k
				}
			}
		}
		k := newName(rooms, "r")
		rooms[k] = map[string]any{"name": w, "words": []any{w}}
		notes = append(notes, fmt.Sprintf("%s: a room %q (%s)", source, w, k))
		return k
	}
	for _, d := range devices {
		r := room(d.Room)
		switch {
		case d.Room == "":
			notes = append(notes, fmt.Sprintf("%s: %s has no room (the person names it on its card)", source, d.Name))
		case d.Kind == "light" && d.Entity != "":
			slot := ""
			for k, v := range lights {
				if e, _ := v.(map[string]any); e != nil && fmt.Sprint(e["entity"]) == d.Entity {
					slot = k
				}
			}
			if slot == "" {
				for k, v := range obj(prev, "lights") {
					if e, _ := v.(map[string]any); e != nil && fmt.Sprint(e["entity"]) == d.Entity && lights[k] == nil {
						slot = k
					}
				}
			}
			if slot == "" {
				slot = newName(lights, "l")
			}
			name := strings.ToLower(fmt.Sprint(obj(rooms, r)["name"]))
			words := []any{name + " light", name + " lamp"}
			if n := strings.ToLower(strings.TrimSpace(d.Name)); n != "" && n != name {
				words = append([]any{n}, words...)
			}
			lights[slot] = map[string]any{"room": r, "words": words, "entity": d.Entity, "source": source}
			notes = append(notes, fmt.Sprintf("%s: %s %s (%s)", source, slot, d.Entity, name))
		case d.Kind == "unit" && d.Prefix != "":
			// a ventilation unit (the user, 2026-12-06: the Prana units through their own plugin, Home Assistant's off):
			// its slot again (its prefix), else the slot of the unit in its room (one unit to a room: the one a
			// provider no longer brings gives way), else a free one
			units := obj(m, "units")
			slot := ""
			for k, v := range units {
				if e, _ := v.(map[string]any); e != nil && fmt.Sprint(e["prefix"]) == d.Prefix {
					slot = k
				}
			}
			if slot == "" { // its slot in the last map
				for k, v := range obj(prev, "units") {
					if e, _ := v.(map[string]any); e != nil && fmt.Sprint(e["prefix"]) == d.Prefix && units[k] == nil {
						slot = k
					}
				}
			}
			if slot == "" {
				for k, v := range units {
					if e, _ := v.(map[string]any); e != nil && fmt.Sprint(e["room"]) == r && e["source"] != source {
						slot = k
					}
				}
			}
			if slot == "" {
				slot = newName(units, "u")
			}
			name := strings.ToLower(fmt.Sprint(obj(rooms, r)["name"]))
			words := []any{name + " ventilation", name + " vent", name + " fan", name + " recuperator"}
			if n := strings.ToLower(strings.TrimSpace(d.Name)); n != "" && n != name {
				words = append([]any{n + " ventilation", n}, words...)
			}
			units[slot] = map[string]any{"room": r, "words": words, "prefix": d.Prefix, "source": source}
			notes = append(notes, fmt.Sprintf("%s: %s %s (%s)", source, slot, d.Prefix, name))
		case d.Kind == "thermometer" && d.Temperature != "":
			if e, _ := therms[r].(map[string]any); e != nil && e["source"] != source {
				notes = append(notes, fmt.Sprintf("%s: %s: the %s has a thermometer already (%v)", source, d.Name, d.Room, e["temperature"]))
				continue
			}
			therms[r] = map[string]any{"temperature": d.Temperature, "humidity": d.Humidity, "source": source}
			notes = append(notes, fmt.Sprintf("%s: thermometer %s (%s)", source, d.Temperature, d.Room))
		}
	}
	return notes
}

// devicesOnlyMap: a provider of devices only (Prana, Tuya: no map of its own): its devices join the last map (the
// catalog's at first), each naming it as its source. The map itself is not its: the catalog's entries and those of
// providers not reached now are no plugin's of its, so the map names no provider of its own (one a last map named is
// dropped). Before (71ec003) the first provider was the map's, and the Prana units of the catalog's map read as Tuya's
// while Tuya was down (the user, 2026-12-11: "recuperators are on prana plugin, fix the merge attribution").
func devicesOnlyMap(prev []byte, name string, devices []homeDevice, unnamed any) (json.RawMessage, []string) {
	var m, pm map[string]any
	if json.Unmarshal(prev, &m) != nil || m == nil {
		m = map[string]any{}
	}
	json.Unmarshal(prev, &pm)
	delete(m, "provider")
	notes := mergeHome(m, pm, name, devices, true)
	withUnnamed(m, unnamed)
	b, _ := json.MarshalIndent(m, "", "  ")
	return b, notes
}

// withUnnamed: a map begun from a provider's devices alone (premises whose root has no map of its own: the office) takes
// the unnamed words of her catalog's map (catalogUnnamed): "the light" names the place's one light, or asks which
// room where it has more. Without them "turn on the light" in a studio with one light was refused (the office
// harness, 2026-12-09). A map that has its own keeps them.
func withUnnamed(m map[string]any, unnamed any) {
	if _, ok := m["unnamed"]; !ok && m != nil && unnamed != nil {
		m["unnamed"] = unnamed
	}
}

// catalogUnnamed: the unnamed words of her catalog's map (the deployment's own root, before a binding replaced it);
// nil when it has none.
func catalogUnnamed(c Config) any {
	root := c.Home.Catalog
	if root == "" {
		root = c.Home.Root
	}
	b, err := os.ReadFile(filepath.Join(Expand(root), "world", "home.map.json"))
	if err != nil {
		return nil
	}
	var m struct {
		Unnamed json.RawMessage `json:"unnamed"`
	}
	if json.Unmarshal(b, &m) != nil || len(m.Unnamed) == 0 {
		return nil
	}
	var u any
	if json.Unmarshal(m.Unnamed, &u) != nil {
		return nil
	}
	return u
}

func newName(m map[string]any, prefix string) string {
	for i := 1; ; i++ {
		if k := fmt.Sprintf("%s%d", prefix, i); m[k] == nil {
			return k
		}
	}
}

// discoverDevices: a further provider's devices (nil, false: not reached).
func (h *remoteHome) discoverDevices(ctx context.Context, prev, ov []byte) ([]homeDevice, string, bool) {
	if err := h.ready(ctx); err != nil {
		stdlog.Printf("home: %s: %v", h.name, err)
		return nil, "", false
	}
	var d struct {
		Devices []homeDevice    `json:"devices"`
		Summary string          `json:"summary"`
		Home    json.RawMessage `json:"home"`
		Kinds   []foundKind     `json:"kinds"`
	}
	if err := h.call(ctx, homeToolPrefix+"discover", map[string]any{"prev": string(prev), "overrides": string(ov)}, &d); err != nil {
		stdlog.Printf("home: %v", err)
		return nil, "", false
	}
	h.setFound(d.Devices, d.Home, d.Kinds)
	return d.Devices, d.Summary, true
}

// withProviders: the first provider's map with the others' devices. Its owners: a light's slot → its provider.
func withProviders(ctx context.Context, first json.RawMessage, prev []byte, ov []byte, more []*remoteHome) (json.RawMessage, []string, error) {
	var m, pm map[string]any
	if err := json.Unmarshal(first, &m); err != nil || m == nil {
		return nil, nil, fmt.Errorf("its map: %v", err)
	}
	json.Unmarshal(prev, &pm)
	var notes []string
	for _, h := range more {
		ds, sum, ok := h.discoverDevices(ctx, prev, ov)
		notes = append(notes, mergeHome(m, pm, h.name, ds, ok)...)
		if sum != "" {
			notes = append(notes, h.name+": "+sum)
		}
	}
	b, err := json.MarshalIndent(m, "", "  ")
	return b, notes, err
}

// owners: each light's and unit's slot → its provider and its entity (a unit's: its prefix), from a map's sources
// ("" the first's).
func owners(mapJSON []byte) map[string]string {
	var m struct {
		Lights map[string]struct {
			Source string `json:"source"`
			Entity string `json:"entity"`
		} `json:"lights"`
		Units map[string]struct {
			Source string `json:"source"`
			Prefix string `json:"prefix"`
		} `json:"units"`
	}
	json.Unmarshal(mapJSON, &m)
	o := map[string]string{}
	for k, l := range m.Lights {
		if l.Source != "" {
			o[k] = l.Source + "\x00" + l.Entity
		}
	}
	for k, u := range m.Units {
		if u.Source != "" {
			o[k] = u.Source + "\x00" + u.Prefix
		}
	}
	return o
}

// homeRouter: her rules' commands, each to the provider of its device (the first's otherwise).
type homeRouter struct {
	first metishome.Device
	by    map[string]*remoteHome // provider name → it
	owner map[string]string      // light or unit slot → provider \x00 entity (a unit's: its prefix)
}

func (r homeRouter) Do(kind, role, op string, value any) bool {
	if o, ok := r.owner[role]; ok && (kind == "light" || kind == "unit") {
		name, entity, _ := strings.Cut(o, "\x00")
		if h := r.by[name]; h != nil {
			ctx, cancel := callCtx()
			defer cancel()
			var a struct {
				OK bool `json:"ok"`
			}
			if err := h.call(ctx, homeToolPrefix+"do", map[string]any{"kind": kind, "role": role, "op": op, "value": value, "entity": entity}, &a); err != nil {
				stdlog.Printf("home: %v", err)
				return false
			}
			return a.OK
		}
	}
	if r.first == nil {
		return false
	}
	return r.first.Do(kind, role, op, value)
}

// roomVent is a room's ventilation unit in her rooms' answer.
type roomVent struct {
	Unit   string `json:"unit"`
	Power  string `json:"power"`            // on | off
	Preset string `json:"preset,omitempty"` // normal | night | boost
}

// homeRoom is one of her rooms as she knows it now: her rooms' answer to a plugin (askHome rooms) and her Sensors
// card's rows (sensorRooms).
type homeRoom struct {
	Slot        string   `json:"slot"`
	Name        string   `json:"name"`
	Words       []string `json:"words"`
	Temperature *float64 `json:"temperature,omitempty"`
	Humidity    *float64 `json:"humidity,omitempty"`
	// Ventilation: the room's ventilation unit as her world believes it now (power on|off, preset normal|night|
	// boost), for a card that shows her rooms (the user, 2026-12-06: the ventilation on her Sensors card beside
	// the thermometers); none when the room has no unit or her world is not sure of it
	Ventilation *roomVent `json:"ventilation,omitempty"`
	// in her map: a thermometer (a provider's temperature or humidity sensor), a ventilation unit (not in the
	// plugins' answer: her Sensors card's, sensorRooms)
	thermometer, unit bool
}

// homeRooms is her home's rooms (its map at path, in slot order) with what her world knows of each now (a reading
// her world is no longer sure of left out); w nil: the map's alone.
func homeRooms(w *semhome.Home, path string) ([]homeRoom, error) {
	var m struct {
		Rooms map[string]struct {
			Name  string   `json:"name"`
			Words []string `json:"words"`
		} `json:"rooms"`
		Units map[string]struct {
			Room string `json:"room"`
		} `json:"units"`
		Thermometers map[string]json.RawMessage `json:"thermometers"` // room → {temperature, humidity} | null
	}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		return nil, fmt.Errorf("her home's map: %v", err)
	}
	out := []homeRoom{}
	if w != nil {
		w.W.Lock()
		defer w.W.Unlock()
	}
	for _, k := range sortedKeys(m.Rooms) {
		r := homeRoom{Slot: k, Name: m.Rooms[k].Name, Words: m.Rooms[k].Words}
		var th struct{ Temperature, Humidity string }
		if json.Unmarshal(m.Thermometers[k], &th) == nil && (th.Temperature != "" || th.Humidity != "") {
			r.thermometer = true
		}
		if w != nil {
			for name, at := range map[string]**float64{"temperature": &r.Temperature, "humidity": &r.Humidity} {
				if v := w.W.Var(k, name); v != nil && v.G.Known && !v.Unsure {
					x := math.Round(v.G.Mean*10) / 10
					*at = &x
				}
			}
		}
		for _, u := range sortedKeys(m.Units) {
			if m.Units[u].Room != k {
				continue
			}
			r.unit = true
			if w == nil {
				break
			}
			if pw := w.W.Var(u, "power"); pw != nil && !pw.Unsure {
				if v, p := pw.Top(); v != "" && p >= 0.6 {
					vent := &roomVent{Unit: u, Power: v}
					if pr := w.W.Var(u, "preset"); v == "on" && pr != nil && !pr.Unsure { // a stopped unit's mode is no news
						if pv, pp := pr.Top(); pv != "" && pp >= 0.6 {
							vent.Preset = pv
						}
					}
					r.Ventilation = vent
				}
			}
			break
		}
		out = append(out, r)
	}
	return out, nil
}

// askHome answers a plugin's question about her home (wasmplug's home facility; ABI.md):
//
//	rooms      → [{slot, name, words, temperature, humidity, ventilation}]  her home's rooms (its map), with what her
//	             world knows of each now (a reading her world is no longer sure of left out)
//	entry ID   → the world's entry: {id, kind, name, in, attrs, vars}
func (p *procs) askHome(q string) ([]byte, error) {
	verb, arg, _ := strings.Cut(strings.TrimSpace(q), " ")
	var w *semhome.Home
	if p.world != nil {
		w = p.world.Home
	}
	switch verb {
	case "rooms":
		rs, err := homeRooms(w, os.Getenv("METIS_HOME_MAP"))
		if err != nil {
			return nil, err
		}
		return json.Marshal(rs)
	case "entry":
		if w == nil {
			return nil, fmt.Errorf("her world is not open yet")
		}
		w.W.Lock()
		defer w.W.Unlock()
		e := w.W.Entries[arg]
		if e == nil {
			return nil, fmt.Errorf("no entry %q in her world", arg)
		}
		return json.Marshal(e)
	}
	return nil, fmt.Errorf("a question about her home: rooms, or entry ID")
}
