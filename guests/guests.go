// Package guests: her tools' cards, made by her core (nina-live docs/design/qt-view.md, step 5b). A tool she called
// brings its card (a guest of her screens: a glyph on the edge, the card over her face, its page beside her); her core
// puts it in the record her screens share (fsttm-live's screen record: a host event "screen_set" with put/drop by key,
// so a person's change a moment before stays), and opens it. Every view draws the record, a browser and a car's Qt view
// alike; none makes a card of a tool by itself any more (each did, half a second apart: one overwrote the other).
// How a view shows the open card is its own: over her face, or her page beside her.
//
// The rules are those her web view had (nina-kiosk nina-card.js guest(), the user's design 2026-11-28 to 12-18),
// moved here unchanged.
package guests

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Scenes: the scene of each tool's card (its frames behind it). A tool with none, or light and ventilation (Home
// Assistant's own dashboards, the user 2026-12-03), brings no card. nina-kiosk scenes/scenes.json "tools" has the same
// for its scene animation, a web view's own.
var Scenes = map[string]string{
	"weather": "weather", "home_music": "music", "home_glow": "glow", "home_lights": "glow", "home_scenes": "glow",
	"home_timers": "timers", "home_agenda": "agenda", "calendar": "agenda", "lists": "agenda", "home_air": "air",
	"home_comfort": "air", "home_habits": "habits", "home_routines": "routines", "narrate": "explain",
	"web_search": "info", "home_persona": "fortune",
	"radio": "music", "alarm": "timers", "timer": "timers", // her app's own tools
}

// A Write: what her core writes to the record: guests put by key, guests dropped, the card to open ("" none).
type Write struct {
	Put  map[string]map[string]any
	Drop []string
	Open string
}

// Fields: the write as a "screen_set" event's fields.
func (w Write) Fields() map[string]any {
	f := map[string]any{}
	if len(w.Put) > 0 {
		p := make(map[string]any, len(w.Put))
		for k, g := range w.Put {
			p[k] = g
		}
		f["put"] = p
	}
	if len(w.Drop) > 0 {
		d := make([]any, len(w.Drop))
		for i, k := range w.Drop {
			d[i] = k
		}
		f["drop"] = d
	}
	if w.Open != "" {
		f["openGuest"] = w.Open
	}
	return f
}

// Maker: her core's guests, from her events (Observe each); write is told each write (screen_set's fields).
type Maker struct {
	write func(map[string]any)
	now   func() time.Time
	// Plugin: a plugin's card for one of its tools (its cards.json tools map: the tool brings its card up), as a guest's
	// fields (kind "plugin": its name, its web part, the element and its conf), nil none. The user, 2027-01-01: "even in
	// the portrait mode all other plugin have to open their card over the Nina image".
	Plugin func(tool string) map[string]any

	mu      sync.Mutex
	stage   string         // what her stage shows (the record's stg.what), from the screen events
	explain map[string]any // her narrate tool's card, waiting for her explanation
}

func New(write func(map[string]any), now func() time.Time) *Maker {
	if now == nil {
		now = time.Now
	}
	return &Maker{write: write, now: now}
}

// Observe: one of her events (its "ev" its kind): a tool's card made, her explanation on the card that waits for it,
// what her stage shows followed.
func (m *Maker) Observe(e map[string]any) {
	kind, _ := e["ev"].(string)
	m.mu.Lock()
	var w *Write
	switch kind {
	case "screen":
		m.stage = ""
		if st, ok := e["stg"].(map[string]any); ok {
			m.stage, _ = st["what"].(string)
		}
	case "tool":
		w = m.tool(e)
	case "explanation":
		w = m.explained(e)
	}
	m.mu.Unlock()
	if w != nil {
		m.write(w.Fields())
	}
}

