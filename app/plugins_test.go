package app

import (
	"context"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/tasks"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// a plugin's cards (docs/design/plugin-cards.md): its plugin.yaml names its web part; it is served at
// /plugins/<name>/ beside the panel's own static folders, and her screens get its cards.json; a plugin
// named otherwise than listed, or without a web part, brings none
func TestPluginCards(t *testing.T) {
	dir := t.TempDir()
	mk := func(repo, manifest, cards string) string {
		root := filepath.Join(dir, repo)
		os.MkdirAll(filepath.Join(root, "web"), 0o755)
		os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte(manifest), 0o644)
		if cards != "" {
			os.WriteFile(filepath.Join(root, "web", "cards.json"), []byte(cards), 0o644)
		}
		return root
	}
	g := mk("nina-google-plugin", "name: google-services\nweb: web/cards.json\n", `{"plugin":"google-services","title":"Google","pages":[{"path":"agenda"}]}`)
	h := mk("nina-ha-plugin", "name: home-assistant\n", "")
	x := mk("other", "name: something-else\nweb: web/cards.json\n", `{}`)
	var warned []string
	ps := loadPlugins([]Plugin{{Name: "google-services", Path: g}, {Name: "home-assistant", Path: h}, {Name: "wrong-name", Path: x}}, func(f string, a ...any) { warned = append(warned, f) })
	if len(ps) != 1 || ps[0].Name != "google-services" || ps[0].Web != "/plugins/google-services/" || ps[0].Title != "Google" {
		t.Fatalf("loaded: %+v", ps)
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "names") {
		t.Errorf("warned: %v", warned)
	}
	var blocks map[string]yaml.Node
	yaml.Unmarshal([]byte("web:\n  addr: 127.0.0.1:8770\n  static: {\"/nina/\": /srv/nina}\n"), &blocks)
	if err := servePlugins(blocks, ps); err != nil {
		t.Fatal(err)
	}
	var web struct {
		Addr   string            `yaml:"addr"`
		Static map[string]string `yaml:"static"`
	}
	n := blocks["web"]
	n.Decode(&web)
	if web.Addr != "127.0.0.1:8770" || web.Static["/nina/"] != "/srv/nina" || web.Static["/plugins/google-services/"] != filepath.Join(g, "web") {
		t.Errorf("served: %+v", web)
	}
	v := pluginsView(ps)
	if len(v) != 1 || v[0]["cards"].(map[string]any)["title"] != "Google" {
		t.Errorf("view: %v", v)
	}
}

// The plugins installed from marketplaces load after the deployment's; a name in both stays the deployment's.
func TestInstalledPluginsLoadBesideTheDeployments(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "installed_plugins.json"), []byte(`{
	  "weather": {"name": "weather", "marketplace": "side-dev", "path": "/p/weather"},
	  "home-assistant": {"name": "home-assistant", "marketplace": "nina-plugins", "path": "/p/ha"}}`), 0o644)
	got := withInstalled([]Plugin{{Name: "home-assistant", Path: "/repo/nina-ha-plugin"}}, root, t.Logf)
	if len(got) != 2 || got[0].Path != "/repo/nina-ha-plugin" || got[1].Name != "weather" || got[1].Path != "/p/weather" {
		t.Fatalf("%+v", got)
	}
	if got := withInstalled(nil, "none", t.Logf); len(got) != 0 {
		t.Fatalf("none: %+v", got)
	}
}

// The app activates a listed plugin's registered Go part (the registry) and takes its backends where its own
// are empty.
func TestTheAppWiresARegisteredPlugin(t *testing.T) {
	registry.Register(appFake{})
	act := activePlugins([]Plugin{{Name: "t-app-albums", Path: "~/x", Config: map[string]any{"a": 1}}, {Name: "unknown"}}, nil, t.Logf)
	if len(act) != 1 || act[0].Env.Config["a"] != 1 || strings.HasPrefix(act[0].Env.Dir, "~") {
		t.Fatalf("%+v", act)
	}
	b, _ := wirePlugins(context.Background(), Backends{}, act, t.Logf)
	if b.Albums == nil || len(b.Tools) != 1 || b.Tools[0].Name != "t_tool" {
		t.Fatalf("%+v", b)
	}
}

type appFake struct{}

func (appFake) Name() string { return "t-app-albums" }
func (appFake) Wire(ctx context.Context, env registry.Env, w *registry.Wiring) error {
	w.Albums = func(context.Context) ([]string, error) { return []string{"a"}, nil }
	w.Tools = append(w.Tools, tasks.Tool{Name: "t_tool"})
	return nil
}

// A plugin linked into the binary is on unless the person uninstalled it; the deployment's own list still wins.
func TestAnUninstalledLinkedPluginStaysOff(t *testing.T) {
	registry.Register(linkedFake{})
	has := func(ps []Plugin, n string) bool {
		for _, p := range ps {
			if p.Name == n {
				return true
			}
		}
		return false
	}
	if !has(withLinked(Config{}, nil), "t-linked") {
		t.Fatal("linked and never uninstalled: off")
	}
	if has(withLinked(Config{}, map[string]bool{"t-linked": true}), "t-linked") {
		t.Fatal("uninstalled: still on")
	}
	if !has(withLinked(Config{Plugins: []Plugin{{Name: "t-linked"}}}, map[string]bool{"t-linked": true}), "t-linked") {
		t.Fatal("listed by the deployment: off")
	}
}

type linkedFake struct{}

func (linkedFake) Name() string { return "t-linked" }
