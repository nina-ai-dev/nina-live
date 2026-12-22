package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/homedomain"
	"github.com/nina-ai-dev/nina-live/world"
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

	// a devices-only provider (its map the last one): a thermometer moved to another room is in that room only, and
	// a light and a unit keep their slots. CONTROL: another provider's entries stay.
	last := map[string]any{"rooms": map[string]any{"r1": map[string]any{"name": "bedroom"}, "r2": map[string]any{"name": "living room"},
		"r4": map[string]any{"name": "kitchen"}},
		"lights":       map[string]any{"l1": map[string]any{"room": "r1", "entity": "light.tuya_a", "source": "tuya"}},
		"thermometers": map[string]any{"r4": map[string]any{"temperature": "sensor.tuya_b_temperature", "source": "tuya"}},
		"units": map[string]any{"u1": map[string]any{"room": "r1", "prefix": "p_one", "source": "prana"},
			"u2": map[string]any{"room": "r2", "prefix": "p_two", "source": "prana"}}}
	lb, _ := json.Marshal(last)
	moved, _ := devicesOnlyMap(lb, "tuya", []homeDevice{{Kind: "light", Entity: "light.tuya_a", Room: "bedroom"},
		{Kind: "thermometer", Name: "T&H 1", Room: "living room", Temperature: "sensor.tuya_b_temperature"}}, nil)
	var mm struct {
		Lights, Thermometers, Units map[string]map[string]any
	}
	json.Unmarshal(moved, &mm)
	if len(mm.Thermometers) != 1 || mm.Thermometers["r2"]["temperature"] != "sensor.tuya_b_temperature" || mm.Lights["l1"] == nil ||
		len(mm.Units) != 2 {
		t.Errorf("a moved thermometer: %s", moved)
	}
	units, _ := devicesOnlyMap(moved, "prana", []homeDevice{{Kind: "unit", Prefix: "p_two", Room: "living room"}, {Kind: "unit", Prefix: "p_one", Room: "bedroom"}}, nil)
	json.Unmarshal(units, &mm)
	if mm.Units["u1"]["prefix"] != "p_one" || mm.Units["u2"]["prefix"] != "p_two" || mm.Thermometers["r2"] == nil {
		t.Errorf("the units' slots again: %s", units)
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

// A provider's ventilation unit (the user, 2026-12-06: the Prana units through their own plugin, Home Assistant's off)
// joins the map by its prefix: the slot of the unit already in its room (the one no provider brings now) is its, with
// its room's words and its own name; a room with none, a free slot; again, its own slot by its prefix. Her rules' unit
// commands go to it with its prefix. CONTROL: a unit with no room is left out and said.
func TestAProvidersVentilationUnitJoinsHerHome(t *testing.T) {
	var m map[string]any
	json.Unmarshal([]byte(`{"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r2":{"name":"living room","words":["living room","lab"]}},
		"units":{"u1":{"room":"r1","prefix":"bedroom_badriom","words":["badriom"]}}}`), &m)
	devs := []homeDevice{
		{Kind: "unit", Name: "badriom", Room: "bedroom", Prefix: "prana_badriom"},
		{Kind: "unit", Name: "lab", Room: "living room", Prefix: "prana_lab"},
		{Kind: "unit", Name: "attic", Prefix: "prana_attic"},
	}
	notes := strings.Join(mergeHome(m, nil, "prana", devs, true), "\n")
	b, _ := json.Marshal(m)
	s := string(b)
	for _, want := range []string{
		`"u1":{"prefix":"prana_badriom","room":"r1","source":"prana","words":["badriom ventilation","badriom","bedroom ventilation"`,
		`"u2":{"prefix":"prana_lab","room":"r2","source":"prana","words":["lab ventilation","lab","living room ventilation"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the map lacks %s:\n%s", want, s)
		}
	}
	if strings.Contains(s, "bedroom_badriom") {
		t.Errorf("the room's old unit kept beside its new one: %s", s)
	}
	if !strings.Contains(notes, "attic has no room") {
		t.Errorf("CONTROL: notes %s", notes)
	}
	m2 := map[string]any{}
	json.Unmarshal(b, &m2)
	mergeHome(m2, m, "prana", devs[:2], true)
	if b2, _ := json.Marshal(m2); !strings.Contains(string(b2), `"u1":{"prefix":"prana_badriom"`) || strings.Contains(string(b2), `"u3"`) {
		t.Errorf("again, its own slots: %s", b2)
	}
	o := owners(b)
	if o["u1"] != "prana\x00prana_badriom" || o["u2"] != "prana\x00prana_lab" {
		t.Errorf("owners %q", o)
	}

	pSrv, pGot := fakeHome(t)
	haSrv, haGot := fakeHome(t)
	prana := &remoteHome{name: "prana", url: pSrv.URL}
	r := homeRouter{first: remoteDevice{&remoteHome{name: "tuya", url: haSrv.URL}}, by: map[string]*remoteHome{"prana": prana}, owner: o}
	if !r.Do("unit", "u1", "on", nil) {
		t.Fatal("the unit's command not taken")
	}
	if g := strings.Join(pGot(), "\n"); !strings.Contains(g, `"entity":"prana_badriom"`) || !strings.Contains(g, `"op":"on"`) || !strings.Contains(g, `"role":"u1"`) {
		t.Errorf("prana was asked: %s", g)
	}
	if g := strings.Join(haGot(), "\n"); strings.Contains(g, "u1") {
		t.Errorf("CONTROL: the first was asked for the unit: %s", g)
	}
}

// A devices-only provider that is her home's first (the user, 2026-12-06: the Prana plugin first, Home Assistant's off)
// gets her rules' commands to its own devices with their entity (a unit's prefix), as a further provider does.
func TestTheFirstProvidersOwnDevicesGetTheirEntity(t *testing.T) {
	pSrv, pGot := fakeHome(t)
	prana := &remoteHome{name: "prana", url: pSrv.URL}
	r := homeRouter{first: remoteDevice{prana}, by: map[string]*remoteHome{"prana": prana}, owner: map[string]string{"u2": "prana\x00prana_lab"}}
	if !r.Do("unit", "u2", "on", nil) {
		t.Fatal("not taken")
	}
	if g := strings.Join(pGot(), "\n"); !strings.Contains(g, `"entity":"prana_lab"`) {
		t.Errorf("asked with no entity: %s", g)
	}
}

// Her rooms' answer to a plugin carries each room's ventilation as her world believes it (the user, 2026-12-06: the
// ventilation on her Sensors card beside the thermometers): on and its preset from the unit's fans. CONTROL: a room
// with no unit has none.
func TestHerRoomsCarryTheirVentilation(t *testing.T) {
	mapJSON := `{"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r4":{"name":"kitchen","words":["kitchen"]}},
		"units":{"u1":{"room":"r1","prefix":"prana_badriom","words":["badriom"]}}}`
	var m semhome.Map
	if err := json.Unmarshal([]byte(mapJSON), &m); err != nil {
		t.Fatal(err)
	}
	h := semhome.New(&m, semhome.DefaultParams)
	for _, e := range []string{"fan.prana_badriom_supply_fan", "fan.prana_badriom_extract_fan"} {
		if _, err := h.Apply(semhome.Event{At: 100, Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "on",
			Attributes: map[string]any{"preset_mode": "night"}}}); err != nil {
			t.Fatal(err)
		}
	}
	path := t.TempDir() + "/home.map.json"
	writeIfChanged(path, []byte(mapJSON))
	t.Setenv("METIS_HOME_MAP", path)
	p := &procs{logf: t.Logf, world: &world.World{Dom: &homedomain.Domain{Home: h}}}
	b, err := p.askHome("rooms")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"name":"bedroom","words":["bedroom"],"ventilation":{"unit":"u1","power":"on","preset":"night"}`) {
		t.Errorf("the bedroom's ventilation: %s", s)
	}
	if strings.Contains(s, `"name":"kitchen","words":["kitchen"],"ventilation"`) {
		t.Errorf("CONTROL: the kitchen has none: %s", s)
	}
	// stopped, its mode is no news (revisor's Pascal check, 2026-12-18: the rooms line kept "(night)" after the unit
	// was off)
	for _, e := range []string{"fan.prana_badriom_supply_fan", "fan.prana_badriom_extract_fan"} {
		if _, err := h.Apply(semhome.Event{At: 200, Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "off"}}); err != nil {
			t.Fatal(err)
		}
	}
	b, _ = p.askHome("rooms")
	if s = string(b); !strings.Contains(s, `"ventilation":{"unit":"u1","power":"off"}`) {
		t.Errorf("the bedroom's stopped ventilation: %s", s)
	}
}

