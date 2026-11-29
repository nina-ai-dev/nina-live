package app

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"
	"strings"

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
	// what her settings left out ("what Nina may control": the home-assistant plugin's exclude, ids comma separated):
	// left out of the map, so her rules do not know it and she cannot switch it (the actuation policy, 2026-11-29)
	ov.Exclude = append(ov.Exclude, splitIDs(PluginConfig("home-assistant")["exclude"])...)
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

// readMap is a previous map, for its slots: section by section, a section that does not read (a hand-written map's
// notes among its entries: Pascal's "_note" in thermometers) left out, never the whole map (it was, 2026-11-29: the
// discovery then gave every room a new slot).
func readMap(path string) *discover.Map {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var secs map[string]json.RawMessage
	if json.Unmarshal(b, &secs) != nil {
		return nil
	}
	m := &discover.Map{}
	each := func(name string, put func(k string, raw json.RawMessage) error) {
		var raw map[string]json.RawMessage
		if json.Unmarshal(secs[name], &raw) != nil {
			return
		}
		for k, v := range raw {
			if len(k) > 0 && k[0] != '_' {
				_ = put(k, v)
			}
		}
	}
	m.Rooms, m.Lights, m.Units, m.TVs = map[string]discover.Room{}, map[string]discover.Dev{}, map[string]discover.Unit{}, map[string]discover.Dev{}
	each("rooms", func(k string, v json.RawMessage) error {
		var r discover.Room
		err := json.Unmarshal(v, &r)
		m.Rooms[k] = r
		return err
	})
	each("lights", func(k string, v json.RawMessage) error {
		var d discover.Dev
		err := json.Unmarshal(v, &d)
		m.Lights[k] = d
		return err
	})
	each("units", func(k string, v json.RawMessage) error {
		var u discover.Unit
		err := json.Unmarshal(v, &u)
		m.Units[k] = u
		return err
	})
	each("tvs", func(k string, v json.RawMessage) error {
		var d discover.Dev
		err := json.Unmarshal(v, &d)
		m.TVs[k] = d
		return err
	})
	var th map[string]any
	if json.Unmarshal(secs["thresholds"], &th) == nil {
		m.Thresholds = th
	}
	return m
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

// splitIDs is a comma separated list of ids.
func splitIDs(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// homeView is the last discovery for her settings: every candidate and what is left out (the market view's home).
func homeView(path string) map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var rep discover.Report
	if json.Unmarshal(b, &rep) != nil {
		return nil
	}
	return map[string]any{"candidates": rep.Candidates, "exclude": splitIDs(PluginConfig("home-assistant")["exclude"])}
}
