package routines

import (
	"strings"
	"testing"
)

// A routine at the sun's hour is one time in the world's schedule, set again at each firing (the hour moves with the
// days); with no place for the sun there is no such routine.
func TestARoutineAtSunset(t *testing.T) {
	r := newRig(t, nil)
	step := []Step{{Card: "home_scenes", Args: map[string]any{"intent": "MOOD", "mood": "evening"}}}
	if err := r.h.Install(Def{Name: "dusk", When: When{Sun: "sunset", Offset: -1800}, Steps: step}); err == nil {
		t.Fatal("a sunset with no place")
	}
	if _, err := r.h.parse(map[string]any{"name": "x", "at": "sunset"}); err == nil || !strings.Contains(err.Error(), "no place") {
		t.Fatalf("words to a sunset with no place: %v", err)
	}
	r.h.Sun = func(after float64, what string) (float64, bool) { // a sunset each 86400 s, the first at 5000
		for s := 5000.0; ; s += 86400 {
			if s > after {
				return s, what == "sunset"
			}
		}
	}
	d, err := r.h.parse(map[string]any{"name": "dusk", "at": "sunset", "offset": -30.0, "steps": `[{"card":"home_scenes","intent":"MOOD","mood":"evening"}]`})
	if err != nil || d.When.Sun != "sunset" || d.When.Offset != -1800 {
		t.Fatalf("parsed %+v, %v", d, err)
	}
	if got := Moment(*d); got != "30 minutes before sunset, daily" {
		t.Fatalf("its moment in words: %q", got)
	}
	if err := r.h.Install(Def{Name: "dusk", When: d.When, Steps: step}); err != nil {
		t.Fatal(err)
	}
	if e := r.sched["m:dusk"]; e.At != 5000-1800 {
		t.Fatalf("scheduled at %v", e.At)
	}
	r.mu.Lock()
	r.now = 3200
	r.mu.Unlock()
	r.h.Due("m:dusk")
	r.settle()
	if len(r.calls) != 1 {
		t.Fatalf("calls %v", r.calls)
	}
	if e := r.sched["m:dusk"]; e.At != 5000+86400-1800 {
		t.Fatalf("tomorrow's at %v", e.At)
	}
}

// A routine that names a gap ("at most once in …") is not started again within it of its last start, and says so in
// its log; after the gap it starts again. One that names none starts at each of its moments.
func TestARoutineIsNotStartedAgainWithinItsGap(t *testing.T) {
	r := newRig(t, nil)
	step := []Step{{Card: "home_lights", Args: map[string]any{"intent": "ON"}}}
	d, err := r.h.parse(map[string]any{"name": "hall", "on": "hall.presence", "to": "yes", "gap": 1.0, "steps": `[{"card":"home_lights","intent":"ON"}]`})
	if err != nil || d.When.Gap != 60 || !strings.Contains(Moment(*d), "at most once in a minute") {
		t.Fatalf("parsed %+v %q, %v", d, Moment(*d), err)
	}
	if err := r.h.Install(Def{Name: "hall", When: d.When, Steps: step}); err != nil {
		t.Fatal(err)
	}
	fire := func(at float64) {
		r.mu.Lock()
		r.now = at
		r.mu.Unlock()
		r.h.Due("m:hall")
		r.settle()
	}
	fire(2000)
	fire(2020) // 20 s later: within its gap
	if len(r.calls) != 1 {
		t.Fatalf("started again within the gap: %v", r.calls)
	}
	var why string
	for _, e := range r.log {
		if e.Kind == "ignored" {
			why = e.Why
		}
	}
	if !strings.Contains(why, "ago") {
		t.Fatalf("not said why: %q (%v)", why, r.kinds())
	}
	fire(2061)
	if len(r.calls) != 2 {
		t.Fatalf("not started after the gap: %v", r.calls)
	}
}
