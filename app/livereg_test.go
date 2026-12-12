package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"context"

	"github.com/nina-ai-dev/nina-live/market"
)

// Her plugins while she runs (plugin-lifecycle step 2): a plugin installed from a marketplace (its module and its
// cards) is started and shown with no restart of her; turned off, its module stops and its web part is gone (its URLs
// 404); on again, both back; a new version installed upgrades its running module; uninstalled, it stops and goes.
// CONTROLS: a plugin not hers cannot be turned off; the off one is not started again by a reload.
func TestHerPluginsChangeWhileSheRuns(t *testing.T) {
	readyIn, restartWait = 60*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	tmp := t.TempDir()
	t.Setenv("HOME", tmp) // its settings' files: ~/.config/nina/plugins/echo/
	mk := filepath.Join(tmp, "m")
	plug := filepath.Join(mk, "plugins", "echo")
	os.MkdirAll(filepath.Join(plug, "bin"), 0o755)
	os.MkdirAll(filepath.Join(plug, "web"), 0o755)
	buildGuest(t, filepath.Join(plug, "bin", "echo.wasm"))
	write := func(version string) {
		os.WriteFile(filepath.Join(mk, ".nina-plugin", "marketplace.json"), []byte(`{"name": "m", "owner": {"name": "o"}, "plugins": [{"name": "echo", "source": "./plugins/echo"}]}`), 0o644)
		os.WriteFile(filepath.Join(plug, "plugin.yaml"), []byte("name: echo\nversion: "+version+"\nmodule: {wasm: echo.wasm}\nweb: web/cards.json\n"+
			"config:\n  - {key: url, label: Its address, kind: url}\n  - {key: token, label: A token, kind: secret}\n"), 0o644)
		os.WriteFile(filepath.Join(plug, "web", "cards.json"), []byte(`{"plugin": "echo", "title": "Echo `+version+`"}`), 0o644)
	}
	os.MkdirAll(filepath.Join(mk, ".nina-plugin"), 0o755)
	write("1.0.0")
	store := filepath.Join(tmp, "store")
	st := &market.Store{Root: store}
	if _, err := st.AddMarketplace(mk); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &App{c: Config{PluginStore: store}, procs: &procs{logf: t.Logf, data: filepath.Join(tmp, "data"), root: ctx},
		live: &livePlugins{web: filepath.Join(tmp, "plugins-web")}}
	m := &marketUI{st: st, procs: func() *procs { return a.procs }, reload: a.reloadPlugins, disable: a.DisablePlugin, enable: a.EnablePlugin,
		settings: a.live.settingsNow, off: a.live.isOff}
	viewOf := func() map[string]any {
		for _, i := range m.View()["installed"].([]map[string]any) {
			if i["name"] == "echo" {
				return i
			}
		}
		return nil
	}
	cards := filepath.Join(a.live.web, "echo", "cards.json")
	shown := func() string { b, _ := os.ReadFile(cards); return string(b) }

	if _, err := m.Action("plugin_install", "echo@m"); err != nil {
		t.Fatal(err)
	}
	st1 := waitState(t, a.procs, "echo", "ready", 1)
	if !strings.Contains(shown(), "Echo 1.0.0") || !strings.Contains(m.last, "echo@m (") {
		t.Fatalf("installed while she runs: cards %q, said %q", shown(), m.last)
	}
	v := a.live.view().([]map[string]any)
	if len(v) != 1 || v[0]["name"] != "echo" {
		t.Fatalf("her settings' plugins: %v", v)
	}

	// its settings saved (her Settings' card): it starts again with them, she does not (the user, 2026-12-09: only an
	// API key restarts her); a secret alone too (its config unchanged: its token file)
	for i, vals := range []string{`{"url":"http://ha.lan:8123"}`, `{"token":"s3cret"}`} {
		gen := a.procs.sup("echo").status().Generation
		if _, err := m.Action("plugin_config", `{"plugin":"echo","values":`+vals+`}`); err != nil {
			t.Fatal(err)
		}
		if s := a.procs.sup("echo").status(); s.State != "ready" || s.Generation != gen+1 || m.View()["restart"] != false ||
			!strings.Contains(m.last, "started again with them") {
			t.Fatalf("settings %d saved: %+v, restart %v, said %q", i, s, m.View()["restart"], m.last)
		}
	}
	st1 = a.procs.sup("echo").status()

	if _, err := m.Action("plugin_disable", "nobody"); err == nil {
		t.Error("CONTROL: a plugin not hers turned off")
	}
	if _, err := m.Action("plugin_disable", "echo"); err != nil {
		t.Fatal(err)
	}
	if v := viewOf(); v["off"] != true || v["state"] != "stopped" {
		t.Errorf("her panel, off: %v", v)
	}
	if !disabledAtStart(a.c)["echo"] {
		t.Error("off not kept for her next start")
	}
	if _, err := os.Stat(cards); !os.IsNotExist(err) || a.procs.sup("echo").status().State != "stopped" || modules.has(st1.Addr) {
		t.Fatalf("off: cards there %v, %+v", err, a.procs.sup("echo").status())
	}
	a.reloadPlugins()
	if a.procs.sup("echo").status().State != "stopped" {
		t.Error("CONTROL: a reload started the plugin that is off")
	}
	if _, err := m.Action("plugin_enable", "echo"); err != nil {
		t.Fatal(err)
	}
	st2 := waitState(t, a.procs, "echo", "ready", st1.Generation+1)
	if !strings.Contains(shown(), "Echo 1.0.0") {
		t.Fatal("on again: no cards")
	}

	write("2.0.0")
	st.UpdateMarketplace("m")
	if _, err := m.Action("plugin_install", "echo@m"); err != nil {
		t.Fatal(err)
	}
	if st3 := a.procs.sup("echo").status(); st3.State != "ready" || st3.Generation <= st2.Generation || !strings.Contains(shown(), "Echo 2.0.0") {
		t.Fatalf("upgraded: %+v cards %q", st3, shown())
	}

	if v := viewOf(); v["state"] != "ready" || v["version"] != "2.0.0" || v["previous"] != "1.0.0" || v["off"] != nil {
		t.Errorf("her panel, upgraded: %v", v)
	}
	if _, err := m.Action("plugin_rollback", "echo"); err != nil {
		t.Fatal(err)
	}
	if st4 := a.procs.sup("echo").status(); st4.State != "ready" || !strings.Contains(shown(), "Echo 1.0.0") || !strings.Contains(m.last, "rolled back to 1.0.0") {
		t.Fatalf("rolled back: %+v cards %q said %q", st4, shown(), m.last)
	}
	if disabledAtStart(a.c)["echo"] {
		t.Error("on again, yet kept off for her next start")
	}
	if _, err := m.Action("plugin_uninstall", "echo"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cards); !os.IsNotExist(err) || a.procs.sup("echo").status().State != "stopped" {
		t.Fatalf("uninstalled: %v %+v", err, a.procs.sup("echo").status())
	}
}