func (m *Maker) tool(e map[string]any) *Write {
	name, _ := e["name"].(string)
	scene := Scenes[name]
	if scene == "" && m.Plugin != nil {
		return m.plugin(name, e)
	}
	if scene == "" || scene == "glow" || scene == "air" {
		return nil
	}
	args, _ := e["args"].(map[string]any)
	if args == nil {
		args = map[string]any{}
	}
	status, text := result(e["result"])
	if status == "error" || status == "refused" { // her words say why; nothing to show
		return nil
	}
	now := m.now()
	at := now.UnixMilli()
	switch scene {
	case "music":
		verb := strings.ToUpper(str(args["intent"]))
		if verb == "" {
			verb = strings.ToUpper(str(args["action"]))
		}
		switch verb {
		case "STOP": // "I turn it off.": the card goes, no new one
			return &Write{Drop: []string{"music"}}
		case "LOUDER", "QUIETER", "VOLUME": // the card as it is (a view keeps it up a while)
			return nil
		}
		station := playing.ReplaceAllString(text, "")
		if station == "" {
			station = "the radio"
		}
		return &Write{Open: "music", Put: map[string]map[string]any{"music": {"kind": "music", "scene": scene, "title": "Music",
			"sub": "ask for a kind of music, a station, or “something”", "station": station, "at": at, "tool": name, "args": args}}}
	case "timers":
		var end int64
		if t := str(args["time"]); name == "alarm" && clock.MatchString(t) {
			hm := strings.SplitN(t, ":", 2)
			h, _ := strconv.Atoi(hm[0])
			mi, _ := strconv.Atoi(hm[1])
			d := time.Date(now.Year(), now.Month(), now.Day(), h, mi, 0, 0, now.Location())
			if !d.After(now) {
				d = d.AddDate(0, 0, 1)
			}
			end = d.UnixMilli()
		} else if n := num(args["minutes"]); n > 0 {
			end = at + int64(n*60000)
		}
		title, sub := "Timer", str(args["label"])
		if name == "alarm" {
			title = "Alarm"
		}
		if sub == "" {
			sub = text
		}
		return &Write{Open: "timers", Put: map[string]map[string]any{"timers": {"kind": "timers", "scene": scene, "title": title,
			"sub": sub, "end": end, "alarm": name == "alarm", "at": at, "tool": name, "args": args}}}
	}
	if scene == "weather" && m.stage == "weather" { // the forecast graph is up: no card over it
		return nil
	}
	// each tool's card in a slot of its own (its scene's): the breadcrumbs of what was looked at (the user, 2026-12-02).
	// Her narrate tool's result is an instruction to her voice, never the card's words: its card waits for her
	// explanation (the Pixel, 2026-12-05).
	asked := name == "narrate"
	g := map[string]any{"kind": "info", "scene": scene, "title": strings.ToUpper(scene[:1]) + scene[1:], "sub": "", "text": text,
		"at": at, "asked": asked, "graph": scene == "weather", "tool": name, "args": args}
	if asked {
		g["sub"], g["text"] = "what I did, and why", "Looking at what I did…"
		m.explain = g
	}
	return &Write{Open: scene, Put: map[string]map[string]any{scene: g}}
}

// plugin: a plugin tool's card, in the plugin's own slot (its name), opened: its card draws what the tool did (its own
// events and calls), so the guest carries only which card it is. A tool that failed or was refused opens nothing.
func (m *Maker) plugin(name string, e map[string]any) *Write {
	g := m.Plugin(name)
	if g == nil {
		return nil
	}
	if status, _ := result(e["result"]); status == "error" || status == "refused" {
		return nil
	}
	args, _ := e["args"].(map[string]any)
	if args == nil {
		args = map[string]any{}
	}
	out := map[string]any{"kind": "plugin", "at": m.now().UnixMilli(), "tool": name, "args": args}
	for k, v := range g {
		out[k] = v
	}
	key := "plugin:" + str(g["plugin"])
	return &Write{Open: key, Put: map[string]map[string]any{key: out}}
}

// explained: her explanation on the card her narrate tool opened, when it still waits (3 minutes).
func (m *Maker) explained(e map[string]any) *Write {
	g := m.explain
	text := strings.TrimSpace(str(e["text"]))
	if g == nil || text == "" {
		return nil
	}
	if at, _ := g["at"].(int64); m.now().UnixMilli()-at > 3*60*1000 {
		m.explain = nil
		return nil
	}
	n := make(map[string]any, len(g))
	for k, v := range g {
		n[k] = v
	}
	n["text"] = text
	m.explain = nil
	return &Write{Put: map[string]map[string]any{"explain": n}}
}

var (
	playing = regexp.MustCompile(`(?i)^playing\s+`)
	clock   = regexp.MustCompile(`^\d{1,2}:\d{2}$`)
)

// result: a tool's result's status and words (a map {status, text}, or its words alone).
func result(r any) (string, string) {
	if m, ok := r.(map[string]any); ok {
		return str(m["status"]), str(m["text"])
	}
	return "", str(r)
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	}
	return ""
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	}
	return 0
}
