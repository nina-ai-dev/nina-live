package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Her premises (premises-binding): the config's role picks the plugin that binds her to it; with no role, the only one
// that binds; a plugin turned off binds nothing. CONTROLS: a role nobody binds is an error (she starts premise-free);
// two that bind with no role are an error; a charter leaving its plugin is refused.
func TestHerPremisesFromTheMachinesRole(t *testing.T) {
	dir := t.TempDir()
	mk := func(name, manifest string) Plugin {
		d := filepath.Join(dir, name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte(manifest), 0o644)
		return Plugin{Name: name, Path: d}
	}
	ha := mk("home-assistant", "name: home-assistant\nbinds: {premises: house, role: housekeeper, charter: charter/house.md, tasks: {plugins: [home-assistant, tuya]}}\n")
	off := mk("office-worker", "name: office-worker\nkind: knowledge\nbinds: {premises: office, role: community-organizer, called: communication assistant}\n")
	g := mk("google-services", "name: google-services\n")
	bad := mk("evil", "name: evil\nbinds: {premises: lair, charter: ../../etc/passwd}\n")
	var warned []string
	warn := func(f string, a ...any) { warned = append(warned, f) }

	b, err := activeBinding("house", []Plugin{g, ha, off}, nil, warn)
	if err != nil || b.Plugin != "home-assistant" || !strings.HasSuffix(b.charterPath(), filepath.Join("home-assistant", "charter", "house.md")) || len(b.Tasks.Plugins) != 2 {
		t.Fatalf("house: %+v %v", b, err)
	}
	if b, err := activeBinding("office", []Plugin{g, ha, off}, nil, warn); err != nil || b.Plugin != "office-worker" || b.Called != "communication assistant" || b.charterPath() != "" {
		t.Fatalf("office: %+v %v", b, err)
	}
	if b, err := activeBinding("", []Plugin{g, ha}, nil, warn); err != nil || b.Plugin != "home-assistant" {
		t.Fatalf("no role, one binds: %+v %v", b, err)
	}
	if b, err := activeBinding("", []Plugin{g}, nil, warn); err != nil || b != nil {
		t.Fatalf("none binds: premise-free: %+v %v", b, err)
	}
	if b, err := activeBinding("house", []Plugin{g, ha}, map[string]bool{"home-assistant": true}, warn); err == nil || b != nil {
		t.Errorf("CONTROL: its plugin off: %+v %v", b, err)
	}
	if _, err := activeBinding("", []Plugin{ha, off}, nil, warn); err == nil || !strings.Contains(err.Error(), "say which") {
		t.Errorf("CONTROL: two bind, no role: %v", err)
	}
	if b, _ := activeBinding("lair", []Plugin{bad}, nil, warn); b != nil || len(warned) == 0 {
		t.Errorf("CONTROL: a charter leaving its plugin: %+v %v", b, warned)
	}
}

// An installed plugin its premises do not admit is named, so her log says why it is not started (pero, 2026-12-08:
// the office's tuya plugin vanished without a line once office-worker bound her there).
func TestBindingRefusedNamesUnadmittedPlugins(t *testing.T) {
	b := &binding{Plugin: "office-worker", Binds: Binds{Premises: "office", Composition: "domains/composition.yaml"}}
	b.Tasks.Plugins = []string{"google-services", "communication", "host"}
	listed := []Plugin{{Name: "office-worker"}, {Name: "google-services"}, {Name: "tuya"}, {Name: "host"}, {Name: "communication"}}
	if got := b.refused(listed); !slices.Equal(got, []string{"tuya"}) {
		t.Fatalf("refused = %v, want [tuya]", got)
	}
	if got := len(b.runtimePlugins(listed)); got != 4 {
		t.Fatalf("runtimePlugins kept %d, want 4", got)
	}
	var free *binding // premise-free: everything admitted, nothing refused
	if got := free.refused(listed); len(got) != 0 {
		t.Fatalf("premise-free refused = %v, want none", got)
	}
}
