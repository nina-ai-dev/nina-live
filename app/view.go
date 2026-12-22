package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/nina-ai-dev/nina-core/music"
	"github.com/nina-ai-dev/nina-core/routines"
	"github.com/nina-ai-dev/nina-core/timers"

	registry "github.com/nina-ai-dev/nina-live/plugin"
	"sync"
	"time"
)

// view is her screens' copy of the lines her context gets from the house and the direct services (the
// weather, the calendars, the lists, the timers, the players, the people): the domain cards on her own
// screens show them, as Home Assistant's cards showed its entities (the user, 2026-11-28: the cards off the
// Home Assistant dashboards). One "view" event with every line; a change goes out at once, and further ones within
// "every" (0.3 s) go together after it (the maintainer, 2026-12-06: her screens' buttons lagged: a press showed 2 to
// 3 s later, measured on the tablet at 2.5 s, since the radio's line was read every 2 s and then waited a second
// more to be sent). Sticky on her panel (a page loading gets the last), not in the log.
type view struct {
	mu    sync.Mutex
	lines map[string]string
	due   bool
	emit  func(kind string, data map[string]any)
	items func(key string) []registry.Item // a list line's items (nil: none)
	// timers: her timers as items, for her timers' line (TimersKey; nil: none)
	timers func() []timers.Item
	// routines: her routines as items, for her routines' line (RoutinesKey; nil: none)
	routines func() []routines.Item
	// stations: her stations as items, for her Radio card's line (StationsKey; nil: none)
	stations func() []music.Listed
	radio    func() music.NowPlaying
	// rooms: her rooms as her Sensors card shows them, her rooms' line's items (RoomsKey; kept by watchRooms, which
	// reads them outside this lock: her world's is not taken under it)
	rooms []sensorRoom
	// coming: her Agenda's "what's coming", its line's items (ComingKey; kept by watchComing)
	coming []Coming
	every  time.Duration
	sent   time.Time // the last view event
}

// TimersKey is her timers' line on her screens: the Timers card lists them, each counting down (the user, 2026-12-02).
const TimersKey = "timer.nina"

// timersLine is her timers' line: what each is for and when it rings (no time left in it: the line changes when the
// timers do, not each second; her screens count down from the items); "" when none is set.
func timersLine(its []timers.Item) string {
	if len(its) == 0 {
		return ""
	}
	parts := make([]string, len(its))
	for i, t := range its {
		switch {
		case t.When != "" && !t.At.IsZero():
			parts[i] = fmt.Sprintf("%s %s", t.Text, t.When)
		case t.When != "":
			parts[i] = t.Text + " " + t.When
		default:
			parts[i] = fmt.Sprintf("%s at %s", t.Text, t.At.Format("15:04"))
		}
	}
	return "timers: " + strings.Join(parts, "; ")
}

// RoutinesKey is her routines' line on her screens: the Routines card lists them, each with its switch (the user,
// 2026-12-06: all of them on the home screen, to turn off or remove the ones the person does not like).
const RoutinesKey = "routines.nina"

// routinesLine is her routines' line: each by its name, the ones turned off marked; "" when she keeps none.
func routinesLine(its []routines.Item) string {
	if len(its) == 0 {
		return ""
	}
	parts := make([]string, len(its))
	for i, r := range its {
		parts[i] = r.Name + " (" + r.When + ": " + r.Text + ")"
		if !r.On {
			parts[i] += " (off)"
		}
		if !r.Last.IsZero() {
			parts[i] += " last " + r.Last.Format("2 Jan 15:04")
		}
	}
	return "routines: " + strings.Join(parts, "; ")
}

