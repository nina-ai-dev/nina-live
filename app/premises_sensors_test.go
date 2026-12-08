package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/world"
)

// fakeProvider: a home provider's MCP (a module's, as Nina serves it): its devices for her map (nina_home_discover),
// what it brings when wired (nothing but its readings), and the deeds it was asked for (none expected here).
func fakeProvider(t *testing.T, devices []homeDevice) (*httptest.Server, *[]string) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		text := func(v any) map[string]any {
			b, _ := json.Marshal(v)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/call":
			asked = append(asked, q.Params.Name)
			switch q.Params.Name {
			case "nina_home_discover":
				res = text(map[string]any{"devices": devices, "summary": "fake"})
			case "nina_home_do":
				res = text(map[string]bool{"ok": true})
			default:
				res = text(map[string]any{})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)
	return srv, &asked
}

// the office's two sensors (a Tuya account's: one given the room "office", which the premises do not have, one
// "studio hall"), a light of the same account, a "thermometer" whose reading is a light's, and a sensor with no room
var officeDevices = []homeDevice{
	{Kind: "thermometer", Name: "desk", Room: "office", Temperature: "sensor.tuya_a_temperature", Humidity: "sensor.tuya_a_humidity"},
	{Kind: "light", Name: "ceiling", Room: "studio hall", Entity: "light.tuya_l"},
	{Kind: "thermometer", Name: "window", Room: "Studio Hall", Temperature: "sensor.tuya_b_temperature", Humidity: "sensor.tuya_b_humidity"},
	{Kind: "thermometer", Name: "odd", Room: "studio hall", Temperature: "light.tuya_l"},
	{Kind: "thermometer", Name: "drawer", Temperature: "sensor.tuya_c_temperature"},
	{Kind: "unit", Name: "vent", Room: "studio hall", Prefix: "prana_x"},
}

const officeMap = `{"rooms": {"hall": {"name": "studio hall"}}, "lights": {}, "radar": {}, "units": {},
 "channels": {"hall": {"kind": "public", "people": ["mara"]}}, "capabilities": ["studio_chat"]}`

