package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/market"
)

// Two plugins that each bind her to a place (household: house; office-worker: office) installed, her config naming no
// role: she is bound to neither and runs premise-free. Only her log said so (Nina Pocket, 2026-12-12: "the install
// says nothing"). The install says it now, her Plugins card keeps saying it (the view's premises), and both stop
// when the person has chosen: one of them turned off.
func TestSeveralBindersAreSaidWithTheInstall(t *testing.T) {
	tgz := func(files map[string]string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		for n, c := range files {
			w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "top/" + n, Mode: 0o644, Size: int64(len(c))})
			w.Write([]byte(c))
		}
		w.Close()
		z.Close()
		return b.Bytes()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-plugins/"):
			w.Write(tgz(map[string]string{market.ManifestPath: `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
			  {"name": "household", "kind": "knowledge", "source": {"source": "github", "repo": "nina-ai-dev/nina-household-plugin"}},
			  {"name": "office-worker", "kind": "knowledge", "source": {"source": "github", "repo": "nina-ai-dev/nina-office-worker-plugin"}},
			  {"name": "search", "kind": "full", "source": {"source": "github", "repo": "nina-ai-dev/nina-search-plugin"}}]}`}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-household-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: household\nversion: 0.1.0\nkind: knowledge\nbinds: {premises: house, role: housekeeper}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-office-worker-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: office-worker\nversion: 0.4.2\nkind: knowledge\nbinds: {premises: office, role: community-organizer}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-search-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: search\nversion: 0.1.0\n"}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("NINA_PLUGIN_CONFIG", t.TempDir())
	c := Config{PluginStore: t.TempDir()}
	m := newMarket(c, func() {})
	m.st.Codeload = srv.URL
	m.choice = func() string { return premisesChoiceNow(c) }
	last := func() string { return m.View()["last"].(string) }

	// CONTROL: one binder (and a plugin that binds nothing): nothing to choose, nothing said
	for _, name := range []string{"household", "search"} {
		if _, err := m.Action("plugin_install", name); err != nil {
			t.Fatal(name, err)
		}
		if strings.Contains(last(), "bind her") || m.View()["premises"] != nil {
			t.Fatalf("CONTROL: after %s: %q, premises %v", name, last(), m.View()["premises"])
		}
	}
	// the second binder: the install says who binds her and what to do
	if _, err := m.Action("plugin_install", "office-worker"); err != nil {
		t.Fatal(err)
	}
	said := last()
	for _, want := range []string{"office-worker 0.4.2 installed", "household (house) and office-worker (office) each bind her to a place", "bound to none of them", "Turn off"} {
		if !strings.Contains(said, want) {
			t.Fatalf("the install said %q: no %q", said, want)
		}
	}
	if p, _ := m.View()["premises"].(string); !strings.HasPrefix(p, "household (house) and office-worker (office) each bind her") {
		t.Fatalf("her Plugins card is told %q", p)
	}
	// a role named in her config: chosen, nothing to say
	if got := premisesChoiceNow(Config{PluginStore: c.PluginStore, Role: "office"}); got != "" {
		t.Fatalf("a role named: %q", got)
	}
	// the person chose: household turned off, the office is her place at her next start
	if err := m.st.SetDisabled("household", true); err != nil {
		t.Fatal(err)
	}
	if p := m.View()["premises"]; p != nil {
		t.Fatalf("one turned off, still told %v", p)
	}
	listed, _ := pluginList(c)
	off, _ := m.st.Disabled()
	if b, err := activeBinding("", listed, off, t.Logf); err != nil || b == nil || b.Plugin != "office-worker" {
		t.Fatalf("her next start: %+v %v", b, err)
	}
	// on again: the choice is back, said with it (the app's enable is the live registry's: here the store's)
	m.enable = func(name string) error { return m.st.SetDisabled(name, false) }
	if _, err := m.Action("plugin_enable", "household"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(last(), "household on. household (house) and office-worker (office) each bind her") {
		t.Fatalf("turned on again: %q", last())
	}
}

func TestPremisesChoiceNamesThreeBinders(t *testing.T) {
	mk := func(name, premises string) Plugin {
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte("name: "+name+"\nbinds: {premises: "+premises+"}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return Plugin{Name: name, Path: d}
	}
	got := premisesChoice("", []Plugin{mk("shop", "shop"), mk("household", "house"), mk("office-worker", "office")}, nil)
	if !strings.HasPrefix(got, "household (house), office-worker (office) and shop (shop) each bind her to a place") {
		t.Fatal(got)
	}
}
