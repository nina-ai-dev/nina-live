package app

// Her premises' sensors (the maintainer, 2026-12-08: "add the plugins' sensors to the office; we have two sensors in
// the office, they should work"). Premises whose map is fixed (binds.map: a file of the plugin, the office's
// world/office.map.json) are never discovered: her home's providers were never asked what they have (homes.go), so a
// provider's thermometer never joined her map, and her world drops a reading of an entity its map does not name.
//
// Now, at her start, every home provider is asked (nina_home_discover), and its sensors join a copy of the premises'
// map, beside her log (premises.map.json): the map she reads, her world's and her rules' host's ($METIS_HOME_MAP),
// her rooms' answer. The plugin's own file stays as it is (it is public: it names no device of anybody's). Only
// sensors join (a thermometer: its temperature and humidity, read-only sensor.… entities); a light, a unit, anything
// a command reaches, never: the premises' map says what she may act on, and a provider brings no deed to it.
//
// A sensor's room: the premises' room of its word (its slot, name or one of its words); a word the premises do not
// have, the premises' room when they have exactly one (the office: its studio hall); with several, it joins none (her
// log says so: the person names it as one of them on its card). A sensor with no room joins none, as at home (the
// person gives it one on its card; its provider gives no reading of it before). Several sensors in one room: the
// first is the room's thermometer, the others its more (world/more.go): her world reads them all as the room's.
// A provider not reached at her start keeps its sensors as the last copy had them.

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// premisesFixedMap: her premises' map is a file of theirs (a composition's binding with binds.map, not discover).
func premisesFixedMap(c Config) bool {
	return c.Home.Composed && c.Home.Map != "" && !c.Home.Discover
}

// premisesSensorsPath: the premises' map with the providers' sensors, beside her log.
func premisesSensorsPath(c Config) string {
	return filepath.Join(filepath.Dir(Expand(c.Log)), "premises.map.json")
}

// premisesMap: the map she reads in New: the copy with the providers' sensors when her home's providers made one at
// this start (WithHome), else the premises' own.
func premisesMap(c Config, b Backends) string {
	if !premisesFixedMap(c) || b.homeProcs == nil || b.homeProcs.home == nil {
		return c.Home.Map
	}
	h := b.homeProcs.home
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.mapPath == premisesSensorsPath(c) {
		return h.mapPath
	}
	return c.Home.Map
}

// providerSensors: what one provider brought (reached false: not reached, its sensors from the last copy).
type providerSensors struct {
	source  string
	devices []homeDevice
	reached bool
}

// withPremisesSensors: the premises' map at fixed with every provider's sensors (h, the first, then the others),
// written beside her log; its path. The last copy's entries stay for a provider not reached.
func (h *remoteHome) withPremisesSensors(ctx context.Context, c Config, fixed string) (string, error) {
	mb, err := os.ReadFile(fixed)
	if err != nil {
		return fixed, err
	}
	var m map[string]any
	if err := json.Unmarshal(mb, &m); err != nil || m == nil {
		return fixed, fmt.Errorf("the premises' map %s: %v", fixed, err)
	}
	path := premisesSensorsPath(c)
	prevB, _ := os.ReadFile(path)
	var prev map[string]any
	json.Unmarshal(prevB, &prev)
	if prevB == nil {
		prevB = mb
	}
	var found []providerSensors
	for _, p := range append([]*remoteHome{h}, h.more...) {
		ds, _, ok := p.discoverDevices(ctx, prevB, nil)
		found = append(found, providerSensors{p.name, ds, ok})
	}
	notes := sensorsOnto(m, prev, found)
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fixed, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fixed, err
	}
	if err := writeIfChanged(path, b); err != nil {
		return fixed, err
	}
	for _, n := range notes {
		stdlog.Printf("premises: %s", n)
	}
	return path, nil
}

