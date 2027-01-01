package guests

import (
	"reflect"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 21, 21, 30, 0, 0, time.UTC)

func maker() (*Maker, *[]map[string]any) {
	var got []map[string]any
	return New(func(f map[string]any) { got = append(got, f) }, func() time.Time { return t0 }), &got
}

func tool(name string, args map[string]any, status, text string) map[string]any {
	return map[string]any{"ev": "tool", "name": name, "args": args, "result": map[string]any{"status": status, "text": text}}
}

func put(t *testing.T, f map[string]any, key string) map[string]any {
	t.Helper()
	p, _ := f["put"].(map[string]any)
	g, _ := p[key].(map[string]any)
	if g == nil {
		t.Fatalf("no %s put: %v", key, f)
	}
	return g
}

// A tool's card: in a slot of its scene's, opened, its words its result's; a search's too.
func TestAToolBringsItsCardOpen(t *testing.T) {
	m, got := maker()
	m.Observe(tool("web_search", map[string]any{"q": "news"}, "ok", "Three stories."))
	f := (*got)[0]
	g := put(t, f, "info")
	if f["openGuest"] != "info" || g["kind"] != "info" || g["title"] != "Info" || g["text"] != "Three stories." || g["at"] != t0.UnixMilli() ||
		g["tool"] != "web_search" || g["graph"] != false || !reflect.DeepEqual(g["args"], map[string]any{"q": "news"}) {
		t.Errorf("%v", f)
	}
}

// Light and ventilation, a tool with no scene, a refusal or an error: no card.
func TestNoCardForLightAirUnknownOrRefused(t *testing.T) {
	m, got := maker()
	m.Observe(tool("home_glow", nil, "ok", "On."))
	m.Observe(tool("home_air", nil, "ok", "On."))
	m.Observe(tool("unknown_tool", nil, "ok", "x"))
	m.Observe(tool("web_search", nil, "refused", "No."))
	m.Observe(tool("weather", nil, "error", "No."))
	if len(*got) != 0 {
		t.Errorf("%v", *got)
	}
}

// The radio: its station from her words; STOP drops its card; the volume leaves it as it is.
func TestTheRadiosCard(t *testing.T) {
	m, got := maker()
	m.Observe(tool("home_music", map[string]any{"intent": "play"}, "ok", "Playing Radio Swiss Jazz"))
	g := put(t, (*got)[0], "music")
	if g["station"] != "Radio Swiss Jazz" || g["title"] != "Music" || (*got)[0]["openGuest"] != "music" {
		t.Errorf("%v", g)
	}
	m.Observe(tool("home_music", map[string]any{"intent": "LOUDER"}, "ok", "Louder."))
	m.Observe(tool("radio", map[string]any{"action": "stop"}, "ok", "Off."))
	if len(*got) != 2 || !reflect.DeepEqual((*got)[1], map[string]any{"drop": []any{"music"}}) {
		t.Errorf("%v", *got)
	}
	m.Observe(tool("home_music", nil, "ok", ""))
	if g := put(t, (*got)[2], "music"); g["station"] != "the radio" {
		t.Errorf("%v", g)
	}
}

// A timer ends its minutes from now; an alarm at its next HH:MM (tomorrow when it has passed today).
func TestTimersAndAlarms(t *testing.T) {
	m, got := maker()
	m.Observe(tool("home_timers", map[string]any{"minutes": "5", "label": "tea"}, "ok", "Set."))
	g := put(t, (*got)[0], "timers")
	if g["end"] != t0.UnixMilli()+5*60000 || g["sub"] != "tea" || g["title"] != "Timer" || g["alarm"] != false {
		t.Errorf("%v", g)
	}
	m.Observe(tool("alarm", map[string]any{"time": "07:15"}, "ok", "Alarm at 07:15."))
	g = put(t, (*got)[1], "timers")
	if want := time.Date(2026, 12, 22, 7, 15, 0, 0, time.UTC).UnixMilli(); g["end"] != want || g["title"] != "Alarm" || g["alarm"] != true || g["sub"] != "Alarm at 07:15." {
		t.Errorf("%v (want end %d)", g, want)
	}
	m.Observe(tool("alarm", map[string]any{"time": "23:00"}, "ok", ""))
	if g := put(t, (*got)[2], "timers"); g["end"] != time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC).UnixMilli() {
		t.Errorf("today's: %v", g)
	}
}

