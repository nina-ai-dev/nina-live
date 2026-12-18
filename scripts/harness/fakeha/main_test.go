package main

// fakeha holds what her Home Assistant client and the live suite rely on: the token is asked, a service moves the
// entity's state and pushes state_changed to a subscriber, an alarm that needs a code is refused without one, and
// /fake/log gives the calls once. Each test carries its CONTROL beside it.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const token = "invented-token"

func server(t *testing.T) (*httptest.Server, *ha) {
	t.Helper()
	b, err := os.ReadFile("home.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := newHA(b, token)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	return s, f
}

func call(t *testing.T, s *httptest.Server, tok, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := r.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return r.StatusCode, sb.String()
}

func TestTheTokenIsAsked(t *testing.T) {
	s, _ := server(t)
	if code, _ := call(t, s, "", "GET", "/api/states", ""); code != 401 {
		t.Fatalf("no token: %d, want 401", code)
	}
	if code, _ := call(t, s, "another", "GET", "/api/states", ""); code != 401 {
		t.Fatalf("a wrong token: %d, want 401", code)
	}
	if code, body := call(t, s, token, "GET", "/api/states", ""); code != 200 || !strings.Contains(body, "alarm_control_panel.house_alarm") {
		t.Fatalf("CONTROL: its token: %d %.80s", code, body)
	}
}

func TestAServiceMovesTheStateAndTellsASubscriber(t *testing.T) {
	s, f := server(t)
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.URL, "http")+"/api/websocket", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var m map[string]any
	ws.ReadJSON(&m) // auth_required
	ws.WriteJSON(map[string]any{"type": "auth", "access_token": token})
	if ws.ReadJSON(&m); m["type"] != "auth_ok" {
		t.Fatalf("auth: %v", m)
	}
	ws.WriteJSON(map[string]any{"id": 1, "type": "subscribe_events", "event_type": "state_changed"})
	ws.ReadJSON(&m) // its result
	light := ""
	for _, st := range f.states {
		if id, _ := st["entity_id"].(string); strings.HasPrefix(id, "light.") {
			light = id
			break
		}
	}
	if code, _ := call(t, s, token, "POST", "/api/services/light/turn_on", `{"entity_id":"`+light+`","brightness_pct":50}`); code != 200 {
		t.Fatalf("turn_on: %d", code)
	}
	if st := f.get(light); st["state"] != "on" || st["attributes"].(map[string]any)["brightness"] != float64(127) {
		t.Fatalf("%s after turn_on at 50%%: %v %v", light, st["state"], st["attributes"])
	}
	for {
		if err := ws.ReadJSON(&m); err != nil {
			t.Fatalf("no state_changed for %s: %v", light, err)
		}
		if ev, _ := m["event"].(map[string]any); ev != nil && ev["event_type"] == "state_changed" {
			if d, _ := ev["data"].(map[string]any); d["entity_id"] == light {
				break
			}
		}
	}
	// CONTROL: a service on an entity the home does not have moves nothing and is refused
	if code, _ := call(t, s, token, "POST", "/api/services/light/turn_on", `{"entity_id":"light.nowhere"}`); code != 400 {
		t.Fatalf("CONTROL: an entity it lacks: %d, want 400", code)
	}
}

func TestAnAlarmThatNeedsACodeIsRefusedWithoutOne(t *testing.T) {
	s, f := server(t)
	const alarm = "alarm_control_panel.house_alarm"
	f.set(alarm, "disarmed", map[string]any{"code_arm_required": true})
	if code, _ := call(t, s, token, "POST", "/api/services/alarm_control_panel/alarm_arm_away", `{"entity_id":"`+alarm+`"}`); code != 400 {
		t.Fatalf("arm with no code: %d, want 400", code)
	}
	if st := f.get(alarm); st["state"] != "disarmed" {
		t.Fatalf("refused, and still moved: %v", st["state"])
	}
	// CONTROL: with a code it arms
	if code, _ := call(t, s, token, "POST", "/api/services/alarm_control_panel/alarm_arm_away", `{"entity_id":"`+alarm+`","code":"1234"}`); code != 200 {
		t.Fatalf("CONTROL: arm with a code: %d", code)
	}
	if st := f.get(alarm); st["state"] != "armed_away" {
		t.Fatalf("CONTROL: armed with a code: %v", st["state"])
	}
}

func TestTheLogGivesEachCallOnce(t *testing.T) {
	s, _ := server(t)
	call(t, s, token, "POST", "/api/services/siren/turn_on", `{"entity_id":"siren.hallway_siren"}`)
	if _, body := call(t, s, "", "GET", "/fake/log", ""); !strings.Contains(body, "siren/turn_on") {
		t.Fatalf("the log: %q", body)
	}
	if _, body := call(t, s, "", "GET", "/fake/log", ""); body != "" {
		t.Fatalf("CONTROL: read again, the log is empty: %q", body)
	}
}

// A recuperator's preset is one for the unit, as the Prana the home-assistant plugin is written against
// (nina-ha-plugin hamod/device.go: the preset set once, on the supply fan; normal as off then on): set on one fan it
// is every fan's of its device, and a fan started again from off is at normal (the live suite's air3, 2026-12-16:
// "back to normal" left the supply fan at night here, while the plugin did what the unit needs). CONTROLS: the other
// recuperator's fans keep their preset; a fan turned on with a preset named takes that one.
func TestAUnitsPresetIsOneForItsFans(t *testing.T) {
	s, f := server(t)
	preset := func(e string) any { return f.get(e)["attributes"].(map[string]any)["preset_mode"] }
	svc := func(name, body string) {
		t.Helper()
		if code, b := call(t, s, token, "POST", "/api/services/fan/"+name, body); code != 200 {
			t.Fatalf("%s: %d %s", name, code, b)
		}
	}
	lr, br := "fan.living_room_recuperator_", "fan.bedroom_recuperator_"
	svc("set_preset_mode", `{"entity_id":"`+br+`supply_fan","preset_mode":"boost"}`)
	svc("set_preset_mode", `{"entity_id":"`+lr+`supply_fan","preset_mode":"night"}`)
	if preset(lr+"supply_fan") != "night" || preset(lr+"extract_fan") != "night" {
		t.Errorf("night on the supply fan: supply %v, extract %v", preset(lr+"supply_fan"), preset(lr+"extract_fan"))
	}
	if preset(br+"extract_fan") != "boost" {
		t.Errorf("CONTROL: the bedroom unit's extract fan is %v", preset(br+"extract_fan"))
	}
	for _, op := range []string{"turn_off", "turn_on"} {
		for _, fan := range []string{"supply_fan", "extract_fan"} {
			svc(op, `{"entity_id":"`+lr+fan+`"}`)
		}
	}
	if preset(lr+"supply_fan") != "normal" || preset(lr+"extract_fan") != "normal" {
		t.Errorf("started again: supply %v, extract %v", preset(lr+"supply_fan"), preset(lr+"extract_fan"))
	}
	svc("turn_off", `{"entity_id":"`+lr+`supply_fan"}`)
	svc("turn_on", `{"entity_id":"`+lr+`supply_fan","preset_mode":"boost"}`)
	if preset(lr+"supply_fan") != "boost" {
		t.Errorf("CONTROL: turned on with boost: %v", preset(lr+"supply_fan"))
	}
}
