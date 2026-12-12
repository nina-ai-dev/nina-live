package market

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAPluginsTag(t *testing.T) {
	own, old := t.TempDir(), t.TempDir() // old: a version from before categories
	for d, y := range map[string]string{own: "name: x\ncategory: management/devices\n", old: "name: x\n"} {
		if err := os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte(y), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ name, listed, dir, want string }{
		{"its own word, whatever the listing's", "skills/home", own, "management/devices"},
		{"its own, the listing without one", "", own, "management/devices"},
		{"not here yet: the listing's", "skills/home", "", "skills/home"},
		{"here without one: the listing's", "skills/home", old, "skills/home"},
		{"a branch alone", "persons", "", "persons"},
		{"none", "", old, ""},
		{"no tag: a case, a third level, an empty group", "Skills", "", ""},
		{"", "skills/home/kitchen", "", ""},
		{"", "skills/", "", ""},
	} {
		if got := CategoryOf(Entry{Category: c.listed}, c.dir); got != c.want {
			t.Errorf("%s: %q gives %q, want %q", c.name, c.listed, got, c.want)
		}
	}
}

// The enumeration is the marketplaces': the official one's order first, another's branches and groups after.
func TestTheCategoriesAreTheMarketplaces(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	known := map[string]Known{}
	for n, m := range map[string]struct{ from, categories string }{
		"a-side":       {"/somewhere", `[{"name": "games", "title": "Games"}, {"name": "skills", "title": "Not this", "groups": [{"name": "garden"}]}, {"name": "Bad Name"}]`},
		"nina-plugins": {Official, `[{"name": "skills", "title": "Skills", "groups": [{"name": "home", "title": "Home"}]}, {"name": "persons"}]`},
	} {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, ".nina-plugin"), 0o755)
		os.WriteFile(filepath.Join(dir, ManifestPath), []byte(`{"name": "`+n+`", "owner": {"name": "o"}, "categories": `+m.categories+`, "plugins": []}`), 0o644)
		known[n] = Known{From: m.from, Dir: dir}
	}
	if s.Categories() != nil {
		t.Fatal("no marketplace: no categories")
	}
	if err := s.save("known_marketplaces.json", known); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(s.Categories())
	if want := `[{"name":"skills","title":"Skills","groups":[{"name":"home","title":"Home"},{"name":"garden"}]},{"name":"persons"},{"name":"games","title":"Games"}]`; string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