// A plugin with no web part of its own (its skill's cards are hers: the search plugin) is shown with nothing copied
// and nothing said (claudia's NUC, 2026-12-10: "its web part: lstat : no such file or directory" at every load, an
// empty path copied). CONTROLS: a plugin's web part is copied; a leftover folder of a plugin that has none now goes.
func TestAPluginWithNoWebPartCopiesNothing(t *testing.T) {
	tmp := t.TempDir()
	put := func(name, yml string) Plugin {
		d := filepath.Join(tmp, name)
		os.MkdirAll(filepath.Join(d, "web"), 0o755)
		os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte(yml), 0o644)
		os.WriteFile(filepath.Join(d, "web", "cards.json"), []byte(`{"title": "Echo"}`), 0o644)
		return Plugin{Name: name, Path: d}
	}
	search := put("search", "name: search\nprovides: {search: true}\n")
	echo := put("echo", "name: echo\nweb: web/cards.json\n")
	l := &livePlugins{web: filepath.Join(tmp, "plugins-web")}
	os.MkdirAll(filepath.Join(l.web, "search"), 0o755) // from a version that had a web part
	var warned []string
	ps := l.show([]Plugin{search, echo}, nil, func(f string, a ...any) { warned = append(warned, fmt.Sprintf(f, a...)) })
	if len(warned) != 0 {
		t.Errorf("said: %v", warned)
	}
	if len(ps) != 2 {
		t.Errorf("shown: %v", ps)
	}
	if _, err := os.Stat(filepath.Join(l.web, "echo", "cards.json")); err != nil {
		t.Errorf("CONTROL: a web part not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(l.web, "search")); !os.IsNotExist(err) {
		t.Errorf("CONTROL: a leftover folder of a plugin with no web part kept: %v", err)
	}
}

