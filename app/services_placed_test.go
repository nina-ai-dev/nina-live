package app

import (
	"os"
	"path/filepath"
	"testing"
)

// A plugin's services are on the app's streams (app://NAME), unless this device's ~/.config/nina/services.yaml places
// one elsewhere (a developer's adb reverse); a name the plugin does not declare is never added.
func TestAPluginsServicesArePlacedOnTheAppOrByTheDevice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: x\nsystem:\n  services:\n    - name: chair\n    - name: mpd\n"), 0o644)
	got := placedServices(serviceNames(dir))
	if len(got) != 2 || got["chair"] != "app://chair" || got["mpd"] != "app://mpd" {
		t.Fatalf("without a table: %v", got)
	}
	os.MkdirAll(filepath.Join(home, ".config/nina"), 0o755)
	os.WriteFile(filepath.Join(home, ".config/nina/services.yaml"), []byte("chair: tcp://127.0.0.1:7600\nbroker: tcp://127.0.0.1:1\n"), 0o644)
	got = placedServices(serviceNames(dir))
	if len(got) != 2 || got["chair"] != "tcp://127.0.0.1:7600" || got["mpd"] != "app://mpd" {
		t.Fatalf("with the device's table: %v", got)
	}
	if len(placedServices(serviceNames(t.TempDir()))) != 0 {
		t.Fatal("CONTROL: a plugin that names none got some")
	}
}
