package app

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"

	"github.com/nina-ai-dev/nina-live/discover"
	"gopkg.in/yaml.v3"
)

// MapPath is the home's map: home.map, else with home.discover the discovered one beside her log, else the
// catalog's own (<root>/world/home.map.json, written by hand).
func MapPath(c Config) string {
	switch {
	case c.Home.Map != "":
		return Expand(c.Home.Map)
	case c.Home.Discover:
		return filepath.Join(filepath.Dir(Expand(c.Log)), "home.map.json")
	}
	return filepath.Join(Expand(c.Home.Root), "world", "home.map.json")
}

// HomeMap is the home's map before anything reads it (the deployment calls it first: its Home Assistant client
// lists the registries). With home.discover it discovers the home from fetch's registries (discover.Discover): the
// map written to MapPath, its report beside it (home.discovery.json); the previous map's slots kept (the last
// discovery's, else the catalog's hand-written one). Home Assistant not answering: the last map stays. The map's
// path is also metis-agent's ($METIS_HOME_MAP: the rules' host reads the same map). It returns the path.
func HomeMap(ctx context.Context, c Config, fetch func(context.Context) (discover.Registries, error)) (string, error) {
	path := MapPath(c)
	os.Setenv("METIS_HOME_MAP", path)
	if !c.Home.Discover || fetch == nil {
		return path, nil
	}
	prev := readMap(path)
	if prev == nil {
		prev = readMap(filepath.Join(Expand(c.Home.Root), "world", "home.map.json"))
	}
	var ov discover.Overrides
	if c.Home.Overrides != "" {
		b, err := os.ReadFile(Expand(c.Home.Overrides))
		if err != nil && !os.IsNotExist(err) {
			return path, fmt.Errorf("home.overrides: %w", err)
		}
		if err := yaml.Unmarshal(b, &ov); err != nil {
			return path, fmt.Errorf("home.overrides %s: %w", c.Home.Overrides, err)
		}
	}
	reg, err := fetch(ctx)
	if err != nil {
		if _, serr := os.Stat(path); serr == nil {
			stdlog.Printf("discover: Home Assistant's registries: %v: the last map stays (%s)", err, path)
			return path, nil
		}
		return path, fmt.Errorf("discover: Home Assistant's registries: %w (and no map yet at %s)", err, path)
	}
	m, rep := discover.Discover(reg, prev, ov)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return path, err
	}
	doc := "Discovered from Home Assistant's registries (nina-live discover/): do not edit, correct it in home.overrides."
	if err := writeIfChanged(path, m.JSON(doc)); err != nil {
		return path, err
	}
	rb, _ := json.MarshalIndent(rep, "", " ")
	_ = os.WriteFile(filepath.Join(filepath.Dir(path), "home.discovery.json"), append(rb, '\n'), 0o644)
	stdlog.Printf("discover: %d rooms, %d lights, %d ventilation units, %d TVs; %d left out, %d did not fit (%s)",
		len(m.Rooms), len(m.Lights), len(m.Units), len(m.TVs), len(rep.Skipped), len(rep.Overflow), path)
	for _, o := range rep.Overflow {
		stdlog.Printf("discover: no slot: %s", o)
	}
	return path, nil
}

func readMap(path string) *discover.Map {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m discover.Map
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return &m
}

// writeIfChanged: the same map is not written again (its time is the world's genesis' witness).
func writeIfChanged(path string, b []byte) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(b) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
