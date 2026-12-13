package agenda

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeCal struct{ events []string }

func (f *fakeCal) CreateEvent(_ context.Context, id, summary, start, end, note string) error {
	f.events = append(f.events, summary+" "+start)
	return nil
}
func (f *fakeCal) AddItem(context.Context, string, string, string, string) error { return nil }
func (f *fakeCal) RemoveItem(context.Context, string, string) error              { return nil }
func (f *fakeCal) Items(context.Context, string) ([]string, error)               { return nil, ErrNoItems }

// An event asked for with no day and no time said is put nowhere: her time is never made up (Pascal, 2026-12-13:
// "invite X to my Zebra review event" also put a "Zebra review event" at the next hour). Its outcome is refused, in
// words that ask the person when, or note they asked for no new event. CONTROL: the same event with its time said is
// put on the calendar at that time.
func TestAnEventWithNoTimeSaidIsAskedNotMadeUp(t *testing.T) {
	cal := &fakeCal{}
	var saved []Write
	h := &Host{Entities: map[string]string{"nina_cal": "primary"}, Names: map[string]string{"nina_cal": "my calendar"},
		Backend: cal, Save: func(w Write) { saved = append(saved, w) },
		Now: func() time.Time { return time.Date(2026, 12, 13, 13, 40, 0, 0, time.Local) }}

	h.write("event", "nina_cal", map[string]any{"summary": "Zebra review"})
	if len(cal.events) != 0 {
		t.Fatalf("an event with no time said was made: %v", cal.events)
	}
	status, text := h.Told(saved[len(saved)-1])
	if status != "refused" || !strings.Contains(text, "no time was said") || !strings.Contains(text, "Zebra review") {
		t.Fatalf("no time said: %s %q", status, text)
	}
	if len(h.failed) != 0 {
		t.Fatalf("an unsaid time is not the calendar failing: %v", h.failed)
	}

	// a day with no time is no time said (Pascal, 2026-12-13: due "2026-12-14" made the event at midnight)
	h.write("event", "nina_cal", map[string]any{"summary": "Zebra review", "due": "2026-12-14"})
	if len(cal.events) != 0 {
		t.Fatalf("an event with a day alone was made: %v", cal.events)
	}
	if status, _ := h.Told(saved[len(saved)-1]); status != "refused" {
		t.Fatalf("a day alone: %s", status)
	}

	h.write("event", "nina_cal", map[string]any{"summary": "Zebra review", "start": "2026-12-14T20:00"})
	if len(cal.events) != 1 || cal.events[0] != "Zebra review 2026-12-14 20:00:00" {
		t.Fatalf("CONTROL: its time said: %v", cal.events)
	}
	if status, _ := h.Told(saved[len(saved)-1]); status != "" {
		t.Fatalf("CONTROL: made: %s", status)
	}
}
