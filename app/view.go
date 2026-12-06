package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/routines"
	"github.com/nina-ai-dev/nina-live/timers"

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
	every    time.Duration
	sent     time.Time // the last view event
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
