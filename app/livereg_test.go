package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"context"

	"github.com/nina-ai-dev/nina-live/market"
)

// Her plugins while she runs (plugin-lifecycle step 2): a plugin installed from a marketplace (its process and its
// cards) is started and shown with no restart of her; turned off, its process stops and its web part is gone (its URLs
// 404); on again, both back; a new version installed upgrades its running process; uninstalled, it stops and goes.
// CONTROLS: a plugin not hers cannot be turned off; the off one is not started again by a reload.
func TestHerPluginsChangeWhileSheRuns(t *testing.T) {
	readyIn, restartWait = 5*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	tmp := t.TempDir()
	mk := filepath.Join(tmp, "m")
	plug := filepath.Join(mk, "plugins", "echo")
	bin := filepath.Join(plug, "bin", runtime.GOOS+"-"+runtime.GOARCH)
	os.MkdirAll(bin, 0o755)
	os.MkdirAll(filepath.Join(plug, "web"), 0o755)
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "fake"), "./testdata/fakeplugin")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	write := func(version, mode string) {
		os.WriteFile(filepath.Join(mk, ".nina-plugin", "marketplace.json"), []byte(`{"name": "m", "owner": {"name": "o"}, "plugins": [{"name": "echo", "source": "./plugins/echo"}]}`), 0o644)
		os.WriteFile(filepath.Join(plug, "plugin.yaml"), []byte("name: echo\nversion: "+version+"\nprocess: {exec: fake, mcp: true}\nweb: web/cards.json\n"), 0o644)
		os.WriteFile(filepath.Join(plug, "web", "cards.json"), []byte(`{"plugin": "echo", "title": "Echo `+version+`"}`), 0o644)
		os.WriteFile(filepath.Join(bin, "mode"), []byte(mode), 0o644)
	}
	os.MkdirAll(filepath.Join(mk, ".nina-plugin"), 0o755)
	write("1.0.0", "ok")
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
		settings: a.live.settingsNow}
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

	if _, err := m.Action("plugin_disable", "nobody"); err == nil {
		t.Error("CONTROL: a plugin not hers turned off")
	}
	if _, err := m.Action("plugin_disable", "echo"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cards); !os.IsNotExist(err) || a.procs.sup("echo").status().State != "stopped" || alive(st1.PID) {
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

	write("2.0.0", "ok")
	st.UpdateMarketplace("m")
	if _, err := m.Action("plugin_install", "echo@m"); err != nil {
		t.Fatal(err)
	}
	if st3 := a.procs.sup("echo").status(); st3.State != "ready" || st3.Generation <= st2.Generation || !strings.Contains(shown(), "Echo 2.0.0") {
		t.Fatalf("upgraded: %+v cards %q", st3, shown())
	}

	if _, err := m.Action("plugin_uninstall", "echo"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cards); !os.IsNotExist(err) || a.procs.sup("echo").status().State != "stopped" {
		t.Fatalf("uninstalled: %v %+v", err, a.procs.sup("echo").status())
	}
}