// A map begun from a provider's devices alone (premises with no map of their own: the office) takes the unnamed words
// of her catalog's map (the deployment's root before the binding replaced it), so "the light" names its one light
// (plagiator, 2026-12-09: the office harness's "turn on the light" was refused in a studio with one). CONTROLS: a
// map with its own keeps them; no catalog map, nothing added.
func TestAMapBegunFromAProvidersDevicesTakesTheCatalogsUnnamedWords(t *testing.T) {
	var c Config
	c.Home.Catalog, c.Home.Root = "../catalog", t.TempDir()
	u := catalogUnnamed(c)
	m := map[string]any{}
	mergeHome(m, nil, "fakehome", []homeDevice{{Kind: "light", Entity: "light.fake_l", Name: "studio light", Room: "studio hall"}}, true)
	withUnnamed(m, u)
	l, _ := m["unnamed"].(map[string]any)["lights"].(map[string]any)
	if l["handle"] != "la" || !strings.Contains(fmt.Sprint(l["words"]), "the light") {
		t.Fatalf("unnamed: %v", m["unnamed"])
	}
	own := map[string]any{"unnamed": map[string]any{"lights": map[string]any{"handle": "la", "words": []any{"lampa"}}}}
	withUnnamed(own, u)
	if fmt.Sprint(own["unnamed"]) != "map[lights:map[handle:la words:[lampa]]]" {
		t.Errorf("CONTROL: the map's own: %v", own["unnamed"])
	}
	var none Config
	none.Home.Root = t.TempDir()
	if catalogUnnamed(none) != nil {
		t.Error("CONTROL: no catalog map, no words")
	}
}