// The weather's card has the forecast graph, and none while the graph is on her stage.
func TestTheWeatherAndItsGraph(t *testing.T) {
	m, got := maker()
	m.Observe(tool("weather", nil, "ok", "Sunny."))
	if g := put(t, (*got)[0], "weather"); g["graph"] != true || g["title"] != "Weather" {
		t.Errorf("%v", g)
	}
	m.Observe(map[string]any{"ev": "screen", "stg": map[string]any{"what": "weather"}})
	m.Observe(tool("weather", nil, "ok", "Sunny."))
	m.Observe(map[string]any{"ev": "screen", "stg": nil})
	m.Observe(tool("weather", nil, "ok", "Rain."))
	if len(*got) != 2 || put(t, (*got)[1], "weather")["text"] != "Rain." {
		t.Errorf("%v", *got)
	}
}

// Her narrate tool's card waits for her explanation, never shows the tool's result; the explanation fills it once,
// within 3 minutes.
func TestTheExplanationsCard(t *testing.T) {
	m, got := maker()
	m.Observe(tool("narrate", nil, "ok", "say only: Let me look at what I did"))
	g := put(t, (*got)[0], "explain")
	if g["asked"] != true || g["text"] != "Looking at what I did…" || g["sub"] != "what I did, and why" {
		t.Errorf("%v", g)
	}
	m.Observe(map[string]any{"ev": "explanation", "text": "  I turned the light on because you asked.  "})
	f := (*got)[1]
	if g := put(t, f, "explain"); g["text"] != "I turned the light on because you asked." || f["openGuest"] != nil {
		t.Errorf("%v", f)
	}
	m.Observe(map[string]any{"ev": "explanation", "text": "again"})
	if len(*got) != 2 {
		t.Errorf("filled twice: %v", *got)
	}
	m.Observe(tool("narrate", nil, "ok", ""))
	m.now = func() time.Time { return t0.Add(4 * time.Minute) }
	m.Observe(map[string]any{"ev": "explanation", "text": "late"})
	if len(*got) != 3 {
		t.Errorf("filled after 3 minutes: %v", *got)
	}
}

// A plugin's tool brings its card over her face (the user, 2027-01-01: "even in the portrait mode all other plugin have
// to open their card over the Nina image"): the card the plugin gives for it, in its own slot, opened. CONTROL: a tool
// of no plugin's, and a plugin's tool refused, open nothing.
func TestAPluginToolOpensItsCard(t *testing.T) {
	var got []map[string]any
	m := New(func(f map[string]any) { got = append(got, f) }, func() time.Time { return time.UnixMilli(1000) })
	m.Plugin = func(tool string) map[string]any {
		if tool != "camera_photo" {
			return nil
		}
		return map[string]any{"plugin": "camera", "title": "Camera", "tag": "nina-camera-card", "conf": map[string]any{"expanded": true}}
	}
	m.Observe(map[string]any{"ev": "tool", "name": "other_tool", "result": map[string]any{"status": "done"}})
	m.Observe(map[string]any{"ev": "tool", "name": "camera_photo", "result": map[string]any{"status": "refused"}})
	if len(got) != 0 {
		t.Fatalf("opened: %v", got)
	}
	m.Observe(map[string]any{"ev": "tool", "name": "camera_photo", "args": map[string]any{"album": "Nina Photos"}, "result": map[string]any{"status": "done"}})
	if len(got) != 1 || got[0]["openGuest"] != "plugin:camera" {
		t.Fatalf("not opened: %v", got)
	}
	g := got[0]["put"].(map[string]any)["plugin:camera"].(map[string]any)
	if g["kind"] != "plugin" || g["tag"] != "nina-camera-card" || g["tool"] != "camera_photo" {
		t.Fatalf("its guest: %v", g)
	}
}
