// fakeha: an invented Home Assistant for the office harness (office.sh FAKEHA=1): Home Assistant's REST API and
// websocket as nina-ha-plugin speaks them (its tests' fake, hamod/fake_test.go, standing alone), over an invented
// apartment (home.json: the plugin's discover/testdata apartment, with a hallway siren, an armed house alarm, the
// living room's window contact and its recuperator's outdoor sensor). No real device is behind any entity: a service
// call changes the entity's state here and is pushed to her as Home Assistant's state_changed is.
//
//	fakeha -addr 127.0.0.1:18893 -home home.json -token FILE
//
// A test's own routes (no token): GET /fake/log, every service call since the last read, as JSON lines;
// POST /fake/set {"entity","state","attributes"} puts a state (a reading) in place and pushes it.
// An alarm panel whose attributes say code_arm_required refuses an arm or disarm with no code (400), as Home
// Assistant's ServiceValidationError does.
package main

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type ha struct {
	mu       sync.Mutex
	token    string
	reg      map[string]any // config/{area,device,entity,floor}_registry/list
	states   []map[string]any
	calls    []string
	subs     map[*sub]bool
	location map[string]any
}

type sub struct {
	c  *websocket.Conn
	mu sync.Mutex
	id any
}

func (s *sub) send(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.c.WriteJSON(v)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18893", "where it listens (loopback only)")
	home := flag.String("home", "home.json", "the invented home: {registry: {areas, devices, entities}, states}")
	tokf := flag.String("token", "", "the file of the token it takes")
	flag.Parse()
	tok, err := os.ReadFile(*tokf)
	if err != nil {
		log.Fatal(err)
	}
	b, err := os.ReadFile(*home)
	if err != nil {
		log.Fatal(err)
	}
	f, err := newHA(b, strings.TrimSpace(string(tok)))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fakeha: %d entities on %s", len(f.states), *addr)
	log.Fatal(http.ListenAndServe(*addr, f))
}

// newHA: the invented home (home.json: {registry: {areas, devices, entities}, states}) behind a token.
func newHA(home []byte, token string) (*ha, error) {
	var h struct {
		Registry struct {
			Areas, Devices, Entities []any
		} `json:"registry"`
		States []map[string]any `json:"states"`
	}
	if err := json.Unmarshal(home, &h); err != nil {
		return nil, err
	}
	f := &ha{token: token, states: h.States, subs: map[*sub]bool{},
		reg: map[string]any{"config/area_registry/list": h.Registry.Areas, "config/device_registry/list": h.Registry.Devices,
			"config/entity_registry/list": h.Registry.Entities, "config/floor_registry/list": []any{}},
		location: map[string]any{"location_name": "Invented apartment", "latitude": 45.0, "longitude": 21.0, "elevation": 0.0,
			"time_zone": "Europe/Bucharest", "country": "RO", "language": "en", "currency": "EUR", "radius": 100.0,
			"version": "2026.12.1", "unit_system": map[string]any{"temperature": "°C", "length": "km"}}}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, s := range f.states {
		s["last_changed"], s["last_updated"] = now, now
		if s["attributes"] == nil {
			s["attributes"] = map[string]any{}
		}
	}
	return f, nil
}

func (f *ha) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/websocket":
		f.socket(w, r)
		return
	case "/fake/log":
		f.mu.Lock()
		c := f.calls
		f.calls = nil
		f.mu.Unlock()
		for _, l := range c {
			io.WriteString(w, l+"\n")
		}
		return
	case "/fake/set":
		var a struct {
			Entity     string         `json:"entity"`
			State      string         `json:"state"`
			Attributes map[string]any `json:"attributes"`
		}
		if json.NewDecoder(r.Body).Decode(&a) != nil || f.set(a.Entity, a.State, a.Attributes) == nil {
			http.Error(w, "no such entity", 404)
			return
		}
		io.WriteString(w, "set\n")
		return
	}
	body, _ := io.ReadAll(r.Body)
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		http.Error(w, "401: Unauthorized", 401)
		return
	}
	path := r.URL.Path
	switch {
	case r.Method == "GET" && path == "/api/":
		f.write(w, map[string]string{"message": "API running."})
	case r.Method == "GET" && path == "/api/config":
		f.write(w, f.location)
	case r.Method == "GET" && path == "/api/states":
		f.mu.Lock()
		f.write(w, f.states)
		f.mu.Unlock()
	case r.Method == "GET" && strings.HasPrefix(path, "/api/states/"):
		if s := f.get(strings.TrimPrefix(path, "/api/states/")); s != nil {
			f.mu.Lock()
			f.write(w, s)
			f.mu.Unlock()
			return
		}
		http.Error(w, `{"message":"Entity not found."}`, 404)
	case r.Method == "POST" && strings.HasPrefix(path, "/api/services/"):
		svc := strings.TrimPrefix(path, "/api/services/")
		f.mu.Lock()
		f.calls = append(f.calls, time.Now().Format("15:04:05")+" "+svc+" "+strings.TrimSpace(string(body)))
		f.mu.Unlock()
		log.Printf("call %s %s", svc, body)
		var a map[string]any
		json.Unmarshal(body, &a)
		code, why := f.serve(svc, a)
		if code != 200 {
			http.Error(w, `{"message":`+jsonq(why)+`}`, code)
			return
		}
		w.Write([]byte("[]"))
	default:
		http.Error(w, `{"message":"Not found"}`, 404)
	}
}

