package app

import (
	"encoding/json"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// A further provider's devices join the first's map: a light into a free slot of its room, a thermometer into its
// room, a room of its own into a free room slot; a device with no room left out and said. Reached again, its slots
// stay; not reached, its entries come from the last map. CONTROLS: a room's thermometer from the first stays the
// first's; the first's entries are never carried for it.
func TestAFurtherProvidersDevicesJoinHerHomesMap(t *testing.T) {
	first := func() map[string]any {
		var m map[string]any
		json.Unmarshal([]byte(`{"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r4":{"name":"kitchen","words":["kitchen","cuisine"]}},
			"lights":{"l2":{"room":"r1","words":["lamp"],"entity":"light.ha_lamp"}},
			"thermometers":{"r1":{"temperature":"sensor.ha_t","humidity":"sensor.ha_h"}},"sun":"sun.sun"}`), &m)
		return m
	}
	devs := []homeDevice{
		{Kind: "light", Entity: "light.tuya_a", Name: "LED_Geiling lights", Room: "Bedroom"},
		{Kind: "thermometer", Name: "T&H 1", Room: "cuisine", Temperature: "sensor.tuya_b_temperature", Humidity: "sensor.tuya_b_humidity"},
		{Kind: "thermometer", Name: "T&H 2", Room: "bedroom", Temperature: "sensor.tuya_c_temperature"},
		{Kind: "thermometer", Name: "T&H 3", Room: "office", Temperature: "sensor.tuya_d_temperature"},
		{Kind: "thermometer", Name: "T&H 4", Temperature: "sensor.tuya_e_temperature"},
	}
	m := first()
	notes := strings.Join(mergeHome(m, nil, "tuya", devs, true), "\n")
	b, _ := json.Marshal(m)
	s := string(b)
	for _, want := range []string{
		`"l1":{"entity":"light.tuya_a","room":"r1","source":"tuya","words":["led_geiling lights","bedroom light","bedroom lamp"]}`,
		`"l2":{"entity":"light.ha_lamp"`,
		`"r4":{"humidity":"sensor.tuya_b_humidity","source":"tuya","temperature":"sensor.tuya_b_temperature"}`,
		`"r1":{"humidity":"sensor.ha_h","temperature":"sensor.ha_t"}`, // CONTROL: the first's stays
		`"r2":{"name":"office","words":["office"]}`,
		`"r2":{"humidity":"","source":"tuya","temperature":"sensor.tuya_d_temperature"}`,
		`"sun":"sun.sun"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the map lacks %s:\n%s", want, s)
		}
	}
	if !strings.Contains(notes, "T&H 4 has no room") || !strings.Contains(notes, "has a thermometer already") {
		t.Errorf("notes:\n%s", notes)
	}

	// reached again, the light and the office keep their slots even when the first's discovery lacks them
	prev := m
	m2 := first()
	m2["lights"].(map[string]any)["l1"] = map[string]any{"room": "r4", "entity": "light.ha_new"} // the first took l1 now
	mergeHome(m2, prev, "tuya", devs, true)
	b2, _ := json.Marshal(m2)
	if !strings.Contains(string(b2), `"r2":{"name":"office"`) || !strings.Contains(string(b2), `"l3":{"entity":"light.tuya_a"`) {
		t.Errorf("again: %s", b2)
	}

	// not reached: its entries and their rooms from the last map; CONTROL: the first's are not its to carry
	m3 := first()
	delete(m3["lights"].(map[string]any), "l2")
	mergeHome(m3, prev, "tuya", nil, false)
	b3, _ := json.Marshal(m3)
	if !strings.Contains(string(b3), `"l1":{"entity":"light.tuya_a"`) || !strings.Contains(string(b3), `"r2":{"name":"office"`) ||
		strings.Contains(string(b3), "light.ha_lamp") {
		t.Errorf("not reached: %s", b3)
	}

	o := owners(b)
	if o["l1"] != "tuya\x00light.tuya_a" || o["l2"] != "" {
		t.Errorf("owners %q", o)
	}
}

// Her rules' commands go to the device's provider (its entity given), others to the first; a further provider's
// readings reach her world as the first's do, with her time when it gives none; her home's rooms answered to a
// plugin. CONTROL: a post with no home's token is refused.
func TestHerHomesProvidersEachTakeTheirOwn(t *testing.T) {
	haSrv, haGot := fakeHome(t)
	tuyaSrv, tuyaGot := fakeHome(t)
	ha := &remoteHome{name: "home-assistant", url: haSrv.URL}
	tuya := &remoteHome{name: "tuya", url: tuyaSrv.URL, first: ha}
	ha.more = []*remoteHome{tuya}
	r := homeRouter{first: remoteDevice{ha}, by: map[string]*remoteHome{"tuya": tuya}, owner: map[string]string{"l1": "tuya\x00light.tuya_a"}}
	if !r.Do("light", "l1", "on", nil) || !r.Do("light", "l2", "on", nil) {
		t.Fatal("a command not taken")
	}
	if g := strings.Join(tuyaGot(), "\n"); !strings.Contains(g, `nina_home_do`) || !strings.Contains(g, `"entity":"light.tuya_a"`) || !strings.Contains(g, `"role":"l1"`) {
		t.Errorf("tuya was asked: %s", g)
	}
	if g := strings.Join(haGot(), "\n"); !strings.Contains(g, `"role":"l2"`) || strings.Contains(g, `"l1"`) {
		t.Errorf("home-assistant was asked: %s", g)
	}

	p := &procs{logf: t.Logf, home: ha, homes: []*remoteHome{tuya}, tokens: map[string]string{"tt": "tuya", "ht": "home-assistant"}}
	var got []semhome.Event
	ha.apply = func(e semhome.Event) (semhome.Out, error) { got = append(got, e); return semhome.Out{}, nil }
	ev := `{"token":"tt","event":{"kind":"ha_state","ha":{"entity_id":"sensor.tuya_b_temperature","state":"24.6"}}}`
	if ok, err := p.Action("home_event", ev); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if len(got) != 1 || got[0].HA.EntityID != "sensor.tuya_b_temperature" || got[0].At == 0 {
		t.Errorf("her world got %+v", got)
	}
	if _, err := p.Action("home_event", strings.Replace(ev, `"tt"`, `"nobody"`, 1)); err == nil {
		t.Error("CONTROL: a post with no home's token was taken")
	}

	path := t.TempDir() + "/home.map.json"
	writeIfChanged(path, []byte(`{"rooms":{"r2":{"name":"office","words":["office","study"]},"r1":{"name":"bedroom","words":["bedroom"]}}}`))
	t.Setenv("METIS_HOME_MAP", path)
	b, err := p.askHome("rooms")
	if err != nil || string(b) != `[{"slot":"r1","name":"bedroom","words":["bedroom"]},{"slot":"r2","name":"office","words":["office","study"]}]` {
		t.Errorf("rooms: %s %v", b, err)
	}
	if _, err := p.askHome("entry r1"); err == nil {
		t.Error("CONTROL: an entry answered with no world open")
	}
}
