package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// With home.discover the map is discovered at the start by the home's plugin, given the last map (the catalog's
// hand-written one before any discovery) and the person's corrections; written beside her log with its report. The
// home not answering: the last map stays. How a home is read is the plugin's (nina-ha-plugin discover/).
func TestTheHomeMapIsDiscoveredAtTheStart(t *testing.T) {
	t.Setenv("METIS_HOME_MAP", "") // restored after: HomeMap sets it for the process
	dir := t.TempDir()
	root := filepath.Join(dir, "catalog")
	os.MkdirAll(filepath.Join(root, "world"), 0o755)
	os.WriteFile(filepath.Join(root, "world", "home.map.json"), []byte(`{"rooms": {"r4": {"name": "kitchen"}}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "over.yaml"), []byte("words: {kitchen: [galley]}\n"), 0o644)
	var c Config
	c.Log, c.Home.Root, c.Home.Discover, c.Home.Overrides = filepath.Join(dir, "nina.db"), root, true, filepath.Join(dir, "over.yaml")
	var gotPrev, gotOv string
	fetch := func(_ context.Context, prev, ov []byte) (*registry.Discovery, error) {
		gotPrev, gotOv = string(prev), string(ov)
		return &registry.Discovery{Map: []byte(`{"rooms": {"r4": {"name": "kitchen", "words": ["galley"]}}}`), Report: []byte(`{"candidates": [{"entity": "light.kitchen", "status": "bound"}]}`)}, nil
	}
	path, err := HomeMap(context.Background(), c, fetch)
	if err != nil || path != filepath.Join(dir, "home.map.json") || os.Getenv("METIS_HOME_MAP") != path {
		t.Fatalf("%s %v (%s)", path, err, os.Getenv("METIS_HOME_MAP"))
	}
	if gotPrev != `{"rooms": {"r4": {"name": "kitchen"}}}` || gotOv != `{"words":{"kitchen":["galley"]}}` { // as JSON: a module reads no YAML
		t.Fatalf("the plugin was given %q and %q", gotPrev, gotOv)
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	if s != `{"rooms": {"r4": {"name": "kitchen", "words": ["galley"]}}}` {
		t.Fatalf("the map: %s", s)
	}
	v := homeView(filepath.Join(dir, "home.discovery.json"))
	if cs, _ := v["candidates"].([]map[string]any); len(cs) != 1 || cs[0]["status"] != "bound" {
		t.Fatalf("her settings' candidates: %v", v)
	}
	os.WriteFile(filepath.Join(dir, "over.yaml"), []byte("words: [\n"), 0o644) // CONTROL: corrections that do not read
	if _, err := HomeMap(context.Background(), c, fetch); err == nil || !strings.Contains(err.Error(), "home.overrides") {
		t.Errorf("overrides that do not read: %v", err)
	}
	os.Remove(filepath.Join(dir, "over.yaml"))
	fetch2 := func(_ context.Context, prev, _ []byte) (*registry.Discovery, error) {
		gotPrev = string(prev)
		return nil, errors.New("down")
	}
	if _, err := HomeMap(context.Background(), c, fetch2); err != nil {
		t.Errorf("the home down with a map: %v", err)
	}
	if gotPrev != s {
		t.Errorf("the last discovery's map was not given: %s", gotPrev)
	}
	if b2, _ := os.ReadFile(path); string(b2) != s {
		t.Error("the last map changed")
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
