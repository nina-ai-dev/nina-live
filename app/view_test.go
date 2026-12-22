package app

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/homedomain"
	"github.com/nina-ai-dev/nina-live/timers"
	"github.com/nina-ai-dev/nina-live/world"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// her context lines to her screens: changes gathered into one event, sorted, an emptied line gone
func TestView(t *testing.T) {
	got := make(chan map[string]any, 4)
	v := newView(func(kind string, d map[string]any) {
		if kind == "view" {
			got <- d
		}
	})
	v.every = 20 * time.Millisecond
	v.set("weather.home", "weather: sunny, 4°C")
	v.set("calendar.nina", "Nina: nothing soon")
	v.set("timer.tea", "tea: 3 min left")
	v.set("timer.tea", "")
	d := <-got
	ls := d["lines"].([]map[string]any)
	if len(ls) != 2 || ls[0]["key"] != "calendar.nina" || ls[1]["text"] != "weather: sunny, 4°C" {
		t.Fatalf("lines: %v", ls)
	}
	select {
	case d := <-got:
		t.Fatalf("one event for one burst: %v", d)
	case <-time.After(60 * time.Millisecond):
	}
}

// a list line's items go to her screens with it (a numbered list with their times); a line without items has none
func TestViewItems(t *testing.T) {
	got := make(chan map[string]any, 2)
	v := newView(func(kind string, d map[string]any) { got <- d })
	v.every = 10 * time.Millisecond
	at := time.Date(2026, 11, 30, 9, 15, 0, 0, time.UTC)
	v.items = func(key string) []registry.Item {
		if key == "list:tasks" {
			return []registry.Item{{Text: "milk", At: at}, {Text: "call the plumber"}}
		}
		return nil
	}
	v.set("list:tasks", "My Tasks: milk, call the plumber")
	v.set("weather", "sunny")
	ls := (<-got)["lines"].([]map[string]any)
	it, _ := ls[0]["items"].([]registry.Item)
	if len(it) != 2 || it[0].Text != "milk" || !it[0].At.Equal(at) || ls[1]["items"] != nil {
		t.Fatalf("items: %v", ls)
	}
}