// sensorsOnto puts the providers' sensors onto m (the premises' map, its JSON), and says what it did. prev: the last
// copy, for a provider not reached.
func sensorsOnto(m map[string]any, prev map[string]any, found []providerSensors) []string {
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
	rooms, therms := obj(m, "rooms"), obj(m, "thermometers")
	var notes []string
	byRoom := map[string][]map[string]any{} // room slot → its thermometers, the premises' own first
	seen := map[string]bool{}               // temperature entities joined
	add := func(r string, e map[string]any) {
		t := fmt.Sprint(e["temperature"])
		if seen[t] {
			return
		}
		seen[t] = true
		byRoom[r] = append(byRoom[r], e)
	}
	for _, r := range sortedKeys(rooms) { // the premises' own, written in their map
		e, _ := therms[r].(map[string]any)
		if t, _ := e["temperature"].(string); t == "" {
			continue
		}
		more, _ := e["more"].([]any)
		for _, x := range append([]any{e}, more...) {
			if x, _ := x.(map[string]any); x != nil {
				if t, _ := x["temperature"].(string); t != "" {
					add(r, x)
				}
			}
		}
	}
	for _, f := range found {
		if !f.reached { // its sensors as the last copy had them, in the rooms the premises still have
			pt := obj(prev, "thermometers")
			for _, r := range sortedKeys(pt) {
				e, _ := pt[r].(map[string]any)
				if e == nil || rooms[r] == nil {
					continue
				}
				more, _ := e["more"].([]any)
				for _, x := range append([]any{e}, more...) {
					if x, _ := x.(map[string]any); x != nil && x["source"] == f.source {
						add(r, map[string]any{"temperature": x["temperature"], "humidity": x["humidity"], "source": f.source})
					}
				}
			}
			notes = append(notes, f.source+": not reached; its sensors as the last map had them")
			continue
		}
		ds := append([]homeDevice(nil), f.devices...)
		sort.SliceStable(ds, func(i, j int) bool { return ds[i].Temperature < ds[j].Temperature })
		for _, d := range ds {
			if !isSensor(d) {
				if d.Kind != "thermometer" {
					notes = append(notes, fmt.Sprintf("%s: %s (%s) not joined: the premises' map is fixed, only sensors join it", f.source, d.Name, d.Kind))
				} else {
					notes = append(notes, fmt.Sprintf("%s: %s not joined: not a sensor's reading (%q, %q)", f.source, d.Name, d.Temperature, d.Humidity))
				}
				continue
			}
			if strings.TrimSpace(d.Room) == "" {
				notes = append(notes, fmt.Sprintf("%s: %s has no room (the person names it on its card)", f.source, d.Name))
				continue
			}
			r := premisesRoom(rooms, d.Room)
			if r == "" {
				notes = append(notes, fmt.Sprintf("%s: %s not joined: the premises have no room %q (%d rooms: the person names it as one of them on its card)", f.source, d.Name, d.Room, len(rooms)))
				continue
			}
			add(r, map[string]any{"temperature": d.Temperature, "humidity": d.Humidity, "source": f.source})
			notes = append(notes, fmt.Sprintf("%s: thermometer %s (%s, its room %q)", f.source, d.Temperature, r, d.Room))
		}
	}
	for _, r := range sortedKeys(byRoom) {
		es := byRoom[r]
		first := map[string]any{}
		for k, v := range es[0] {
			if k != "more" {
				first[k] = v
			}
		}
		var more []any
		for _, e := range es[1:] {
			o := map[string]any{}
			for k, v := range e {
				if k != "more" {
					o[k] = v
				}
			}
			if s, _ := first["humidity"].(string); s == "" { // the room's humidity from the first that reads one
				if hu, _ := o["humidity"].(string); hu != "" {
					first["humidity"], o["humidity"] = hu, ""
				}
			}
			more = append(more, o)
		}
		if len(more) > 0 {
			first["more"] = more
		}
		therms[r] = first
	}
	return notes
}

// isSensor: a provider's device that only reads (a thermometer whose readings are sensor.… entities).
func isSensor(d homeDevice) bool {
	return d.Kind == "thermometer" && strings.HasPrefix(d.Temperature, "sensor.") &&
		(d.Humidity == "" || strings.HasPrefix(d.Humidity, "sensor."))
}

// premisesRoom: the premises' room of a word (its slot, its name or one of its words), else their only room ("": they
// have several, or none).
func premisesRoom(rooms map[string]any, word string) string {
	w := strings.TrimSpace(word)
	for _, k := range sortedKeys(rooms) {
		r, _ := rooms[k].(map[string]any)
		if strings.EqualFold(k, w) || strings.EqualFold(fmt.Sprint(r["name"]), w) {
			return k
		}
		ws, _ := r["words"].([]any)
		for _, x := range ws {
			if strings.EqualFold(fmt.Sprint(x), w) {
				return k
			}
		}
	}
	if len(rooms) == 1 {
		for k := range rooms {
			return k
		}
	}
	return ""
}
