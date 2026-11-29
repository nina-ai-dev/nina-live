package app

import (
	"testing"
	"time"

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
