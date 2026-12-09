package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/market"
	"github.com/nina-ai-dev/nina-live/websearch"
)

// A search plugin installed from her store while she runs answers her web search at once, with no restart; turned
// off, it is not asked, and nothing else answering, the search says it failed (the user, 2026-12-09: "make the search
// plugin lookup per call, no restart"). The plugin is the test guest, its nina_web_search an answer in SearXNG's JSON.
func TestASearchPluginInstalledWhileSheRuns(t *testing.T) {
	readyIn, restartWait = 60*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	mk := filepath.Join(tmp, "m")
	plug := filepath.Join(mk, "plugins", "finder")
	os.MkdirAll(filepath.Join(plug, "bin"), 0o755)
	os.MkdirAll(filepath.Join(mk, ".nina-plugin"), 0o755)
	buildGuest(t, filepath.Join(plug, "bin", "finder.wasm"))
	os.WriteFile(filepath.Join(mk, ".nina-plugin", "marketplace.json"), []byte(`{"name": "m", "owner": {"name": "o"}, "plugins": [{"name": "finder", "source": "./plugins/finder"}]}`), 0o644)
	os.WriteFile(filepath.Join(plug, "plugin.yaml"), []byte("name: finder\nversion: 0.1.0\n"+
		"module: {wasm: finder.wasm, mcp: true, tools: [{name: nina_web_search, description: a search, input_schema: {type: object}}]}\n"+
		"provides: {search: true}\n"), 0o644)
	os.WriteFile(filepath.Join(plug, "ontology.yaml"), []byte("ontology: nina_ontology\nprovides: {search: [statement]}\n"), 0o644)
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
	// her web search as New makes it, before any search plugin: nothing else to ask
	ws := &websearch.Searcher{Engine: (&searchPlugin{procs: func() *procs { return a.procs }}).search, Daily: 10,
		Now: func() float64 { return float64(time.Now().Unix()) }}

	// CONTROL: none installed: not an error of its own (the next backend's turn), the search fails for want of any
	if _, err := ws.Search(ctx, "heat pump"); err == nil || strings.Contains(err.Error(), "search plugin") {
		t.Fatalf("CONTROL: no search plugin: %v", err)
	}

	if _, err := m.Action("plugin_install", "finder@m"); err != nil {
		t.Fatal(err)
	}
	gen := waitState(t, a.procs, "finder", "ready", 1).Generation
	text, err := ws.Search(ctx, "heat pump")
	if err != nil || !strings.Contains(text, `Web results for "heat pump"`) || !strings.Contains(text, "1. From the guest: its answer (guest.example)") {
		t.Fatalf("installed while she runs, asked at once: %v %q", err, text)
	}
	if m.View()["restart"] == true || a.procs.sup("finder").status().Generation != gen {
		t.Errorf("a restart asked for, or the plugin started again: %v %+v", m.View()["restart"], a.procs.sup("finder").status())
	}

	// turned off: not asked (stopped), the search fails as before
	if _, err := m.Action("plugin_disable", "finder"); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Search(ctx, "heat pump"); err == nil || strings.Contains(err.Error(), "search plugin") {
		t.Errorf("off: %v", err)
	}
	// on again: asked again, the same searcher
	if _, err := m.Action("plugin_enable", "finder"); err != nil {
		t.Fatal(err)
	}
	waitState(t, a.procs, "finder", "ready", gen+1)
	if text, err := ws.Search(ctx, "tulips"); err != nil || !strings.Contains(text, "From the guest") {
		t.Errorf("on again: %v %q", err, text)
	}
}
