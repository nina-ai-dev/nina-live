package market

import (
	"os"
	"path/filepath"
	"testing"
)

// A save that never reached the disk (an AVD stopped mid-way: installed_plugins.json of 0 bytes, 2026-12-18) leaves
// her market working: the last good copy is read; with none, an empty file reads as nothing kept. CONTROL: a broken
// file with no good copy is still an error, not silently nothing.
func TestASaveThatNeverReachedTheDiskLeavesHerMarketWorking(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	p := filepath.Join(s.Root, "installed_plugins.json")
	read := func() (map[string]Installed, error) {
		m := map[string]Installed{}
		return m, s.load("installed_plugins.json", &m)
	}
	if err := s.save("installed_plugins.json", map[string]Installed{"persona-elio": {Version: "0.2.0"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.save("installed_plugins.json", map[string]Installed{"persona-elio": {Version: "0.2.0"}, "news": {Version: "1"}}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, nil, 0o644) // the last save lost
	if m, err := read(); err != nil || m["persona-elio"].Version != "0.2.0" {
		t.Fatalf("empty: the last good copy: %v %v", m, err)
	}
	os.WriteFile(p, []byte("{\"persona-el"), 0o644)
	if m, err := read(); err != nil || m["persona-elio"].Version != "0.2.0" {
		t.Fatalf("broken: the last good copy: %v %v", m, err)
	}
	os.Remove(p) // between the two renames
	if m, err := read(); err != nil || m["persona-elio"].Version != "0.2.0" {
		t.Fatalf("missing: the last good copy: %v %v", m, err)
	}
	os.Remove(p + ".bak")
	os.WriteFile(p, nil, 0o644)
	if m, err := read(); err != nil || len(m) != 0 {
		t.Fatalf("empty, no copy: nothing kept, no error: %v %v", m, err)
	}
	if err := s.save("installed_plugins.json", map[string]Installed{"x": {}}); err != nil {
		t.Fatal(err) // and her market saves again over it
	}
	os.Remove(p + ".bak")
	os.WriteFile(p, []byte("{\"x\""), 0o644)
	if _, err := read(); err == nil {
		t.Error("CONTROL: a broken file with no good copy reads as nothing")
	}
}
