package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

type homeFake struct{ got *registry.Env }

func (homeFake) Name() string { return "t-home" }
func (h homeFake) Discover(_ context.Context, env registry.Env, _, _ []byte) (*registry.Discovery, error) {
	*h.got = env
	return &registry.Discovery{Map: []byte(`{"rooms": {"r1": {"name": "kitchen"}}, "lights": {"l1": {"room": "r1", "entity": "light.kitchen"}}}`),
		Report: []byte(`{"candidates": []}`), Summary: "1 room"}, nil
}
func (homeFake) WireHome(_ context.Context, _ registry.Env, m *semhome.Map, _ string, h *registry.HomeWiring) error {
	h.Device, h.Has = fakeDevice{}, []string{"hass"}
	h.Music = homeMusic{}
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
	if len(b.Has) != 1 || env.Config["url"] != "http://ha" || env.ConfigDir == "" || env.Section == nil {
		t.Fatalf("%v %+v", b.Has, env)
	}
	mb, _ := os.ReadFile(filepath.Join(dir, "home.map.json"))
	if len(mb) == 0 || !strings.Contains(string(mb), "light.kitchen") {
		t.Fatalf("the map: %s", mb)
	}
}

type androidLike struct{}

func (androidLike) Play(context.Context, string) error    { return nil }
func (androidLike) Stop(context.Context) error            { return nil }
func (androidLike) Volume(context.Context, float64) error { return nil }

type homeMusic struct{ androidLike } // the home's player (another type: the test tells them apart)

// A plugin reads its old section of the deployment's config file by name (registry.Env.Section: Home Assistant's
// hass:, the plugin's since 2026-12-03); its settings folder is its own.
func TestAPluginsOldSection(t *testing.T) {
	t.Setenv("NINA_PLUGIN_CONFIG", t.TempDir())
	f := filepath.Join(t.TempDir(), "nina.yaml")
	os.WriteFile(f, []byte("log: x\nhass: {url: http://old}\n"), 0o600)
	var env registry.Env
	env.Name = "home-assistant"
	pluginEnv(&env, Config{Path: f})
	if env.Section("hass")["url"] != "http://old" || env.Section("log") != nil || env.Section("none") != nil {
		t.Fatalf("%v", env.Section("hass"))
	}
	if !strings.HasSuffix(env.ConfigDir, "/home-assistant") {
		t.Fatal(env.ConfigDir)
	}
	pluginEnv(&env, Config{})
	if env.Section("hass") != nil {
		t.Fatal("no file, no section")
	}
}

// Its token not made yet, she starts with no home (said), and her setup saves the token where the plugin reads it.
func TestNoTokenNoHomeShestarts(t *testing.T) {
	t.Setenv("METIS_HOME_MAP", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	var c Config
	c.Log, c.Home.Root, c.Home.Discover, c.PluginStore = filepath.Join(dir, "nina.db"), filepath.Join(dir, "catalog"), true, "none"
	c.Plugins = []Plugin{{Name: "t-nohome"}}
	registry.Register(failHome{})
	b, err := WithHome(context.Background(), c, Backends{Device: NoDevice{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Device.(NoDevice); !ok {
		t.Fatalf("a device without a home: %T", b.Device)
	}
	if os.Getenv("METIS_HOME_MAP") != filepath.Join(dir, "catalog", "world", "home.map.json") {
		t.Fatalf("map: %s", os.Getenv("METIS_HOME_MAP"))
	}
}

type failHome struct{}

func (failHome) Name() string { return "t-nohome" }
func (failHome) Discover(context.Context, registry.Env, []byte, []byte) (*registry.Discovery, error) {
	return nil, errors.New("Home Assistant's address and token are not set")
}
func (failHome) WireHome(context.Context, registry.Env, *semhome.Map, string, *registry.HomeWiring) error {
	return errors.New("no token")
}
