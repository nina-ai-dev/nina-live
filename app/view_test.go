package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/timers"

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