// A devices-only first provider (Tuya) is the provider of its own devices, not of the map they join: the catalog's
// Prana unit and Home Assistant's light are no device of Tuya's, and while Tuya's module is down their lines do not
// name it (the user, 2026-12-11: "recuperators are on prana plugin, fix the merge attribution"). A provider a last
// map named is dropped, and no map names one now (an entry with no source is nobody's). CONTROL: Tuya's own light
// names it.
func TestADevicesOnlyFirstProviderIsNotTheMapsProvider(t *testing.T) {
	prev := `{"provider":"tuya","rooms":{"r1":{"name":"bedroom","words":["bedroom"]}},
		"lights":{"l1":{"room":"r1","words":["bedroom lamp"],"entity":"light.ha_bedroom_lamp"}},
		"units":{"u1":{"room":"r1","prefix":"prana_badriom","words":["bedroom ventilation"]}}}`
	b, _ := devicesOnlyMap([]byte(prev), "tuya", []homeDevice{{Kind: "light", Entity: "light.tuya_ceiling", Name: "ceiling", Room: "bedroom"}}, nil)
	b, _, err := withProviders(context.Background(), b, []byte(prev), nil, nil) // as wireUp merges a devices-only first
	if err != nil {
		t.Fatal(err)
	}
	var m semhome.Map
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"provider"`) {
		t.Fatalf("the map names a provider: %s", b)
	}
	h := semhome.New(&m, semhome.DefaultParams)
	if _, err := h.Apply(semhome.Event{At: 100, Kind: "plugin", ID: "tuya", Var: "module", Value: "failed", Ref: "it crashed"}); err != nil {
		t.Fatal(err)
	}
	var tuyas []string
	for _, l := range h.Lines(101) {
		if strings.Contains(l.Text, "tuya") {
			tuyas = append(tuyas, l.Key)
		}
	}
	slices.Sort(tuyas)
	if len(tuyas) != 2 || tuyas[0] == "u1.power" || !slices.Contains(tuyas, "plugin_tuya.module") {
		t.Fatalf("lines naming tuya: %v (want its plugin's and its own light's)", tuyas)
	}
	// a map that is a provider's own (Home Assistant's plugin) names no provider either: an entry with no source is
	// nobody's (the user, 2026-12-11: Home Assistant out of the providers' reasoning, no double layering)
	ownMap, _, err := withProviders(context.Background(), []byte(`{"lights":{"l1":{"room":"r1","entity":"light.x"}}}`), nil, nil, nil)
	if err != nil || strings.Contains(string(ownMap), `"provider"`) {
		t.Fatalf("a map of its own: %s %v", ownMap, err)
	}
}
