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
	h.Device, h.Has, h.URL = fakeDevice{}, []string{"hass"}, "http://ha"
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
	if b.HassURL != "http://ha" || len(b.Has) != 1 || env.Config["url"] != "http://ha" {
		t.Fatalf("%q %v %v", b.HassURL, b.Has, env.Config)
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

// Home Assistant's address: its settings', else the deployment's default, else the local socket; its token: its
// settings' only, never nina.yaml's.
func TestHassConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var c Config
	c.Hass.URL, c.Hass.Token = "http://homeassistant.local:8123", "/old.token"
	got := hassConfig(map[string]any{"token": "/old.token"}, c)
	if got["url"] != "http://homeassistant.local:8123" || got["token"] != nil {
		t.Fatalf("no settings: %v", got)
	}
	if got := hassConfig(nil, Config{}); got["url"] != "http://127.0.0.1:8123" {
		t.Fatalf("no address anywhere: %v", got)
	}
	d := filepath.Join(home, ".config/nina/plugins/home-assistant")
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, "config.yaml"), []byte("url: http://typed\n"), 0o600)
	os.WriteFile(filepath.Join(d, "token"), []byte("t"), 0o600)
	if got := hassConfig(nil, c); got["url"] != "http://typed" || got["token"] != filepath.Join(d, "token") {
		t.Fatalf("the settings': %v", got)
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