func jsonq(s string) string { b, _ := json.Marshal(s); return string(b) }

func (f *ha) write(w http.ResponseWriter, v any) {
	b, _ := json.Marshal(v)
	w.Write(b)
}

func (f *ha) get(id string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.states {
		if s["entity_id"] == id {
			return s
		}
	}
	return nil
}

// set puts an entity's state (and attributes over its own) in place and pushes state_changed to every subscriber.
func (f *ha) set(id, state string, attrs map[string]any) map[string]any {
	s := f.get(id)
	if s == nil {
		return nil
	}
	f.mu.Lock()
	old := clone(s)
	if state != "" {
		s["state"] = state
	}
	a, _ := s["attributes"].(map[string]any)
	for k, v := range attrs {
		if v == nil {
			delete(a, k)
		} else {
			a[k] = v
		}
	}
	t := time.Now().UTC().Format(time.RFC3339Nano)
	s["last_updated"] = t
	if old["state"] != s["state"] {
		s["last_changed"] = t
	}
	ev := map[string]any{"event_type": "state_changed", "time_fired": t, "origin": "LOCAL",
		"data": map[string]any{"entity_id": id, "old_state": old, "new_state": clone(s)}}
	subs := []*sub{}
	for x := range f.subs {
		subs = append(subs, x)
	}
	f.mu.Unlock()
	for _, x := range subs {
		x.send(map[string]any{"id": x.id, "type": "event", "event": ev})
	}
	return s
}

func clone(s map[string]any) map[string]any {
	b, _ := json.Marshal(s)
	var c map[string]any
	json.Unmarshal(b, &c)
	return c
}

func num(v any) (float64, bool) { x, ok := v.(float64); return x, ok }

