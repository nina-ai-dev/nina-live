package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// MapPath is the home's map as she reads it: home.map, else with home.discover the discovered one beside her log
// (until one is discovered, the catalog's, a bound premises' own: a first start with nothing to discover from, the tablet's without Home
// Assistant), else the catalog's own (<root>/world/home.map.json, written by hand).
func MapPath(c Config) string {
	p := mapTarget(c)
	if c.Home.Map == "" && c.Home.Discover {
		if _, err := os.Stat(p); err != nil {
			return catalogMap(c)
		}
	}
	return p
}

// mapTarget is where discovery writes the map (home.map, else beside her log), and where she reads it once written.
func mapTarget(c Config) string {
	switch {
	case c.Home.Map != "":
		return Expand(c.Home.Map)
	case c.Home.Discover:
		return filepath.Join(filepath.Dir(Expand(c.Log)), "home.map.json")
	}
	return catalogMap(c)
}

// catalogMap: the map written by hand, read until one is discovered: a bound premises' own (Home.Fallback), else the
// catalog's.
func catalogMap(c Config) string {
	if c.Home.Fallback != "" {
		return c.Home.Fallback
	}
	return filepath.Join(Expand(c.Home.Root), "world", "home.map.json")
}

// HomeMap is the home's map before anything reads it (the deployment calls it first). With home.discover, fetch (the
// home's plugin: registry.Home's Discover) discovers it, given the last map (the last discovery's, else the catalog's
// hand-written one: its slots kept) and the person's corrections (home.overrides): the map written to MapPath, its
// report beside it (home.discovery.json). The home not answering: the last map stays. The map's path is also
// metis-agent's ($METIS_HOME_MAP: the rules' host reads the same map). It returns the path. How a home is read is
// the plugin's (nina-ha-plugin discover/, 2026-12-03); the persona keeps the map.
func HomeMap(ctx context.Context, c Config, fetch func(ctx context.Context, prev, overrides []byte) (*registry.Discovery, error)) (string, error) {
	if !c.Home.Discover || fetch == nil { // nothing to discover from: the map she reads (MapPath: the last discovery's, else the catalog's)
		path := MapPath(c)
		os.Setenv("METIS_HOME_MAP", path)
		return path, nil
	}
	path := mapTarget(c)
	os.Setenv("METIS_HOME_MAP", path)
	if err := discoverInto(ctx, c, path, path, fetch); err != nil {
		var none notFound
		if !errors.As(err, &none) {
			return path, err
		}
		if _, serr := os.Stat(path); serr == nil {
			stdlog.Printf("discover: %v: the last map stays (%s)", err, path)
			return path, nil
		}
		return path, fmt.Errorf("discover: %w (and no map yet at %s)", err, path)
	}
	return path, nil
}

// discoverInto: a discovery over the map at path, its map written to out: path itself before she starts, or beside it
// while she runs (homelast.go), and then only one that differs.
func discoverInto(ctx context.Context, c Config, path, out string, fetch func(ctx context.Context, prev, overrides []byte) (*registry.Discovery, error)) error {
	prev, err := os.ReadFile(path)
	if err != nil {
		prev, _ = os.ReadFile(catalogMap(c))
	}
	var ov []byte
	if c.Home.Overrides != "" {
		if ov, err = os.ReadFile(Expand(c.Home.Overrides)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("home.overrides: %w", err)
		}
		if ov, err = overridesJSON(ov); err != nil {
			return fmt.Errorf("home.overrides: %w", err)
		}
	}
	d, err := fetch(ctx, prev, ov)
	if err != nil {
		return notFound{err}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if out != path && string(prev) == string(d.Map) {
		os.Remove(out)
	} else if err := writeIfChanged(out, d.Map); err != nil {
		return err
	} else if out != path {
		stdlog.Printf("discover: the home changed: its new map is hers at her next start")
	}
	_ = os.WriteFile(filepath.Join(filepath.Dir(path), "home.discovery.json"), d.Report, 0o644)
	stdlog.Printf("discover: %s (%s)", d.Summary, path)
	for _, n := range d.Notes {
		stdlog.Printf("discover: %s", n)
	}
	return nil
}

// notFound: the home's plugin found nothing (Home Assistant away, not signed in): the last map serves.
type notFound struct{ error }

func (e notFound) Unwrap() error { return e.error }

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

// homeView is the last discovery for her settings: every candidate, read only (the market view's home: what she
// controls; the user, 2026-11-29: Home Assistant's token decides what she may reach, not a filter of hers).
func homeView(path string) map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var rep struct {
		Candidates []map[string]any `json:"candidates"`
	}
	if json.Unmarshal(b, &rep) != nil {
		return nil
	}
	return map[string]any{"candidates": rep.Candidates}
}

// overridesJSON is the person's corrections (home.overrides, YAML) as JSON for the home's provider: a module reads JSON
// with Nina's facilities and carries no YAML (docs/design/plugin-unification.md); a process or a linked plugin that
// reads YAML reads the JSON as well (JSON is YAML). Empty: none.
func overridesJSON(b []byte) ([]byte, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, nil
	}
	var v any
	if err := yaml.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	j, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("not a map of words and exclusions: %w", err)
	}
	return j, nil
}
