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
	for _, c := range []struct {
		name string
		e    Entry
		dir  string
		want string
	}{
		{"the listing's word first", Entry{Category: "skills/home"}, dir, "skills/home"},
		{"then its own", Entry{}, dir, "management/devices"},
		{"a listing's unknown branch is no word", Entry{Category: "games/chess"}, dir, "management/devices"},
		{"a persona needs none", Entry{Kind: "persona"}, "", "persons"},
		{"none", Entry{Kind: "full"}, t.TempDir(), ""},
	} {
		if got := CategoryOf(c.e, c.dir); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
