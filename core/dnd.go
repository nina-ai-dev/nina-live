package core

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Do-not-disturb has three sources (the maintainer, 2026-12-07): the switch on her settings, the time spans kept
// there (as a phone has them: from, to, the days), and the person's phone through Nina Pocket. Any of them asks
// it; the world is told once, when what they ask together changes (quiet.go: DND), with which of them it was.

// DNDSpan: do-not-disturb from From to To ("HH:MM", her machine's local time; To before From: until To the next
// day) on Days (0 Sunday .. 6 Saturday, the day it starts; none: every day). Off: kept, not in use.
type DNDSpan struct {
	Name string `json:"name,omitempty"`
	From string `json:"from"`
	To   string `json:"to"`
	Days []int  `json:"days,omitempty"`
	Off  bool   `json:"off,omitempty"`
}

func minuteOf(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("%q is not a time of day (HH:MM)", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

func (s DNDSpan) check() error {
	from, err := minuteOf(s.From)
	if err != nil {
		return err
	}
	to, err := minuteOf(s.To)
	if err != nil {
		return err
	}
	if from == to {
		return fmt.Errorf("from %s to %s is no time at all", s.From, s.To)
	}
	for _, d := range s.Days {
		if d < 0 || d > 6 {
			return fmt.Errorf("day %d: 0 (Sunday) to 6 (Saturday)", d)
		}
	}
	return nil
}

func (s DNDSpan) on(day time.Weekday) bool {
	if len(s.Days) == 0 {
		return true
	}
	for _, d := range s.Days {
		if time.Weekday(d) == day {
			return true
		}
	}
	return false
}

// At: is the span asking at NOW.
func (s DNDSpan) At(now time.Time) bool {
	if s.Off || s.check() != nil {
		return false
	}
	from, _ := minuteOf(s.From)
	to, _ := minuteOf(s.To)
	m, day := now.Hour()*60+now.Minute(), now.Weekday()
	if from < to {
		return s.on(day) && m >= from && m < to
	}
	return (s.on(day) && m >= from) || (s.on((day+6)%7) && m < to) // over midnight: started today, or yesterday
}

// dndSpans reads the settings card's spans: a JSON list of {name, from, to, days, off}.
func dndSpans(arg string) ([]DNDSpan, error) {
	var spans []DNDSpan
	if strings.TrimSpace(arg) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(arg), &spans); err != nil {
		return nil, fmt.Errorf("dnd_spans: %v (a JSON list of {name, from, to, days, off})", err)
	}
	for i, s := range spans {
		if err := s.check(); err != nil {
			return nil, fmt.Errorf("dnd_spans: %d: %v", i+1, err)
		}
	}
	return spans, nil
}

// DNDFrom: a source says do-not-disturb is ON or off: the person's phone (REF "phone"), or her settings' switch
// (any other REF), which is kept with her settings.
func (k *Core) DNDFrom(on bool, ref string) error {
	if strings.HasPrefix(ref, "phone") {
		k.mu.Lock()
		k.dndPhone = on
		k.mu.Unlock()
		return k.dndSync(true)
	}
	k.mu.Lock()
	st := k.settings
	k.mu.Unlock()
	st.DND = on
	if err := k.applySettings(st); err != nil {
		return err
	}
	k.Log.Append(k.Cfg.Now(), "settings", "set", "dnd", "", st, 1)
	return k.dndSync(true)
}

// dndNow: what the sources ask together, and which of them (the switch first, then the phone, then a span).
func (k *Core) dndNow() (on bool, why string) {
	now := time.Unix(int64(k.Cfg.Now()), 0)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.settings.DND {
		return true, "settings"
	}
	if k.dndPhone {
		return true, "phone"
	}
	for i, s := range k.settings.DNDSpans {
		if s.At(now) {
			if s.Name != "" {
				return true, "schedule " + s.Name
			}
			return true, fmt.Sprintf("schedule %d", i+1)
		}
	}
	return false, ""
}

// dndSync tells the world and her screens when what is asked changed (each beat, and when a source spoke: FORCE).
// Nothing asked at her start is not told: the world has it so already.
func (k *Core) dndSync(force bool) error {
	on, why := k.dndNow()
	k.mu.Lock()
	first := !k.dndKnown
	changed := first || on != k.dndOn || why != k.dndWhy
	told := k.dndOn
	k.dndOn, k.dndWhy, k.dndKnown = on, why, true
	k.mu.Unlock()
	var err error
	if (first && on) || (!first && on != told) || (force && on != told) || (force && first) {
		if why == "" {
			why = "settings"
		}
		err = k.DND(on, why)
	}
	if changed || force {
		k.settingsNow()
	}
	return err
}

// dndView: for her settings card: the switch, the spans, the phone, and whether it is asked now and by which.
func (k *Core) dndView() map[string]any {
	on, why := k.dndNow()
	k.mu.Lock()
	defer k.mu.Unlock()
	spans := k.settings.DNDSpans
	if spans == nil {
		spans = []DNDSpan{}
	}
	return map[string]any{"on": k.settings.DND, "phone": k.dndPhone, "spans": spans, "now": on, "why": why}
}
