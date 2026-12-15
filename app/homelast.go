package app

// Her home as it was last found, at her start (the user, 2026-12-14: "yes to background home map"). A discovery asks
// each provider for everything it has: 11 s of a Fire 7's start with Home Assistant. With the same providers, set the
// same way, as at the last one, she starts over the map and the homes it gave, and it runs behind her once she runs.
// What it finds reaches her world at once (her world takes a home found again while she runs). The map does not: her
// rules, her devices' router and the providers are wired over one map for as long as she runs, so a changed one waits
// beside it (.next) and is taken at her next start. A first start, another provider, a setting or a correction changed:
// discovered before she starts, as ever.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	stdlog "log"
	"os"
	"path/filepath"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// behindAfter: her screens are up first (the discovery holds the provider's module while it runs).
var behindAfter = 3 * time.Second

// foundHomes is home.found.json beside the map: what each provider reached was found with, and for which settings (Key).
type foundHomes struct {
	Key   string               `json:"key"`
	Homes map[string]foundHome `json:"homes"`
}

type foundHome struct {
	Devices []homeDevice    `json:"devices,omitempty"`
	Home    json.RawMessage `json:"home,omitempty"`
	Kinds   []foundKind     `json:"kinds,omitempty"`
}

func foundPath(mapPath string) string { return filepath.Join(filepath.Dir(mapPath), "home.found.json") }
func nextMap(mapPath string) string   { return mapPath + ".next" }

// providerKey: what of a provider's listing its discovery depends on: which it is, its version, its settings.
func providerKey(pl Plugin) string {
	b, _ := json.Marshal([]any{pl.Name, pluginVersion(expand(pl.Path)), pl.Config})
	return string(b)
}

// homeKey: a digest (its settings hold secrets) of all a discovery's result depends on but the home itself.
func (h *remoteHome) homeKey(c Config) string {
	s := sha256.New()
	add := func(b string) { s.Write([]byte(b)); s.Write([]byte{0}) }
	add(expand(c.Home.Root))
	add(c.Home.Fallback)
	for _, p := range append([]*remoteHome{h}, h.more...) {
		add(p.name)
		add(p.key)
	}
	if c.Home.Overrides != "" {
		b, _ := os.ReadFile(expand(c.Home.Overrides))
		add(string(b))
	}
	return hex.EncodeToString(s.Sum(nil))
}

// lastHome: the last discovery's map and homes taken for this start; false: there is none for these settings.
func (h *remoteHome) lastHome(c Config, path, key string) bool {
	b, err := os.ReadFile(foundPath(path))
	if err != nil {
		return false
	}
	var f foundHomes
	if json.Unmarshal(b, &f) != nil || f.Key != key {
		return false
	}
	if _, ok := f.Homes[h.name]; !ok {
		return false
	}
	if _, err := os.Stat(path); err != nil {
		return false
	}
	for _, p := range append([]*remoteHome{h}, h.more...) {
		if was, ok := f.Homes[p.name]; ok {
			p.setFound(was.Devices, was.Home, was.Kinds)
		}
	}
	return true
}

// keepHome: what the providers were found with, for her next start.
func (h *remoteHome) keepHome(path, key string) {
	f := foundHomes{Key: key, Homes: map[string]foundHome{}}
	for _, p := range append([]*remoteHome{h}, h.more...) {
		p.mu.Lock()
		if p.foundOK {
			f.Homes[p.name] = foundHome{p.found, p.foundHome, p.foundKinds}
		}
		p.mu.Unlock()
	}
	b, err := json.Marshal(f)
	if err == nil {
		err = writeIfChanged(foundPath(path), b)
	}
	if err != nil {
		stdlog.Printf("home: what was found is not kept: %v", err)
	}
}

// behind: hw's world fed as before, and the home discovered once she runs.
func (h *remoteHome) behind(hw *registry.HomeWiring, find func(ctx context.Context) error) {
	watch := hw.Watch
	hw.Watch = func(ctx context.Context, apply func(semhome.Event) (semhome.Out, error), line func(key, text string)) {
		go func() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(behindAfter):
			}
			t := time.Now()
			if err := find(ctx); err != nil {
				stdlog.Printf("home: discovered behind her start: %v: the last one stays", err)
				return
			}
			stdlog.Printf("home: discovered behind her start (%s)", time.Since(t).Round(100*time.Millisecond))
			h.mu.Lock()
			h.justFound = true
			h.mu.Unlock()
			h.ask(h.name) // her world told
		}()
		watch(ctx, apply, line)
	}
}

// takeFound: a discovery has just ended, and nobody took it yet: an ask for a fresh one is this one.
func (h *remoteHome) takeFound() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	was := h.justFound
	h.justFound = false
	return was
}