// presets: the preset modes a fan takes (its preset_modes).
func (f *ha) presets(id string) map[string]bool {
	out := map[string]bool{}
	s := f.get(id)
	if s == nil {
		return out
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	l, _ := s["attributes"].(map[string]any)["preset_modes"].([]any)
	for _, x := range l {
		if p, ok := x.(string); ok {
			out[p] = true
		}
	}
	return out
}

// unitFans: the other fans with presets on the device fan ID is on: a unit whose preset is one for all its fans, as a
// Prana recuperator's supply and extract fans are (nina-ha-plugin sets it once, on the supply fan).
func (f *ha) unitFans(id string) []string {
	f.mu.Lock()
	dev := ""
	ents, _ := f.reg["config/entity_registry/list"].([]any)
	for _, e := range ents {
		if m, _ := e.(map[string]any); m["entity_id"] == id {
			dev, _ = m["device_id"].(string)
		}
	}
	var out []string
	for _, e := range ents {
		m, _ := e.(map[string]any)
		if o, _ := m["entity_id"].(string); dev != "" && m["device_id"] == dev && o != id && strings.HasPrefix(o, "fan.") {
			out = append(out, o)
		}
	}
	f.mu.Unlock()
	var fans []string
	for _, o := range out {
		if len(f.presets(o)) > 0 {
			fans = append(fans, o)
		}
	}
	return fans
}

// serve: what Home Assistant's service does to the invented entity (its state, as the device would report it).
func (f *ha) serve(svc string, a map[string]any) (int, string) {
	ids := []string{}
	switch e := a["entity_id"].(type) {
	case string:
		ids = append(ids, e)
	case []any:
		for _, x := range e {
			if s, ok := x.(string); ok {
				ids = append(ids, s)
			}
		}
	}
	dom, op, _ := strings.Cut(svc, "/")
	for _, id := range ids {
		s := f.get(id)
		if s == nil {
			return 400, "Referenced entities " + id + " are missing or not currently available"
		}
		attrs := map[string]any{}
		state := ""
		switch dom + "." + op {
		case "light.turn_on":
			state = "on"
			f.mu.Lock()
			b, ok := num(s["attributes"].(map[string]any)["brightness"])
			f.mu.Unlock()
			if !ok || s["state"] != "on" {
				b = 180
			}
			if v, ok := num(a["brightness"]); ok {
				b = v
			}
			if v, ok := num(a["brightness_pct"]); ok {
				b = v * 255 / 100
			}
			if v, ok := num(a["brightness_step_pct"]); ok {
				b += v * 255 / 100
			}
			if v, ok := num(a["brightness_step"]); ok {
				b += v
			}
			if b <= 0 {
				state, b = "off", 0
			}
			if b > 255 {
				b = 255
			}
			if state == "on" {
				attrs["brightness"] = float64(int(b))
			} else {
				attrs["brightness"] = nil
			}
		case "light.turn_off", "switch.turn_off", "fan.turn_off", "siren.turn_off", "media_player.turn_off", "humidifier.turn_off", "climate.turn_off":
			state = "off"
			if dom == "light" {
				attrs["brightness"] = nil
			}
		case "switch.turn_on", "fan.turn_on", "siren.turn_on", "media_player.turn_on", "humidifier.turn_on":
			state = "on"
			if p, ok := a["preset_mode"].(string); ok {
				attrs["preset_mode"] = p
			} else if dom == "fan" && s["state"] == "off" && f.presets(id)["normal"] {
				attrs["preset_mode"] = "normal" // a unit started again is at normal (the Prana's: hamod/device.go)
			}
		case "light.toggle", "switch.toggle", "fan.toggle":
			if s["state"] == "on" {
				state = "off"
			} else {
				state = "on"
			}
		case "fan.set_preset_mode":
			state = "on"
			attrs["preset_mode"] = a["preset_mode"]
			for _, o := range f.unitFans(id) { // one preset for the unit: every fan of its device (the Prana's)
				f.set(o, "on", map[string]any{"preset_mode": a["preset_mode"]})
			}
		case "fan.set_percentage":
			if v, ok := num(a["percentage"]); ok {
				attrs["percentage"] = v
				state = map[bool]string{true: "off", false: "on"}[v == 0]
			}
		case "alarm_control_panel.alarm_arm_away", "alarm_control_panel.alarm_arm_home", "alarm_control_panel.alarm_arm_night",
			"alarm_control_panel.alarm_disarm":
			f.mu.Lock()
			need, _ := s["attributes"].(map[string]any)["code_arm_required"].(bool)
			f.mu.Unlock()
			if need && a["code"] == nil {
				return 400, "Arming requires a code but none was given for " + id
			}
			state = map[string]string{"alarm_arm_away": "armed_away", "alarm_arm_home": "armed_home",
				"alarm_arm_night": "armed_night", "alarm_disarm": "disarmed"}[op]
		case "media_player.volume_set":
			attrs["volume_level"] = a["volume_level"]
		default:
			return 400, "Service " + svc + " not found"
		}
		f.set(id, state, attrs)
	}
	return 200, ""
}

var upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

func (f *ha) socket(w http.ResponseWriter, r *http.Request) {
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	me := &sub{c: c}
	me.send(map[string]string{"type": "auth_required", "ha_version": "2026.12.1"})
	var auth map[string]any
	if c.ReadJSON(&auth) != nil {
		return
	}
	if auth["type"] != "auth" || auth["access_token"] != f.token {
		me.send(map[string]string{"type": "auth_invalid", "message": "Invalid access token or password"})
		return
	}
	me.send(map[string]string{"type": "auth_ok", "ha_version": "2026.12.1"})
	defer func() { f.mu.Lock(); delete(f.subs, me); f.mu.Unlock() }()
	for {
		var q map[string]any
		if c.ReadJSON(&q) != nil {
			return
		}
		typ, _ := q["type"].(string)
		f.mu.Lock()
		res, reg := f.reg[typ]
		f.mu.Unlock()
		switch {
		case typ == "subscribe_events":
			f.mu.Lock()
			me.id = q["id"]
			f.subs[me] = true
			f.mu.Unlock()
			me.send(map[string]any{"id": q["id"], "type": "result", "success": true, "result": nil})
		case typ == "get_states":
			f.mu.Lock()
			st := clone(map[string]any{"s": f.states})["s"]
			f.mu.Unlock()
			me.send(map[string]any{"id": q["id"], "type": "result", "success": true, "result": st})
		case typ == "get_config":
			me.send(map[string]any{"id": q["id"], "type": "result", "success": true, "result": f.location})
		case reg:
			me.send(map[string]any{"id": q["id"], "type": "result", "success": true, "result": res})
		case strings.HasPrefix(typ, "config/") && strings.HasSuffix(typ, "/list"):
			me.send(map[string]any{"id": q["id"], "type": "result", "success": true, "result": []any{}})
		case typ == "ping":
			me.send(map[string]any{"id": q["id"], "type": "pong"})
		default:
			log.Printf("ws: unknown command %s", typ)
			me.send(map[string]any{"id": q["id"], "type": "result", "success": false,
				"error": map[string]any{"code": "unknown_command", "message": "Unknown command."}})
		}
	}
}