// watchRoutines puts her routines' line on her screens and keeps it as they change (every two seconds, until ctx ends).
func (v *view) watchRoutines(ctx context.Context, items func() []routines.Item) {
	v.mu.Lock()
	v.routines = items
	v.mu.Unlock()
	last := "-"
	for {
		if l := routinesLine(items()); l != last {
			v.set(RoutinesKey, l)
			last = l
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// StationsKey is her stations' line on her screens: her Radio card's tiles (the user, 2026-12-03).
const StationsKey = "music.stations"

// stationsLine is her stations' line: their names in order, the one playing marked (it changes when the list, its
// order or what plays does); "" when she knows none.
func stationsLine(its []music.Listed) string {
	if len(its) == 0 {
		return ""
	}
	parts := make([]string, len(its))
	for i, s := range its {
		parts[i] = s.Name
		if s.Playing {
			parts[i] += " (playing)"
		}
	}
	return "stations: " + strings.Join(parts, "; ")
}

// watchStations puts her stations' line on her screens and keeps it as they change (every second, until ctx ends).
func (v *view) watchStations(ctx context.Context, items func() []music.Listed) {
	v.mu.Lock()
	v.stations = items
	v.mu.Unlock()
	last := "-"
	for {
		if l := stationsLine(items()); l != last {
			v.set(StationsKey, l)
			last = l
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// RadioKey is her Radio card's now-playing line: the station, its state, a favourite, muted, the last warning.
const RadioKey = "music.now"

// radioLine is what plays as a line, "" when the radio is off with nothing to warn of.
func radioLine(n music.NowPlaying) string {
	var b strings.Builder
	if n.Station != "" {
		fmt.Fprintf(&b, "radio: %s (%s)", n.Station, n.State)
		if n.Muted {
			b.WriteString(", muted")
		}
	}
	if n.Warn != nil {
		if b.Len() > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s %s", n.Warn.Station, n.Warn.Why)
	}
	return b.String()
}

// lineOf is her radio's line as sent: radioLine, "radio: off" when it is empty (her card knows her own radio is there:
// its ▶, its ⏮, its search), the favourite and the card's search in its text, so that its items go out again whenever
// what her card shows from them changes.
func lineOf(n music.NowPlaying) string {
	l := radioLine(n)
	if l == "" {
		l = "radio: off"
	}
	if n.Fav {
		l += " ★"
	}
	if n.Query != "" {
		l += fmt.Sprintf("; found for %q: %d", n.Query, len(n.Found))
	}
	return l
}

// watchRadio puts her radio's line on her screens, with its state as the line's item (four times a second, until ctx
// ends: her Radio card's buttons show what they did as it happens; reading it is a lock and a few fields).
func (v *view) watchRadio(ctx context.Context, now func() music.NowPlaying) {
	v.mu.Lock()
	v.radio = now
	v.mu.Unlock()
	last := "-"
	for {
		l := lineOf(now())
		if l != last {
			v.set(RadioKey, l)
			last = l
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// RoomsKey is her rooms' line on her screens: her Sensors card, a row a room (the maintainer, 2026-12-08: "card should
// be from Nina because there is sensors and ventilation and everything in devices"), whichever plugin provides the
// devices (tuya, Home Assistant, a ventilation unit's own).
const RoomsKey = "rooms.nina"

// sensorRoom is a room on her Sensors card: what her world knows of it now (her rooms' answer), and whether her map
// gives it a thermometer or a ventilation unit (a reading her world is not sure of now: its row says so).
type sensorRoom struct {
	homeRoom
	Thermometer bool `json:"thermometer,omitempty"`
	Unit        bool `json:"unit,omitempty"`
}

// sensorRooms are the rooms her Sensors card shows: those with a thermometer, a ventilation unit or a reading.
func sensorRooms(rs []homeRoom) []sensorRoom {
	var out []sensorRoom
	for _, r := range rs {
		if r.thermometer || r.unit || r.Temperature != nil || r.Humidity != nil || r.Ventilation != nil {
			out = append(out, sensorRoom{homeRoom: r, Thermometer: r.thermometer, Unit: r.unit})
		}
	}
	return out
}

// roomsLine is her rooms' line: each room's temperature, humidity and ventilation as her world knows them ("?" a
// reading she is not sure of now); "" when no room has a sensor or a unit. It changes when what the card shows does.
func roomsLine(rs []sensorRoom) string {
	if len(rs) == 0 {
		return ""
	}
	parts := make([]string, len(rs))
	for i, r := range rs {
		var b strings.Builder
		b.WriteString(r.Name)
		if r.Temperature != nil {
			fmt.Fprintf(&b, " %.1f °C", *r.Temperature)
		} else if r.Thermometer {
			b.WriteString(" ?")
		}
		if r.Humidity != nil {
			fmt.Fprintf(&b, " %.0f %%", *r.Humidity)
		}
		switch {
		case r.Ventilation != nil && r.Ventilation.Preset != "" && r.Ventilation.Preset != "normal":
			fmt.Fprintf(&b, ", ventilation %s (%s)", r.Ventilation.Power, r.Ventilation.Preset)
		case r.Ventilation != nil:
			fmt.Fprintf(&b, ", ventilation %s", r.Ventilation.Power)
		case r.Unit:
			b.WriteString(", ventilation ?")
		}
		parts[i] = b.String()
	}
	return "rooms: " + strings.Join(parts, "; ")
}

// watchRooms puts her rooms' line on her screens and keeps it as her world's readings change (every two seconds, until
// ctx ends; reading them is her map's file and a lock on her world).
func (v *view) watchRooms(ctx context.Context, items func() []sensorRoom) {
	last := "-"
	for {
		rs := items()
		if l := roomsLine(rs); l != last {
			v.mu.Lock()
			v.rooms = rs
			v.mu.Unlock()
			v.set(RoomsKey, l)
			last = l
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// watchTimers puts her timers' line on her screens and keeps it as they change (twice a second, until ctx ends).
func (v *view) watchTimers(ctx context.Context, items func() []timers.Item) {
	v.mu.Lock()
	v.timers = items
	v.mu.Unlock()
	last := "-"
	for {
		if l := timersLine(items()); l != last {
			v.set(TimersKey, l)
			last = l
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func newView(emit func(string, map[string]any)) *view {
	return &view{lines: map[string]string{}, emit: emit, every: 300 * time.Millisecond}
}

func (v *view) set(key, text string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.lines[key] == text {
		return
	}
	if text == "" {
		delete(v.lines, key)
	} else {
		v.lines[key] = text
	}
	if v.due {
		return
	}
	v.due = true
	wait := v.every - time.Since(v.sent) // at once when the last one went out long enough ago
	if wait < 0 {
		wait = 0
	}
	time.AfterFunc(wait, v.send)
}

func (v *view) send() {
	v.mu.Lock()
	v.due, v.sent = false, time.Now()
	keys := make([]string, 0, len(v.lines))
	for k := range v.lines {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ls := make([]map[string]any, len(keys))
	for i, k := range keys {
		ls[i] = map[string]any{"key": k, "text": v.lines[k]}
		if k == TimersKey && v.timers != nil {
			if it := v.timers(); len(it) > 0 {
				ls[i]["items"] = it
			}
		} else if k == RoutinesKey && v.routines != nil {
			if it := v.routines(); len(it) > 0 {
				ls[i]["items"] = it
			}
		} else if k == RadioKey && v.radio != nil {
			ls[i]["items"] = []music.NowPlaying{v.radio()}
		} else if own, ok := map[string]any{ComingKey: v.coming}[k]; ok { // hers, kept here
			ls[i]["items"] = own
		} else if k == RoomsKey && len(v.rooms) > 0 {
			ls[i]["items"] = v.rooms
		} else if k == StationsKey && v.stations != nil {
			if it := v.stations(); len(it) > 0 {
				ls[i]["items"] = it
			}
		} else if v.items != nil {
			if it := v.items(k); len(it) > 0 {
				ls[i]["items"] = it
			}
		}
	}
	v.mu.Unlock()
	v.emit("view", map[string]any{"lines": ls})
}
