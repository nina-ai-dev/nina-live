package app

import (
	"context"
	"encoding/json"
	"github.com/nina-ai-dev/nina-core/tasks"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	webDir := filepath.Join(dir, "plugins-web")
	ws := filepath.Join(dir, "metis")
	if err := servePlugins(blocks, webDir, ws, len(ps) > 0); err != nil {
		t.Fatal(err)
	}
	var web struct {
		Addr   string            `yaml:"addr"`
		Static map[string]string `yaml:"static"`
		Guests map[string]any    `yaml:"guests"`
	}
	n := blocks["web"]
	n.Decode(&web)
	if web.Addr != "127.0.0.1:8770" || web.Static["/nina/"] != "/srv/nina" || web.Static["/plugins/"] != webDir || web.Static["/metis/"] != ws {
		t.Errorf("served: %+v", web)
	}
	if st, err := os.Stat(web.Static["/plugin-shown/"]); err != nil || !st.IsDir() { // served only if there at her start
		t.Errorf("her shown pictures' folder: %v", err)
	}
	if web.Guests != nil {
		t.Errorf("CONTROL: no guests block, none made (it would guard her panel): %+v", web)
	}
	// with guests (her panel guarded, a phone's hour by her QR code), her workspace is never a guest's
	yaml.Unmarshal([]byte("web:\n  addr: 127.0.0.1:8770\n  guests: {open: [local], deny: [/records/]}\n"), &blocks)
	if err := servePlugins(blocks, webDir, ws, true); err != nil {
		t.Fatal(err)
	}
	var guarded struct {
		Guests struct {
			Open []string `yaml:"open"`
			Deny []string `yaml:"deny"`
		} `yaml:"guests"`
	}
	n = blocks["web"]
	n.Decode(&guarded)
	if g := guarded.Guests; !slices.Equal(g.Deny, []string{"/records/", "/metis/", "/plugin-shown/"}) || !slices.Equal(g.Open, []string{"local"}) {
		t.Errorf("guests: %+v", g)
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

// A listed plugin that is a module without its .wasm (the app's own copy of its manifest and cards) is taken from its
// installed copy when that has its module, its settings kept. CONTROL: a listed one with its module stays listed; an
// installed copy without its module does not replace the listed one.
func TestAListedModuleWithoutItsWasmIsTheInstalledOne(t *testing.T) {
	root, app, inst, nomod := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	manifest := []byte("name: google-services\nmodule: {wasm: nina-google.wasm, mcp: true}\n")
	for _, d := range []string{app, inst, nomod} {
		os.WriteFile(filepath.Join(d, "plugin.yaml"), manifest, 0o644)
	}
	os.MkdirAll(filepath.Join(inst, "bin"), 0o755)
	os.WriteFile(filepath.Join(inst, "bin", "nina-google.wasm"), []byte("\x00asm"), 0o644)
	idx := func(path string) {
		os.WriteFile(filepath.Join(root, "installed_plugins.json"), []byte(`{"google-services": {"name": "google-services", "path": "`+path+`"}}`), 0o644)
	}
	idx(inst)
	listed := []Plugin{{Name: "google-services", Path: app, Config: map[string]any{"agenda": "google"}}}
	got := withInstalled(listed, root, t.Logf)
	if len(got) != 1 || got[0].Path != inst || got[0].Config["agenda"] != "google" {
		t.Fatalf("%+v", got)
	}
	if got := withInstalled([]Plugin{{Name: "google-services", Path: inst}}, root, t.Logf); got[0].Path != inst {
		t.Fatalf("CONTROL listed with its module: %+v", got)
	}
	idx(nomod)
	if got := withInstalled(listed, root, t.Logf); got[0].Path != app {
		t.Fatalf("CONTROL installed without its module: %+v", got)
	}
}

// The app activates a listed plugin's registered Go part (the registry) and takes its backends where its own
// are empty.
func TestTheAppWiresARegisteredPlugin(t *testing.T) {
	registry.Register(appFake{})
	act := activePlugins([]Plugin{{Name: "t-app-albums", Path: "~/x", Config: map[string]any{"a": 1}}, {Name: "unknown"}}, nil, nil, t.Logf)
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

// A plugin linked into the binary is off until it is listed or installed; then it gets its old sections' config.
func TestALinkedPluginIsOffUntilInstalled(t *testing.T) {
	registry.Register(linkedFake{})
	has := func(ps []Plugin, n string) bool {
		for _, p := range ps {
			if p.Name == n {
				return true
			}
		}
		return false
	}
	if has(withLegacy(Config{}, nil), "t-linked") {
		t.Fatal("linked, neither listed nor installed: on")
	}
	got := withLegacy(Config{}, []Plugin{{Name: "t-linked", Path: "/store/t-linked"}})
	if !has(got, "t-linked") {
		t.Fatalf("installed: %+v", got)
	}
}

type linkedFake struct{}

func (linkedFake) Name() string { return "t-linked" }

// The user, 2026-12-19: her personality "is default into Nina and can be upgraded". A plugin she ships (listed,
// shipped: true) runs its installed copy when that copy's version is later, its pin with it; uninstalled, the one she
// ships again. CONTROLS: an installed copy of the same or an earlier version does not replace it; a listed plugin
// that is not shipped keeps its listed copy whatever is installed (a source build's checkouts).
func TestAShippedPluginRunsItsLaterInstalledCopy(t *testing.T) {
	root, opt, inst := t.TempDir(), t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(opt, "plugin.yaml"), []byte("name: personality\nversion: 0.6.1\n"), 0o644)
	idx := func(version string) {
		os.WriteFile(filepath.Join(root, "installed_plugins.json"), []byte(`{"personality": {"name": "personality", "version": "`+
			version+`", "path": "`+inst+`", "package_sha256": "abc"}}`), 0o644)
	}
	shipped := []Plugin{{Name: "personality", Path: opt, Shipped: true}}
	idx("0.6.10")
	if got := withInstalled(shipped, root, t.Logf); len(got) != 1 || got[0].Path != inst || got[0].PackageSHA256 != "abc" {
		t.Fatalf("its upgrade 0.6.10 over 0.6.1: %+v", got)
	}
	for _, v := range []string{"0.6.1", "0.6.0", "0.5.9", ""} {
		idx(v)
		if got := withInstalled(shipped, root, t.Logf); got[0].Path != opt {
			t.Errorf("CONTROL installed %q, shipped 0.6.1: %+v", v, got)
		}
	}
	os.Remove(filepath.Join(root, "installed_plugins.json"))
	if got := withInstalled(shipped, root, t.Logf); len(got) != 1 || got[0].Path != opt {
		t.Errorf("uninstalled: %+v", got)
	}
	idx("0.7.0")
	if got := withInstalled([]Plugin{{Name: "personality", Path: opt}}, root, t.Logf); got[0].Path != opt {
		t.Errorf("CONTROL a listed plugin not shipped: %+v", got)
	}
	for _, c := range []struct {
		a, b  string
		later bool
	}{{"0.6.10", "0.6.9", true}, {"1.0", "0.9.9", true}, {"0.6.1", "0.6.1.0", false}, {"0.6.1.1", "0.6.1", true},
		{"x", "0.1", false}, {"0.1", "", true}, {"", "0.1", false}, {"0.7.0-rc1", "0.6.0", false}} {
		if laterVersion(c.a, c.b) != c.later {
			t.Errorf("laterVersion(%q, %q) is not %v", c.a, c.b, c.later)
		}
	}
}

// Off is off, its Go part too (the user, 2026-12-20: "Yes, off means off"): a plugin the person turned off has no Go
// part at her start, and turning off one whose Go part runs, or on one her binary carries but her start left out,
// starts her again. CONTROL: a plugin on is wired, and one with no Go part starts nothing at its switch.
func TestOffIsOffItsGoPartToo(t *testing.T) {
	registry.Register(offFake{})
	listed := []Plugin{{Name: "t-off-albums", Path: "~/x"}}
	if act := activePlugins(listed, map[string]bool{"t-off-albums": true}, nil, t.Logf); len(act) != 0 {
		t.Fatalf("a plugin turned off, and its Go part wired: %v", activeNames(act))
	}
	if act := activePlugins(listed, map[string]bool{}, nil, t.Logf); len(act) != 1 {
		t.Fatal("CONTROL: a plugin on, and its Go part not wired")
	}

	restarted := make(chan struct{}, 4)
	wired := map[string]bool{"t-off-albums": true}
	m := &marketUI{restart: func() { restarted <- struct{}{} },
		goWired: func(n string) bool { return wired[n] }, goLinked: func(n string) bool { return n == "t-off-albums" }}
	old := HomeRestartAfter
	HomeRestartAfter = 0
	defer func() { HomeRestartAfter = old }()
	soon := func() bool {
		select {
		case <-restarted:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	if s := m.wireGo("t-off-albums", false); !strings.Contains(s, "starts again") || !soon() {
		t.Fatalf("its Go part running, turned off, and no start: %q", s)
	}
	wired["t-off-albums"] = false // off at her start
	if s := m.wireGo("t-off-albums", true); !strings.Contains(s, "starts again") || !soon() {
		t.Fatalf("its Go part left out at her start, turned on, and no start: %q", s)
	}
	if s := m.wireGo("t-off-albums", false); s != "" || soon() {
		t.Fatalf("CONTROL: turned off with its Go part already not running: %q", s)
	}
	if s := m.wireGo("tuya", false); s != "" || soon() {
		t.Fatalf("CONTROL: no Go part, and a start: %q", s)
	}
}

type offFake struct{ appFake }

func (offFake) Name() string { return "t-off-albums" }

// cardForTool: the card a plugin's tool brings up: its expanded slot, else its Home card opened large, else its page's
// first card; a tool its tools map names not (or names null) brings none.
func TestCardForTool(t *testing.T) {
	p := plugin{Name: "camera", Web: "/plugins/camera/", Cards: json.RawMessage(`{"title":"Camera","modules":["camera-card.js"],
		"home":[["nina-camera-card",{"size":"s"}]],"tools":{"camera_photo":"home","camera_album":null}}`)}
	g := cardForTool(p, "camera_photo")
	if g == nil || g["tag"] != "nina-camera-card" || g["conf"].(map[string]any)["expanded"] != true || g["conf"].(map[string]any)["size"] != "s" ||
		g["modules"].([]any)[0] != "/plugins/camera/camera-card.js" || g["title"] != "Camera" {
		t.Fatalf("%v", g)
	}
	if cardForTool(p, "camera_album") != nil || cardForTool(p, "camera_scene") != nil {
		t.Fatal("a card for a tool that names none")
	}
	p.Cards = json.RawMessage(`{"pages":[{"path":"visitor","cards":[["nina-visitor-card",{}]]}],"tools":{"visitor_form":"visitor"}}`)
	if g := cardForTool(p, "visitor_form"); g == nil || g["tag"] != "nina-visitor-card" || g["title"] != "camera" {
		t.Fatalf("its page's card: %v", g)
	}
}
