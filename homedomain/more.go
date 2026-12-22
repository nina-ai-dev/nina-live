package homedomain

import (
	"encoding/json"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// A room's further thermometers (the maintainer, 2026-12-08, "we have two sensors in the office, they should work";
// a map's own, written by hand: app/premises_sensors.go, which wrote them for fixed premises, went with Office
// Worker 0.4.0 on top of the home, 2026-12-09). The semantic world reads one thermometer a room (the map's
// thermometers: room → {temperature, humidity}); a room with more of them lists the others in its entry, under more:
//
//	"thermometers": {"hall": {"temperature": "sensor.a_temperature", "humidity": "sensor.a_humidity",
//	                          "more": [{"temperature": "sensor.b_temperature", "humidity": "sensor.b_humidity"}]}}
//
// and their readings are read as the room's thermometer's: the room's filter takes them all, so two sensors in one
// room both tell its temperature and humidity (a reading far from the others' is refused as an outlier, as one
// thermometer's is). Her log keeps each reading under its own entity; it is read as the room's when it is applied,
// at her start's replay too (another map: read as that map says).

// moreThermometers: each further thermometer's entity → its room's thermometer's (temperature to temperature,
// humidity to humidity), from a map's JSON; nil when no room has more than one.
func moreThermometers(mapJSON []byte) map[string]string {
	type therm struct {
		Temperature string `json:"temperature"`
		Humidity    string `json:"humidity"`
	}
	var m struct {
		Thermometers map[string]json.RawMessage `json:"thermometers"` // a room's, or a note ("_note": a string)
	}
	if json.Unmarshal(mapJSON, &m) != nil {
		return nil
	}
	var as map[string]string
	for _, raw := range m.Thermometers {
		var t *struct {
			therm
			More []therm `json:"more"`
		}
		if json.Unmarshal(raw, &t) != nil || t == nil || t.Temperature == "" { // a note, or a room with none
			continue
		}
		for _, o := range t.More {
			for _, x := range [][2]string{{o.Temperature, t.Temperature}, {o.Humidity, t.Humidity}} {
				if x[0] == "" || x[1] == "" || x[0] == x[1] {
					continue
				}
				if as == nil {
					as = map[string]string{}
				}
				as[x[0]] = x[1]
			}
		}
	}
	return as
}

// asRoom: an event as the world reads it (a further thermometer's reading as its room's thermometer's).
func asRoom(more map[string]string, ev semhome.Event) semhome.Event {
	if ev.HA == nil || more == nil {
		return ev
	}
	if to, ok := more[ev.HA.EntityID]; ok {
		st := *ev.HA
		st.EntityID = to
		ev.HA = &st
	}
	return ev
}
