package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A tool that switches one kind of device is hers only where her home's map has such a device (the user, 2026-12-14:
// "home media and lights should enter the context only when such device is discovered"; Pascal's voice called the
// TV's tool in a home with none): a map with rooms and no ventilation unit gives no home_air, to her voice or her
// tasks. CONTROLS: with a unit it is there; a map with no room yet (before any discovery) keeps every tool.
func TestADeviceToolIsHersOnlyWhereSuchADeviceWasDiscovered(t *testing.T) {
	r := newRig(t, tasks.Mechanisms{})
	has := func(from string) bool {
		for _, tl := range r.k.HomeToolsFrom(from) {
			if tl.Name == "home_air" {
				return true
			}
		}
		return false
	}
	if !has(FromVoice) {
		t.Skip("the rig's home has no air package")
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	r.k.Cfg.Map = write("none.json", `{"rooms": {"r1": {"name": "kitchen"}}, "units": {}, "lights": {"l1": {}}, "tvs": {}}`)
	if has(FromVoice) || has(FromTask) {
		t.Error("a home with no ventilation unit: home_air given")
	}
	r.k.Cfg.Map = write("unit.json", `{"rooms": {"r1": {"name": "kitchen"}}, "units": {"u1": {"room": "r1"}}, "tvs": {}}`)
	if !has(FromVoice) || !has(FromTask) {
		t.Error("CONTROL: a home with a unit: no home_air")
	}
	r.k.Cfg.Map = write("empty.json", `{"rooms": {}, "units": {}, "tvs": {}}`)
	if !has(FromVoice) {
		t.Error("CONTROL: before any discovery (no room yet): home_air taken away")
	}
}