// Premises with a fixed map (the office's world/office.map.json): her home's providers' sensors join a copy of it
// beside her log, so both of the office's sensors reach her world (one room: both read as its thermometer) and her
// rooms' answer. CONTROLS: the light, the unit and a reading that is not a sensor's never join; the premises' own file
// is not written; a provider's light reading changes nothing in her world; her start's replay reads them the same.
func TestThePremisesSensorsReachHerWorld(t *testing.T) {
	dir := t.TempDir()
	fixed := filepath.Join(dir, "office", "world", "office.map.json")
	os.MkdirAll(filepath.Dir(fixed), 0o755)
	if err := os.WriteFile(fixed, []byte(officeMap), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METIS_HOME_MAP", fixed)
	c := Config{Log: filepath.Join(dir, "data", "nina.db")}
	c.Home.Composed, c.Home.Map = true, fixed // the office's binding (configureHome)

	tuya, asked := fakeProvider(t, officeDevices)
	host, _ := fakeProvider(t, []homeDevice{})
	h := &remoteHome{name: "tuya", url: tuya.URL}
	h2 := &remoteHome{name: "host", url: host.URL, first: h}
	h.more = []*remoteHome{h2}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hw, err := h.wireUp(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	path := premisesSensorsPath(c)
	if h.mapPath != path || os.Getenv("METIS_HOME_MAP") != path || premisesMap(c, Backends{homeProcs: &procs{home: h}}) != path {
		t.Fatalf("her map: %s (env %s), want %s", h.mapPath, os.Getenv("METIS_HOME_MAP"), path)
	}
	if b, _ := os.ReadFile(fixed); string(b) != officeMap {
		t.Fatal("the premises' own map was written")
	}
	mb, _ := os.ReadFile(path)
	var m struct {
		Rooms        map[string]any `json:"rooms"`
		Lights       map[string]any `json:"lights"`
		Units        map[string]any `json:"units"`
		Channels     map[string]any `json:"channels"`
		Thermometers map[string]struct {
			Temperature, Humidity, Source string
			More                          []struct{ Temperature, Humidity, Source string }
		} `json:"thermometers"`
	}
	if err := json.Unmarshal(mb, &m); err != nil {
		t.Fatal(err)
	}
	th := m.Thermometers["hall"]
	if len(m.Rooms) != 1 || len(m.Thermometers) != 1 || th.Temperature != "sensor.tuya_a_temperature" || th.Humidity != "sensor.tuya_a_humidity" ||
		th.Source != "tuya" || len(th.More) != 1 || th.More[0].Temperature != "sensor.tuya_b_temperature" || th.More[0].Humidity != "sensor.tuya_b_humidity" {
		t.Fatalf("its sensors: %s", mb)
	}
	if len(m.Lights) != 0 || len(m.Units) != 0 || m.Channels["hall"] == nil || strings.Contains(string(mb), "light.tuya_l") ||
		strings.Contains(string(mb), "prana_x") || strings.Contains(string(mb), "tuya_c") {
		t.Fatalf("CONTROL: a device that is no sensor (or has no room) joined: %s", mb)
	}
	if strings.Join(*asked, ",") != "nina_home_discover,nina_home_wire" {
		t.Errorf("tuya was asked %v", *asked)
	}

	// her world over it, the providers' readings posted as a module posts them (home_event, its token)
	L, err := nlog.Open(filepath.Join(dir, "data", "world.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	w, _, err := world.Open(ctx, L, world.Config{Map: path})
	if err != nil {
		t.Fatal(err)
	}
	p := &procs{logf: t.Logf, running: map[string]string{"tuya": "x", "host": "y"}, tokens: map[string]string{"tok": "tuya", "tok2": "host"},
		home: h, homes: h.more, world: w}
	go hw.Watch(ctx, w.Apply, func(string, string) {})
	for i := 0; i < 400; i++ {
		h.mu.Lock()
		ok := h.apply != nil
		h.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	post := func(entity, state, unit string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"token": "tok", "event": semhome.Event{Kind: "ha_state",
			HA: &semhome.HAState{EntityID: entity, State: state, Attributes: map[string]any{"unit_of_measurement": unit}}}})
		if _, err := p.Action("home_event", string(b)); err != nil {
			t.Fatal(err)
		}
	}
	post("light.tuya_l", "on", "")
	post("sensor.tuya_a_temperature", "21.4", "°C")
	post("sensor.tuya_b_temperature", "21.8", "°C")
	post("sensor.tuya_a_humidity", "40", "%")
	post("sensor.tuya_b_humidity", "44", "%")
	temp, _ := w.Var("hall.temperature")
	hum, _ := w.Var("hall.humidity")
	if !temp.G.Known || temp.G.Mean <= 21.4 || temp.G.Mean >= 21.8 || !hum.G.Known || hum.G.Mean <= 40 || hum.G.Mean >= 44 {
		t.Fatalf("both sensors in her world's studio hall: temperature %+v humidity %+v", temp.G, hum.G)
	}
	for id, e := range w.Home.W.Entries {
		if e.Kind == "device" || strings.Contains(id, "tuya") {
			t.Fatalf("CONTROL: a device in her office's world: %s %+v", id, e)
		}
	}
	b, err := p.askHome("rooms")
	if err != nil {
		t.Fatal(err)
	}
	var rooms []struct {
		Slot, Name            string
		Temperature, Humidity *float64
	}
	json.Unmarshal(b, &rooms)
	if len(rooms) != 1 || rooms[0].Slot != "hall" || rooms[0].Temperature == nil || *rooms[0].Temperature < 21.4 || *rooms[0].Temperature > 21.8 ||
		rooms[0].Humidity == nil || *rooms[0].Humidity < 40 || *rooms[0].Humidity > 44 {
		t.Fatalf("her rooms' answer: %s", b)
	}
	// her next start: the world rebuilt from her log reads both sensors as the room's again
	w2, rep, err := world.Open(ctx, L, world.Config{Map: path})
	if err != nil {
		t.Fatal(err)
	}
	if t2, _ := w2.Var("hall.temperature"); rep.Failed != 0 || !t2.G.Known || t2.G.Mean != temp.G.Mean {
		t.Fatalf("replayed: %+v (live %v), %+v", t2.G, temp.G.Mean, rep)
	}
}

// Where a sensor goes on premises with a fixed map, and a provider not reached at her start.
func TestThePremisesSensorsRooms(t *testing.T) {
	load := func(s string) map[string]any {
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	therm := func(name, room, id string) homeDevice {
		return homeDevice{Kind: "thermometer", Name: name, Room: room, Temperature: "sensor." + id + "_temperature"}
	}
	// two rooms: a sensor by a room's name or word or slot joins it; one of a room they do not have joins none
	m := load(`{"rooms": {"a": {"name": "studio hall"}, "b": {"name": "kitchen", "words": ["galley"]}},
	  "thermometers": {"a": {"temperature": "sensor.own_temperature", "humidity": ""}}}`)
	notes := sensorsOnto(m, nil, []providerSensors{{source: "tuya", reached: true, devices: []homeDevice{
		therm("x", "galley", "x"), therm("y", "office", "y"), therm("z", "A", "z"),
		{Kind: "thermometer", Name: "w", Room: "kitchen", Temperature: "sensor.w_temperature", Humidity: "sensor.w_humidity"}}}})
	ts := m["thermometers"].(map[string]any)
	a, _ := json.Marshal(ts["a"])
	b, _ := json.Marshal(ts["b"])
	if string(a) != `{"humidity":"","more":[{"humidity":"","source":"tuya","temperature":"sensor.z_temperature"}],"temperature":"sensor.own_temperature"}` ||
		string(b) != `{"humidity":"sensor.w_humidity","more":[{"humidity":"","source":"tuya","temperature":"sensor.x_temperature"}],"source":"tuya","temperature":"sensor.w_temperature"}` {
		t.Fatalf("the rooms' thermometers:\n%s\n%s", a, b)
	}
	if !strings.Contains(strings.Join(notes, "\n"), `y not joined: the premises have no room "office" (2 rooms`) {
		t.Errorf("notes: %q", notes)
	}
	// a provider not reached: its sensors as the last copy had them (in a room the premises still have)
	prev := load(`{"thermometers": {"hall": {"temperature": "sensor.a_temperature", "humidity": "sensor.a_humidity", "source": "tuya",
	  "more": [{"temperature": "sensor.b_temperature", "humidity": "sensor.b_humidity", "source": "tuya"}]},
	  "gone": {"temperature": "sensor.g_temperature", "source": "tuya"}}}`)
	m = load(`{"rooms": {"hall": {"name": "studio hall"}}}`)
	sensorsOnto(m, prev, []providerSensors{{source: "tuya"}, {source: "host", reached: true}})
	got, _ := json.Marshal(m["thermometers"])
	if string(got) != `{"hall":{"humidity":"sensor.a_humidity","more":[{"humidity":"sensor.b_humidity","source":"tuya","temperature":"sensor.b_temperature"}],"source":"tuya","temperature":"sensor.a_temperature"}}` {
		t.Fatalf("not reached: %s", got)
	}
	// CONTROL: premises that are not bound, or discovered, keep the map they have
	c := Config{Log: "/x/nina.db"}
	c.Home.Map = "/x/house.map.json"
	if premisesFixedMap(c) || premisesMap(c, Backends{homeProcs: &procs{home: &remoteHome{mapPath: premisesSensorsPath(c)}}}) != c.Home.Map {
		t.Error("a house's own map was replaced")
	}
	c.Home.Composed, c.Home.Discover = true, true
	if premisesFixedMap(c) {
		t.Error("discovered premises are not fixed")
	}
}

// The office itself (office-worker's binding, its composition and map) with a Tuya provider bringing its two sensors
// and a light: her world over the copy of its map reads both sensors, her rooms' answer says the studio hall's
// temperature and humidity, and the office's refusals hold: no light joins, no light or scene card is hers there, no
// command reaches the provider, and tuya_control (its binds: tasks: refuse, office-worker 0.3.0) is never her tasks'.
// Needs METISC and the office's built composition (NINA_TEST_OFFICE, else ../../nina-office-worker).
func TestTheOfficesSensorsReachHerWorldAndItsRefusalsHold(t *testing.T) {
	metisc := os.Getenv("METISC")
	if metisc == "" {
		t.Skip("METISC is required for the runtime fixture")
	}
	house, err := filepath.Abs("../catalog")
	if err != nil {
		t.Fatal(err)
	}
	office := os.Getenv("NINA_TEST_OFFICE")
	if office == "" {
		office, _ = filepath.Abs("../../nina-office-worker")
	}
	if _, err := os.Stat(filepath.Join(office, "domains", "build")); err != nil {
		t.Skipf("office composition unavailable: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(office, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(path, contents string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	officePlugin := filepath.Join(dir, "office")
	write(filepath.Join(officePlugin, "plugin.yaml"), string(manifest))
	for _, name := range []string{"domains", "world", "principals.yaml", "day.yaml"} {
		if err := os.Symlink(filepath.Join(office, name), filepath.Join(officePlugin, name)); err != nil {
			t.Fatal(err)
		}
	}
	fixedMap, _ := os.ReadFile(filepath.Join(office, "world", "office.map.json"))
	key := filepath.Join(dir, "test-key")
	write(key, "offline-fixture\n")
	write(filepath.Join(dir, "charter.md"), "Offline composition test.")
	write(filepath.Join(dir, "dialogue.yaml"), "charter: "+filepath.Join(dir, "charter.md")+"\nkey: "+key+"\n")
	c := Config{Log: filepath.Join(dir, "data", "nina.db"), Dialogue: filepath.Join(dir, "dialogue.yaml"), Role: "office", PluginStore: "none",
		Plugins: []Plugin{{Name: "office-worker", Path: officePlugin}}}
	c.Home.Root, c.Home.Metisc = house, metisc
	c.Tasks.Enabled, c.Tasks.Provider, c.Tasks.Model, c.Tasks.Key = true, "google", "gemini-3.5-flash", key
	c.Home.Ontology = os.Getenv("NINA_TEST_ONTOLOGY")
	t.Setenv("METIS_HOME_MAP", "")
	t.Setenv("METIS_HOME_HA", "")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	// what WithHome does with the office's home providers (startRemoteHome: a module's MCP, here a fake one): the
	// binding's map, then the first provider wired over it with every provider's sensors
	listed, _ := pluginList(c)
	bound, err := activeBinding(c.Role, listed, nil, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	hc := c
	if err := bound.selectComposition(ctx, &hc); err != nil {
		t.Fatal(err)
	}
	if !premisesFixedMap(hc) {
		t.Fatalf("the office's map is not fixed: %+v", hc.Home)
	}
	tuya, asked := fakeProvider(t, officeDevices)
	h := &remoteHome{name: "tuya", url: tuya.URL}
	hw, err := h.wireUp(ctx, hc)
	if err != nil {
		t.Fatal(err)
	}
	device := make(bindingDevice, 4)
	b := homeOver(Backends{Device: device, TaskTools: []tasks.Tool{{Name: "tuya_devices", Domain: "tuya"}, {Name: "tuya_control", Domain: "tuya"}}}, hw)
	b.homeProcs = &procs{logf: t.Logf, running: map[string]string{"tuya": "x"}, tokens: map[string]string{"tok": "tuya"}, home: h}

	a, err := New(ctx, c, b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { stop(); a.L.Close() }()
	if a.K.World == nil || a.K.Cfg.Root != officePlugin {
		t.Fatalf("the office is not running: root %s", a.K.Cfg.Root)
	}
	if os.Getenv("METIS_HOME_MAP") != premisesSensorsPath(c) {
		t.Fatalf("her map: %s", os.Getenv("METIS_HOME_MAP"))
	}
	if after, _ := os.ReadFile(filepath.Join(office, "world", "office.map.json")); string(after) != string(fixedMap) {
		t.Fatal("the office's own map was written")
	}
	m := a.K.World.Home.M
	var th struct{ Temperature, Humidity string }
	json.Unmarshal(m.Thermometers["hall"], &th)
	if th.Temperature != "sensor.tuya_a_temperature" || len(m.Lights) != 0 || len(m.Units) != 0 || len(m.Rooms) != 1 {
		t.Fatalf("her office's map: thermometer %+v, lights %v, units %v, rooms %v", th, m.Lights, m.Units, m.Rooms)
	}

	go a.b.Watch(ctx, a.K.World.Apply, func(string, string) {})
	for i := 0; i < 400; i++ {
		h.mu.Lock()
		ok := h.apply != nil
		h.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, r := range [][3]string{{"light.tuya_l", "on", ""}, {"sensor.tuya_a_temperature", "23.1", "°C"}, {"sensor.tuya_b_temperature", "23.5", "°C"},
		{"sensor.tuya_a_humidity", "38", "%"}, {"sensor.tuya_b_humidity", "42", "%"}} {
		arg, _ := json.Marshal(map[string]any{"token": "tok", "event": semhome.Event{Kind: "ha_state",
			HA: &semhome.HAState{EntityID: r[0], State: r[1], Attributes: map[string]any{"unit_of_measurement": r[2]}}}})
		if _, err := a.procs.Action("home_event", string(arg)); err != nil {
			t.Fatal(err)
		}
	}
	rb, err := a.procs.askHome("rooms")
	if err != nil {
		t.Fatal(err)
	}
	var rooms []struct {
		Slot                  string
		Temperature, Humidity *float64
	}
	json.Unmarshal(rb, &rooms)
	if len(rooms) != 1 || rooms[0].Slot != "hall" || rooms[0].Temperature == nil || *rooms[0].Temperature <= 23.1 || *rooms[0].Temperature >= 23.5 ||
		rooms[0].Humidity == nil || *rooms[0].Humidity <= 38 || *rooms[0].Humidity >= 42 {
		t.Fatalf("her rooms' answer: %s", rb)
	}

	// the office's refusals
	tools := map[string]bool{}
	for _, tool := range a.K.HomeTools() {
		tools[tool.Name] = true
	}
	if tools["home_lights"] || tools["home_scenes"] {
		t.Fatalf("the office has device cards: %v", tools)
	}
	for tool, args := range map[string]map[string]any{
		"home_lights": {"intent": "ON", "device": "ceiling"},
		"home_scenes": {"intent": "MOOD", "mood": "cozy"},
	} {
		if o := a.K.Call(ctx, tool, args); o.Status != "error" {
			t.Errorf("the office admitted %s: %+v", tool, o)
		}
	}
	if len(device) != 0 || strings.Contains(strings.Join(*asked, ","), "nina_home_do") {
		t.Fatalf("a command reached the provider: %v", *asked)
	}
	var taskTools []string
	for _, tl := range a.b.TaskTools {
		taskTools = append(taskTools, tl.Name)
	}
	if strings.Contains(string(manifest), "tuya_control") && strings.Join(taskTools, ",") != "tuya_devices" {
		t.Fatalf("her tasks' tools in the office: %v", taskTools)
	}
}