// An upgrade keeps the copy her config lists (Pascal, 2026-12-12: google-services listed by path in nina.yaml, its
// installed copy upgraded to 0.14.2 while she ran; the module swapped for the installed one, 17 tools, and after a
// restart the listed checkout again, 16 and no calendar remove). The installed copy is upgraded, the listed one keeps
// running, and what she runs is said; her start says it too. CONTROL: TestHerPluginsChangeWhileSheRuns, a plugin her
// config does not list: its upgrade swaps the running module.
func TestAnUpgradeKeepsTheCopyHerConfigLists(t *testing.T) {
	readyIn, restartWait = 60*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	mk := filepath.Join(tmp, "m")
	plug := filepath.Join(mk, "plugins", "echo")
	listed := filepath.Join(tmp, "checkout", "echo") // the config's copy (a checkout of the plugin)
	for _, d := range []string{plug, listed} {
		os.MkdirAll(filepath.Join(d, "bin"), 0o755)
	}
	buildGuest(t, filepath.Join(plug, "bin", "echo.wasm"))
	b, _ := os.ReadFile(filepath.Join(plug, "bin", "echo.wasm"))
	os.WriteFile(filepath.Join(listed, "bin", "echo.wasm"), b, 0o644)
	manifest := func(dir, version string) {
		os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: echo\nversion: "+version+"\nmodule: {wasm: echo.wasm}\n"), 0o644)
	}
	manifest(listed, "0.9.0")
	os.MkdirAll(filepath.Join(mk, ".nina-plugin"), 0o755)
	os.WriteFile(filepath.Join(mk, ".nina-plugin", "marketplace.json"), []byte(`{"name": "m", "owner": {"name": "o"}, "plugins": [{"name": "echo", "source": "./plugins/echo"}]}`), 0o644)
	manifest(plug, "1.0.0")
	store := filepath.Join(tmp, "store")
	st := &market.Store{Root: store}
	if _, err := st.AddMarketplace(mk); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := Config{PluginStore: store, Plugins: []Plugin{{Name: "echo", Path: listed}}}
	a := &App{c: c, procs: &procs{logf: t.Logf, data: filepath.Join(tmp, "data"), root: ctx},
		live: &livePlugins{web: filepath.Join(tmp, "plugins-web")}}
	m := newMarket(c, nil)
	m.st, m.procs, m.reload = st, func() *procs { return a.procs }, a.reloadPlugins
	runs := func() string {
		s := a.procs.sup("echo")
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.pl.Path
	}

	if _, err := m.Action("plugin_install", "echo@m"); err != nil {
		t.Fatal(err)
	}
	st1 := waitState(t, a.procs, "echo", "ready", 1)
	if runs() != listed {
		t.Fatalf("at first she runs %s, not the listed copy", runs())
	}
	manifest(plug, "2.0.0")
	st.UpdateMarketplace("m")
	if _, err := m.Action("plugin_install", "echo@m"); err != nil {
		t.Fatal(err)
	}
	if runs() != listed || a.procs.sup("echo").status().Generation != st1.Generation {
		t.Fatalf("upgraded: she runs %s (generation %d), not the listed copy her next start runs", runs(), a.procs.sup("echo").status().Generation)
	}
	if !strings.Contains(m.last, "echo 2.0.0 installed") || !strings.Contains(m.last, "she runs the copy her config lists, "+listed+" (0.9.0)") {
		t.Fatalf("said %q", m.last)
	}
	if in, _ := st.Installed(); in["echo"].Version != "2.0.0" {
		t.Fatalf("its installed copy: %+v", in["echo"])
	}
	var said []string // her start says which copy she runs
	withInstalled(c.Plugins, store, func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
	if len(said) != 1 || !strings.Contains(said[0], "her config lists it at "+listed+" (0.9.0), which she runs; its installed copy") ||
		!strings.HasSuffix(said[0], "is 2.0.0") {
		t.Fatalf("at her start: %q", said)
	}
}
