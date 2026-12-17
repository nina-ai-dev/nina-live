package nina

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

// Her wake word is on from a fresh install (the user, 2026-12-17): the phone's config chooses it, and its mode is
// the local one, so where the ONNX runtime loads she sleeps until her name; where it does not, fsttm-live's
// prefWake leaves the cloud's mode (TestPrefWakeFallsBack).
func TestHerWakeWordIsOnFromAFreshInstall(t *testing.T) {
	d, err := os.ReadFile("android.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Dialog struct {
			Wake struct{ Mode, Pref, Engine string } `yaml:"wake"`
		} `yaml:"dialog"`
		Prefs map[string]any `yaml:"prefs"`
	}
	if err := yaml.Unmarshal(d, &c); err != nil {
		t.Fatal(err)
	}
	if c.Prefs["wake_word"] != true {
		t.Errorf("prefs.wake_word: %v, want true", c.Prefs["wake_word"])
	}
	if c.Dialog.Wake.Pref != "local" || c.Dialog.Wake.Engine != "oww" {
		t.Errorf("dialog.wake: pref %q engine %q, want local, oww", c.Dialog.Wake.Pref, c.Dialog.Wake.Engine)
	}
	if c.Dialog.Wake.Mode != "cloud" {
		t.Errorf("CONTROL: dialog.wake.mode %q: where the wake word does not load she must still hear through the cloud", c.Dialog.Wake.Mode)
	}
}
