package timers

import (
	"testing"
	"time"
)

// A timer or an alarm without a time that can be read, or with one that has gone, is refused before the rules take a
// slot: the host gave it ONE MINUTE ("wake me at seven" rang in a minute, and not in the morning).
func TestATimerWithoutItsWhenIsNotGivenAMinute(t *testing.T) {
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, time.Local)
	for _, c := range []struct {
		args map[string]any
		ok   bool
	}{
		{map[string]any{"intent": "SET", "minutes": 5.0}, true},
		{map[string]any{"intent": "SET", "minutes": "5"}, true},
		{map[string]any{"intent": "SET", "at": "07:00"}, true},
		{map[string]any{"intent": "SET"}, false},
		{map[string]any{"intent": "SET", "minutes": 0.0}, false},
		{map[string]any{"intent": "SET", "minutes": -3.0}, false},
		{map[string]any{"intent": "SET", "minutes": "a while"}, false},
		{map[string]any{"intent": "ALARM", "at": "07:00"}, true},
		{map[string]any{"intent": "alarm", "at": "seven thirty"}, true},
		{map[string]any{"intent": "ALARM", "at": "2026-12-03T07:00"}, true},
		{map[string]any{"intent": "ALARM", "minutes": 20.0}, true},
		{map[string]any{"intent": "ALARM", "at": "in the morning", "minutes": 20.0}, false}, // it says when, and not readably
		{map[string]any{"intent": "ALARM"}, false},
		{map[string]any{"intent": "ALARM", "at": " "}, false},
		{map[string]any{"intent": "ALARM", "at": "in the morning"}, false},
		{map[string]any{"intent": "ALARM", "at": "today 06:00"}, false},
		{map[string]any{"intent": "ALARM", "at": "2026-11-30T07:00"}, false},
		{map[string]any{"intent": "REMIND", "occasion": "night"}, true},
		{map[string]any{"intent": "CANCEL"}, true},
		{map[string]any{"intent": "QUERY"}, true},
	} {
		if msg := checkAt("home_timers", c.args, now); (msg == "") != c.ok {
			t.Errorf("%v: passes %v, want %v (%q)", c.args, msg == "", c.ok, msg)
		}
	}
	if checkAt("home_lights", map[string]any{"intent": "SET"}, now) != "" {
		t.Error("another card's call is not the timers'")
	}
}