// her timers on her screens: one line (each timer and when it rings, no time left in it), its items for the Timers
// card's list; a new timer changes it, none set removes it (the user, 2026-12-02: two or three timers, a list)
func TestTimersOnHerScreens(t *testing.T) {
	got := make(chan map[string]any, 8)
	v := newView(func(kind string, d map[string]any) { got <- d })
	v.every = 10 * time.Millisecond
	at := time.Date(2026, 12, 2, 21, 30, 0, 0, time.Local)
	var mu sync.Mutex
	its := []timers.Item{{Text: "pasta", At: at}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go v.watchTimers(ctx, func() []timers.Item { mu.Lock(); defer mu.Unlock(); return append([]timers.Item(nil), its...) })
	line := func() map[string]any {
		d := <-got
		for _, l := range d["lines"].([]map[string]any) {
			if l["key"] == TimersKey {
				return l
			}
		}
		return nil
	}
	l := line()
	if l == nil || l["text"] != "timers: pasta at 21:30" || len(l["items"].([]timers.Item)) != 1 {
		t.Fatalf("one timer: %v", l)
	}
	mu.Lock()
	its = append(its, timers.Item{Text: "wake up", At: at.Add(10 * time.Hour), When: "every weekday at 07:30"}, timers.Item{Text: "the plants", When: "when you are back"})
	mu.Unlock()
	l = line()
	if l == nil || len(l["items"].([]timers.Item)) != 3 || l["text"] != "timers: pasta at 21:30; wake up every weekday at 07:30; the plants when you are back" {
		t.Fatalf("three timers: %v", l)
	}
	mu.Lock()
	its = nil
	mu.Unlock()
	if l = line(); l != nil {
		t.Fatalf("none set, yet: %v", l)
	}
}

// her Sensors card's rows (the maintainer, 2026-12-08: the card is hers, whichever plugin provides the devices): a
// room with a thermometer, its temperature and humidity as her world knows them; a room with a ventilation unit, its
// unit as her world believes it; a room with a thermometer her world has no reading from yet, a "?"; the line and its
// items to her screens, the line changing as a reading does. CONTROLS: a room with neither is not on it; the rooms'
// answer to a plugin is as it was (no thermometer or unit flags in it); no map, no line.
func TestHerRoomsOnHerSensorsCard(t *testing.T) {
	mapJSON := `{"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r2":{"name":"office","words":["office"]},
		"r3":{"name":"hall","words":["hall"]},"r4":{"name":"kitchen","words":["kitchen"]}},
		"units":{"u1":{"room":"r1","prefix":"prana_bed","words":["bed vent"]}},
		"thermometers":{"r1":{"temperature":"sensor.bed_t","humidity":"sensor.bed_h"},"r2":{"temperature":"sensor.office_t","humidity":""},
		"r3":null,"_note":"x"}}`
	var m semhome.Map
	if err := json.Unmarshal([]byte(mapJSON), &m); err != nil {
		t.Fatal(err)
	}
	h := semhome.New(&m, semhome.DefaultParams)
	apply := func(at float64, entity, state string, attrs map[string]any) {
		t.Helper()
		if _, err := h.Apply(semhome.Event{At: at, Kind: "ha_state", HA: &semhome.HAState{EntityID: entity, State: state, Attributes: attrs}}); err != nil {
			t.Fatal(err)
		}
	}
	apply(100, "sensor.bed_t", "21.34", nil)
	apply(100, "sensor.bed_h", "44.6", nil)
	for _, e := range []string{"fan.prana_bed_supply_fan", "fan.prana_bed_extract_fan"} {
		apply(100, e, "on", map[string]any{"preset_mode": "night"})
	}
	path := t.TempDir() + "/home.map.json"
	writeIfChanged(path, []byte(mapJSON))

	rs, err := homeRooms(h, path)
	if err != nil {
		t.Fatal(err)
	}
	card := sensorRooms(rs)
	line := roomsLine(card)
	if line != "rooms: bedroom 21.3 °C 45 %, ventilation on (night); office ?" {
		t.Errorf("her rooms' line: %q", line)
	}
	b, _ := json.Marshal(card)
	if s := string(b); !strings.Contains(s, `"name":"bedroom","words":["bedroom"],"temperature":21.3,"humidity":44.6,"ventilation":{"unit":"u1","power":"on","preset":"night"},"thermometer":true,"unit":true`) ||
		!strings.Contains(s, `"name":"office","words":["office"],"thermometer":true}`) || strings.Contains(s, "hall") || strings.Contains(s, "kitchen") {
		t.Errorf("her Sensors card's rooms: %s", s)
	}
	t.Setenv("METIS_HOME_MAP", path)
	p := &procs{logf: t.Logf, world: &world.World{Dom: &homedomain.Domain{Home: h}}}
	if b, _ := p.askHome("rooms"); strings.Contains(string(b), "thermometer") || strings.Contains(string(b), `"unit":true`) ||
		!strings.Contains(string(b), `"slot":"r3","name":"hall"`) {
		t.Errorf("CONTROL: her rooms' answer to a plugin changed: %s", b)
	}

	got := make(chan map[string]any, 4)
	v := newView(func(kind string, d map[string]any) {
		if kind == "view" {
			got <- d
		}
	})
	v.every = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	go v.watchRooms(ctx, func() []sensorRoom {
		mu.Lock()
		defer mu.Unlock()
		rs, err := homeRooms(h, path)
		if err != nil {
			return nil
		}
		return sensorRooms(rs)
	})
	ls := (<-got)["lines"].([]map[string]any)
	it, _ := ls[0]["items"].([]sensorRoom)
	if len(ls) != 1 || ls[0]["key"] != RoomsKey || ls[0]["text"] != line || len(it) != 2 || it[0].Name != "bedroom" {
		t.Fatalf("her screens got %v", ls)
	}
	mu.Lock()
	apply(103, "sensor.office_t", "23.04", nil)
	mu.Unlock()
	select {
	case d := <-got:
		ls := d["lines"].([]map[string]any)
		if !strings.HasSuffix(ls[0]["text"].(string), "; office 23.0 °C") {
			t.Errorf("the office's reading on her screens: %v", ls[0]["text"])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the office's reading never reached her screens")
	}

	if _, err := homeRooms(h, t.TempDir()+"/none.json"); err == nil {
		t.Error("CONTROL: rooms with no map")
	}
	if roomsLine(nil) != "" {
		t.Error("CONTROL: a line with no room")
	}
}
