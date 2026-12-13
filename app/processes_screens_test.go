package app

import (
	"maps"
	"testing"
)

// Her plugins' lines are on her screens too (Pascal, 2026-12-13: the Agenda card was always empty: her calendar's
// line reached her voice and never her screens' view). A line told before her screens' view is there is kept, and
// given to it when it comes; after, each goes at once. CONTROL: her world gets every line as before.
func TestAPluginsLineIsOnHerScreensToo(t *testing.T) {
	var world []string
	screens := map[string]string{}
	p := &procs{logf: func(string, ...any) {}, tokens: map[string]string{"tok": "google-services"},
		observe: func(key, line string) { world = append(world, key) }}
	if ok, err := p.Action("observe", `{"token":"tok","key":"google_calendar","line":"calendar, the next two days: Mon 20:00 Dentist"}`); !ok || err != nil {
		t.Fatal(ok, err)
	}
	p.toScreens(func(key, line string) { screens[key] = line })
	if screens["plugin:google_calendar"] != "calendar, the next two days: Mon 20:00 Dentist" {
		t.Fatalf("a line told before her screens: %v", screens)
	}
	p.Action("observe", `{"token":"tok","key":"google_tasks","line":"tasks: milk"}`)
	want := map[string]string{"plugin:google_calendar": "calendar, the next two days: Mon 20:00 Dentist", "plugin:google_tasks": "tasks: milk"}
	if !maps.Equal(screens, want) {
		t.Fatalf("her screens: %v", screens)
	}
	if len(world) != 2 {
		t.Errorf("CONTROL: her world: %v", world)
	}
}
