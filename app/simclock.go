package app

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// A simulated clock, for a harness whose world is simulated (scripts/harness/office.sh DESK=fake): a benchmark's
// world starts on a day of its own (Gaia2's on 15 October 2024), and she must live on that day with it: her tasks
// are told the time at each step, and a date she works out from another day's is a wrong one. With it her core
// (core.Config.Now) and her modules (wasmplug.Config.Now) read one clock, which the invented desk sets to its world's
// start and moves (the plugin action sim_clock), so the two never disagree. Her whole world moves with it: her
// event log's times, her timers, her checkpoints.
//
// Never in a deployed start (nina-controller, 2026-12-12): it is on only by cmd/nina's -simulated-clock flag, which
// sets Config.SimClock; no key of nina.yaml reaches that field (yaml:"-"), and without it sim_clock is refused and
// her clock is the machine's.
type simClock struct {
	mu    sync.Mutex
	set   bool      // false: the machine's clock still (no world loaded yet)
	at    time.Time // her time when real was the machine's
	real  time.Time
	speed float64 // her seconds for one of the machine's
}

var harnessClock simClock // the one clock of a start with Config.SimClock

// clockOf is her simulated clock, or nil in a deployed start: every reader of a nil clock reads the machine's.
func clockOf(c Config) *simClock {
	if !c.SimClock {
		return nil
	}
	return &harnessClock
}

func (c *simClock) Now() time.Time {
	if c == nil {
		return time.Now()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now()
}

func (c *simClock) now() time.Time {
	if !c.set {
		return time.Now()
	}
	return c.at.Add(time.Duration(float64(time.Since(c.real)) * c.speed))
}

// voiceClock: the day her voice's turns are told (dialogue.SetClock): a harness's simulated clock, or nil (the
// machine's). Her core tells her voice its clock too (core.clock): with the machine's on her turns, a harness's day
// was told two ways, and "tomorrow" went on the machine's (2026-12-19).
func voiceClock(c Config) func() time.Time {
	if clock := clockOf(c); clock != nil {
		return clock.Now
	}
	return nil
}

// unix is Now as her core reads it (seconds).
func (c *simClock) unix() float64 { return float64(c.Now().UnixNano()) / 1e9 }

// module is Now for a module's clock facility and ticks; nil for a nil clock (wasmplug's own: time.Now).
func (c *simClock) module() func() time.Time {
	if c == nil {
		return nil
	}
	return c.Now
}

// moduleClock is the clock her modules are loaded with: a harness's simulated one, or nil (the machine's).
func (p *procs) moduleClock() func() time.Time {
	if p == nil {
		return nil
	}
	return p.clock.module()
}

// act is the plugin action sim_clock: {"at": "2024-10-15 07:00", "speed": 1} puts her clock at that moment of her
// own zone, moving speed seconds for each of the machine's (default 1); {"advance": seconds} moves it on.
func (c *simClock) act(arg string) error {
	if c == nil {
		return fmt.Errorf("sim_clock: not a harness's start (-simulated-clock): her clock is the machine's")
	}
	var a struct {
		At      string  `json:"at"`
		Speed   float64 `json:"speed"`
		Advance float64 `json:"advance"`
	}
	if err := json.Unmarshal([]byte(arg), &a); err != nil {
		return fmt.Errorf("sim_clock: JSON {at, speed} or {advance} (%v)", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case a.At != "":
		at, err := time.ParseInLocation("2006-01-02 15:04", a.At, time.Local)
		if err != nil {
			return fmt.Errorf("sim_clock: at %q: YYYY-MM-DD HH:MM", a.At)
		}
		if a.Speed <= 0 {
			a.Speed = 1
		}
		c.set, c.at, c.real, c.speed = true, at, time.Now(), a.Speed
	case a.Advance > 0:
		now := c.now()
		if !c.set {
			c.speed = 1
		}
		c.set, c.at, c.real = true, now.Add(time.Duration(a.Advance*float64(time.Second))), time.Now()
	default:
		return fmt.Errorf("sim_clock: at (YYYY-MM-DD HH:MM) or advance (seconds)")
	}
	return nil
}
