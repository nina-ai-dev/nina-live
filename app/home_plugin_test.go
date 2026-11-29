package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/discover"
	"github.com/nina-ai-dev/nina-live/music"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

type homeFake struct{ got *registry.Env }

func (homeFake) Name() string { return "t-home" }
func (h homeFake) Registries(_ context.Context, env registry.Env) (*discover.Registries, error) {
	*h.got = env
	return &discover.Registries{Areas: []discover.Area{{ID: "kitchen", Name: "Kitchen"}},
		Entities: []discover.Entity{{ID: "light.kitchen", Area: "kitchen"}}}, nil
}
func (homeFake) WireHome(_ context.Context, _ registry.Env, m *semhome.Map, _ string, h *registry.HomeWiring) error {
	h.Device, h.Has, h.URL = fakeDevice{}, []string{"hass"}, "http://ha"
	h.Music = music.HA{}
	return nil
}

type fakeDevice struct{}

func (fakeDevice) Do(kind, role, op string, value any) bool { return true }

// The home's plugin, listed, gives her the map from its registries and its devices; the deployment's own parts stay
// (the tablet's player), its empty house is replaced.
func TestTheHomesPluginGivesHerTheHome(t *testing.T) {
	t.Setenv("METIS_HOME_MAP", "")
	t.Setenv("HOME", t.TempDir())
	var env registry.Env
	registry.Register(homeFake{&env})
	dir := t.TempDir()
	var c Config
	c.Log, c.Home.Root, c.Home.Discover, c.PluginStore = filepath.Join(dir, "nina.db"), filepath.Join(dir, "catalog"), true, "none"
	c.Plugins = []Plugin{{Name: "t-home", Config: map[string]any{"url": "http://ha"}}}
	own := androidLike{}
	b, err := WithHome(context.Background(), c, Backends{Device: NoDevice{}, Music: own})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Device.(fakeDevice); !ok {
		t.Fatalf("device: %T", b.Device)
	}
	if _, ok := b.Music.(androidLike); !ok {
		t.Fatalf("the deployment's music replaced: %T", b.Music)
	}
	if b.HassURL != "http://ha" || len(b.Has) != 1 || env.Config["url"] != "http://ha" {
		t.Fatalf("%q %v %v", b.HassURL, b.Has, env.Config)
	}
	mb, _ := os.ReadFile(filepath.Join(dir, "home.map.json"))
	if len(mb) == 0 || !strings.Contains(string(mb), "light.kitchen") {
		t.Fatalf("the map: %s", mb)
	}
}

type androidLike struct{ music.HA }

// Home Assistant's address and token: the settings' pair, or the old section's, never one of each.
func TestHassPair(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	legacy := map[string]any{"url": "http://old", "token": "/old.token"}
	if got := hassPair(map[string]any{"url": "http://typed"}, legacy); got["url"] != "http://old" || got["token"] != "/old.token" {
		t.Fatalf("an address without its token: %v", got)
	}
	d := filepath.Join(home, ".config/nina/plugins/home-assistant")
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, "config.yaml"), []byte("url: http://typed\n"), 0o600)
	os.WriteFile(filepath.Join(d, "token"), []byte("t"), 0o600)
	if got := hassPair(nil, legacy); got["url"] != "http://typed" || got["token"] != filepath.Join(d, "token") {
		t.Fatalf("the settings' pair: %v", got)
	}
}
