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

// Her settings page installs a plugin through plugin_… actions (the tablet's way: no git, no nina-plugin) and
// reads the settings event's market: the official marketplace known at the first action, its plugins, what is
// installed, a restart wanted.
func TestHerSettingsInstallAPlugin(t *testing.T) {
	tgz := func(files map[string]string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": strings.Repeat("a", 40)}})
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
			  {"name": "google-services", "kind": "full", "source": {"source": "github", "repo": "nina-ai-dev/nina-google-plugin"}},
			  {"name": "android", "kind": "endpoints", "source": {"source": "builtin", "app": "nina-pocket"}}]}`}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-google-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: google-services\nversion: 0.1.0\n"}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	restarted := make(chan bool, 1)
	m := newMarket(Config{PluginStore: t.TempDir()}, func() { restarted <- true })
	m.st.Codeload = srv.URL
	told := 0
	m.Changed = func() { told++ }
	if ok, err := m.Action("plugin_install", "google-services"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	v := m.View()
	if v["restart"] != true || told != 1 || !strings.Contains(v["last"].(string), "google-services 0.1.0 installed") {
		t.Fatalf("%v (told %d)", v, told)
	}
	av := v["available"].([]map[string]any)
	if len(av) != 2 || av[1]["id"] != "google-services@nina-plugins" || av[1]["installed"] != true || av[0]["builtin"] != true {
		t.Fatalf("available: %v", av)
	}
	if mk := v["marketplaces"].([]map[string]any); len(mk) != 1 || mk[0]["official"] != true {
		t.Fatalf("marketplaces: %v", mk)
	}
	if _, err := m.Action("plugin_install", "android"); err == nil || !strings.Contains(m.View()["last"].(string), "built into nina-pocket") {
		t.Fatal("a builtin:", err)
	}
	if ok, _ := m.Action("setup_status", ""); ok {
		t.Fatal("not the market's action")
	}
	m.Action("plugin_restart", "")
	<-restarted
	if newMarket(Config{PluginStore: "none"}, nil) != nil {
		t.Fatal("plugin_store none: no market")
	}
	var none *marketUI
	if ok, _ := none.Action("plugin_install", "x"); ok || none.View() != nil {
		t.Fatal("a nil market answers nothing")
	}
}

// A plugin installed from one marketplace is one card: the same name another marketplace lists is not offered beside
// it (its install would be refused). CONTROL: before the install, both listings are offered.
func TestOnePluginIsOneCard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		tw := tar.NewWriter(z)
		c := `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
		  {"name": "google-services", "source": {"source": "github", "repo": "nina-ai-dev/nina-google-plugin"}}]}`
		tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "top/" + market.ManifestPath, Mode: 0o644, Size: int64(len(c))})
		tw.Write([]byte(c))
		tw.Close()
		z.Close()
		w.Write(b.Bytes())
	}))
	defer srv.Close()
	local := t.TempDir()
	os.MkdirAll(filepath.Join(local, ".nina-plugin"), 0o755)
	os.MkdirAll(filepath.Join(local, "google-services"), 0o755)
	os.WriteFile(filepath.Join(local, ".nina-plugin", "marketplace.json"), []byte(`{"name": "here", "owner": {"name": "me"},
	  "plugins": [{"name": "google-services", "source": {"source": "path", "path": "google-services"}}]}`), 0o644)
	os.WriteFile(filepath.Join(local, "google-services", "plugin.yaml"), []byte("name: google-services\nversion: 0.2.0\n"), 0o644)
	m := newMarket(Config{PluginStore: t.TempDir()}, func() {})
	m.st.Codeload = srv.URL
	if _, err := m.st.AddMarketplace(market.Official); err != nil {
		t.Fatal(err)
	}
	if _, err := m.st.AddMarketplace(local); err != nil {
		t.Fatal(err)
	}
	ids := func() (out []string) {
		for _, a := range m.View()["available"].([]map[string]any) {
			out = append(out, a["id"].(string))
		}
		return
	}
	if got := ids(); len(got) != 2 {
		t.Fatalf("CONTROL: before the install: %v", got)
	}
	if _, err := m.st.Install("google-services@here"); err != nil {
		t.Fatal(err)
	}
	if got := ids(); len(got) != 1 || got[0] != "google-services@here" {
		t.Errorf("after the install: %v, want only google-services@here", got)
	}
}
