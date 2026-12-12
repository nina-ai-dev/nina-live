package market

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAPluginsCategory(t *testing.T) {
	for c, want := range map[string]bool{"persons": true, "skills/home": true, "services/google": true, "management/her-machines": true,
		"": false, "games": false, "skills/": false, "skills/Home": false, "skills/home/kitchen": false, "/home": false} {
		if ValidCategory(c) != want {
			t.Errorf("%q: valid %v", c, !want)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: x\ncategory: management/devices\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := t.TempDir() // a version from before categories
	if err := os.WriteFile(filepath.Join(old, "plugin.yaml"), []byte("name: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		e    Entry
		dir  string
		want string
	}{
		{"its own word, whatever the listing's", Entry{Category: "skills/home"}, dir, "management/devices"},
		{"its own, the listing without one", Entry{}, dir, "management/devices"},
		{"not here yet: the listing's", Entry{Category: "skills/home"}, "", "skills/home"},
		{"here without one: the listing's", Entry{Category: "skills/home"}, old, "skills/home"},
		{"an unknown branch is no word", Entry{Category: "games/chess"}, old, ""},
		{"a persona needs none", Entry{Kind: "persona"}, "", "persons"},
		{"none", Entry{Kind: "full"}, t.TempDir(), ""},
	} {
		if got := CategoryOf(c.e, c.dir); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
