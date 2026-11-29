package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/discover"
)

// With home.discover the map is discovered at the start, beside her log, its slots seeded by the catalog's
// hand-written map; Home Assistant not answering, the last map stays.
func TestTheHomeMapIsDiscoveredAtTheStart(t *testing.T) {
	t.Setenv("METIS_HOME_MAP", "") // restored after: HomeMap sets it for the process
	dir := t.TempDir()
	root := filepath.Join(dir, "catalog")
	os.MkdirAll(filepath.Join(root, "world"), 0o755)
	// the hand-written map put the kitchen light on l7
	// (with a hand-written map's notes, which a section of the map's form cannot read: the slots read all the same)
	os.WriteFile(filepath.Join(root, "world", "home.map.json"), []byte(`{"rooms": {"r4": {"name": "kitchen"}},
		"lights": {"l7": {"room": "r4", "entity": "light.kitchen", "words": ["kitchen light"]}, "l1": {"room": "r4", "entity": null}},
		"thermometers": {"r4": null, "_note": "not wired"}, "radar": {"r4": null}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "over.yaml"), []byte("words: {kitchen: [galley]}\n"), 0o644)
	var c Config
	c.Log, c.Home.Root, c.Home.Discover, c.Home.Overrides = filepath.Join(dir, "nina.db"), root, true, filepath.Join(dir, "over.yaml")
	reg := discover.Registries{Areas: []discover.Area{{ID: "hall", Name: "Hall"}, {ID: "kitchen", Name: "Kitchen"}},
		Entities: []discover.Entity{{ID: "light.hall", Area: "hall"}, {ID: "light.kitchen", Area: "kitchen"}}}
	path, err := HomeMap(context.Background(), c, func(context.Context) (discover.Registries, error) { return reg, nil })
	if err != nil || path != filepath.Join(dir, "home.map.json") || os.Getenv("METIS_HOME_MAP") != path {
		t.Fatalf("%s %v (%s)", path, err, os.Getenv("METIS_HOME_MAP"))
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	for _, want := range []string{`"r4": {"name":"kitchen","words":["kitchen","galley"]`, `"l7": {"room":"r4"`, `"l1": {"room":"r1"`} {
		if !strings.Contains(s, want) {
			t.Errorf("the map lacks %s:\n%s", want, s)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "home.discovery.json")); err != nil {
		t.Error("no report")
	}
	if _, err := HomeMap(context.Background(), c, func(context.Context) (discover.Registries, error) { return discover.Registries{}, errors.New("down") }); err != nil {
		t.Errorf("Home Assistant down with a map: %v", err)
	}
	if b2, _ := os.ReadFile(path); string(b2) != s {
		t.Error("the last map changed")
	}
}

// Her plugins' view lists every candidate the last discovery saw (read only).
func TestHerPluginsViewListsTheHomesCandidates(t *testing.T) {
	t.Setenv("METIS_HOME_MAP", "")
	dir := t.TempDir()
	var c Config
	c.Log, c.Home.Root, c.Home.Discover = filepath.Join(dir, "nina.db"), filepath.Join(dir, "catalog"), true
	reg := discover.Registries{Areas: []discover.Area{{ID: "kitchen", Name: "Kitchen"}},
		Entities: []discover.Entity{{ID: "light.kitchen", Area: "kitchen"}}}
	if _, err := HomeMap(context.Background(), c, func(context.Context) (discover.Registries, error) { return reg, nil }); err != nil {
		t.Fatal(err)
	}
	v := homeView(filepath.Join(dir, "home.discovery.json"))
	cs, _ := v["candidates"].([]discover.Candidate)
	seen := map[string]string{}
	for _, x := range cs {
		seen[x.Entity] = x.Status
	}
	if seen["light.kitchen"] != "bound" || seen["kitchen"] != "bound" {
		t.Fatalf("candidates: %v", seen)
	}
}

// With home.discover and nothing to discover from (no home's plugin, a tablet without one), the catalog's map until a
// discovery has written one.
func TestNoHomesPluginTheCatalogsMap(t *testing.T) {
	t.Setenv("METIS_HOME_MAP", "")
	dir := t.TempDir()
	var c Config
	c.Log, c.Home.Root, c.Home.Discover = filepath.Join(dir, "nina.db"), filepath.Join(dir, "catalog"), true
	path, err := HomeMap(context.Background(), c, nil)
	if err != nil || path != filepath.Join(dir, "catalog", "world", "home.map.json") || os.Getenv("METIS_HOME_MAP") != path {
		t.Fatalf("%s %v", path, err)
	}
	os.WriteFile(filepath.Join(dir, "home.map.json"), []byte("{}"), 0o644)
	if path, _ := HomeMap(context.Background(), c, nil); path != filepath.Join(dir, "home.map.json") {
		t.Fatalf("the last discovery's: %s", path)
	}
}
