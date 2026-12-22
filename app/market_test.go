package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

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
			  {"name": "google-services", "kind": "full", "category": "services/google", "source": {"source": "github", "repo": "nina-ai-dev/nina-google-plugin"}},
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
	if len(av) != 2 || av[1]["id"] != "google-services@nina-plugins" || av[1]["installed"] != true || av[0]["builtin"] != true ||
		av[1]["category"] != "services/google" || av[0]["category"] != "" {
		t.Fatalf("available: %v", av)
	}
	// loaded, its own plugin.yaml says its place, not the listing
	own := t.TempDir()
	os.WriteFile(filepath.Join(own, "plugin.yaml"), []byte("name: google-services\ncategory: skills/office\n"), 0o644)
	m.dir = func(name string) string { return map[string]string{"google-services": own}[name] }
	if got := m.View()["available"].([]map[string]any)[1]["category"]; got != "skills/office" {
		t.Fatalf("a loaded plugin's category %v, not its own word", got)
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

// A plugin is one card whichever marketplaces list it (the user's Pixel, 2026-12-18: a test marketplace listing the
// same plugins made each two cards): before an install, the official marketplace's listing, the other a choice
// (sources); installed, its installed source, marked; plugin_switch moves it to the other. CONTROL: listed by one
// marketplace only, no sources.
func TestOnePluginIsOneCard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		tw := tar.NewWriter(z)
		c := `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
		  {"name": "google-services", "version": "0.1.0", "source": {"source": "github", "repo": "nina-ai-dev/nina-google-plugin"}},
		  {"name": "weather", "version": "0.3.0", "source": {"source": "github", "repo": "nina-ai-dev/nina-weather-plugin"}}]}`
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
	  "plugins": [{"name": "google-services", "version": "0.2.0-test", "source": {"source": "path", "path": "google-services"}}]}`), 0o644)
	os.WriteFile(filepath.Join(local, "google-services", "plugin.yaml"), []byte("name: google-services\nversion: 0.2.0-test\n"), 0o644)
	m := newMarket(Config{PluginStore: t.TempDir()}, func() {})
	m.st.Codeload = srv.URL
	if _, err := m.st.AddMarketplace(market.Official); err != nil {
		t.Fatal(err)
	}
	if _, err := m.st.AddMarketplace(local); err != nil {
		t.Fatal(err)
	}
	card := func(name string) (map[string]any, int) {
		var hit map[string]any
		n := 0
		for _, a := range m.View()["available"].([]map[string]any) {
			if a["name"] == name {
				hit, n = a, n+1
			}
		}
		return hit, n
	}
	sources := func(a map[string]any) (out []string) {
		for _, s := range a["sources"].([]map[string]any) {
			mark := ""
			if s["installed"] == true {
				mark = "*"
			}
			out = append(out, s["marketplace"].(string)+" "+s["version"].(string)+mark)
		}
		return
	}
	g, n := card("google-services")
	if n != 1 || g["marketplace"] != "nina-plugins" || g["installed"] != false {
		t.Fatalf("before the install: %d cards, %v", n, g)
	}
	if got := sources(g); len(got) != 2 || got[0] != "here 0.2.0-test" || got[1] != "nina-plugins 0.1.0" {
		t.Fatalf("its sources: %v", got)
	}
	if w, n := card("weather"); n != 1 || w["sources"] != nil {
		t.Fatalf("CONTROL: listed once, no choice: %d %v", n, w)
	}
	if _, err := m.st.Install("google-services@here"); err != nil {
		t.Fatal(err)
	}
	g, n = card("google-services")
	if n != 1 || g["marketplace"] != "here" || g["installed"] != true || sources(g)[0] != "here 0.2.0-test*" {
		t.Fatalf("installed from here: %d cards, %v %v", n, g, sources(g))
	}
	if ok, err := m.Action("plugin_switch", "google-services@here"); !ok || err != nil || !strings.Contains(m.View()["last"].(string), "already") {
		t.Fatalf("CONTROL: the source it has: %v %v", err, m.View()["last"])
	}
	if ok, err := m.Action("plugin_switch", "google-services"); !ok || err == nil {
		t.Fatalf("no marketplace named: %v", err)
	}
	in, _ := m.st.Installed()
	if in["google-services"].Marketplace != "here" {
		t.Fatalf("a refused switch moved it: %v", in["google-services"])
	}
}

// plugin_switch moves an installed plugin to another marketplace listing it; one whose install fails puts back the one
// it had (the official listing's repository is not there here).
func TestASwitchThatFailsKeepsThePluginItHad(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-plugins/") {
			http.NotFound(w, r)
			return
		}
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		tw := tar.NewWriter(z)
		c := `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
		  {"name": "google-services", "version": "0.1.0", "source": {"source": "github", "repo": "nina-ai-dev/nina-google-plugin"}}]}`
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
	  "plugins": [{"name": "google-services", "version": "0.2.0-test", "source": {"source": "path", "path": "google-services"}}]}`), 0o644)
	os.WriteFile(filepath.Join(local, "google-services", "plugin.yaml"), []byte("name: google-services\nversion: 0.2.0-test\n"), 0o644)
	m := newMarket(Config{PluginStore: t.TempDir()}, func() {})
	m.st.Codeload = srv.URL
	m.st.AddMarketplace(market.Official)
	m.st.AddMarketplace(local)
	there := t.TempDir() // a second local marketplace listing it: a switch that works
	os.MkdirAll(filepath.Join(there, ".nina-plugin"), 0o755)
	os.MkdirAll(filepath.Join(there, "google-services"), 0o755)
	os.WriteFile(filepath.Join(there, ".nina-plugin", "marketplace.json"), []byte(`{"name": "there", "owner": {"name": "me"},
	  "plugins": [{"name": "google-services", "version": "0.3.0-test", "source": {"source": "path", "path": "google-services"}}]}`), 0o644)
	os.WriteFile(filepath.Join(there, "google-services", "plugin.yaml"), []byte("name: google-services\nversion: 0.3.0-test\n"), 0o644)
	m.st.AddMarketplace(there)
	if _, err := m.st.Install("google-services@here"); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Action("plugin_switch", "google-services@there"); !ok || err != nil {
		t.Fatalf("the switch: %v", err)
	}
	if in, _ := m.st.Installed(); in["google-services"].Marketplace != "there" || in["google-services"].Version != "0.3.0-test" {
		t.Fatalf("switched: %v", in["google-services"])
	}
	m.Action("plugin_switch", "google-services@here")
	if ok, err := m.Action("plugin_switch", "google-services@nina-plugins"); !ok || err == nil || !strings.Contains(err.Error(), "kept") {
		t.Fatalf("the failed switch: %v", err)
	}
	in, _ := m.st.Installed()
	if in["google-services"].Marketplace != "here" || in["google-services"].Version != "0.2.0-test" {
		t.Fatalf("not put back: %v", in["google-services"])
	}
}

// A provider of her home installed while she runs is not in her home (it is put together at her start): she starts
// again by herself to wire it, a few seconds on, and says so (the user, 2026-12-10: the host plugin on a running Pi,
// its readings refused until a restart). CONTROL: a plugin that is no home, or one already wired, restarts nothing;
// where she cannot restart herself, the person is told.
func TestAHomeInstalledWhileSheRunsWiresIt(t *testing.T) {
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
			  {"name": "host", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-host-plugin"}},
			  {"name": "search", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-search-plugin"}}]}`}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-host-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: host\nversion: 0.3.2\nmodule: {wasm: nina-host.wasm, home: true, readings: true}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-search-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: search\nversion: 0.1.0\nmodule: {wasm: nina-search.wasm}\n"}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	was := HomeRestartAfter
	HomeRestartAfter = 10 * time.Millisecond
	defer func() { HomeRestartAfter = was }()
	restarted := make(chan bool, 4)
	m := newMarket(Config{PluginStore: t.TempDir()}, func() { restarted <- true })
	m.st.Codeload = srv.URL
	m.reload = func() {} // her plugins read again (livereg.go): loaded, but her home is not made again
	restartedSoon := func() bool {
		select {
		case <-restarted:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	if _, err := m.Action("plugin_install", "search"); err != nil {
		t.Fatal(err)
	}
	if last := m.View()["last"].(string); strings.Contains(last, "home") || restartedSoon() {
		t.Fatalf("no home: %q, or she restarted", last)
	}
	if _, err := m.Action("plugin_install", "host"); err != nil {
		t.Fatal(err)
	}
	if last := m.View()["last"].(string); !strings.Contains(last, "she starts again in a few seconds to wire her home") || !restartedSoon() {
		t.Fatalf("a home installed while she runs: %q, or no restart", last)
	}
	m.procs = func() *procs { return &procs{home: &remoteHome{name: "host"}} } // wired at her start
	if s := m.wireHome("host", true); s != "" || restartedSoon() {
		t.Fatalf("already wired: %q, or she restarted", s)
	}
	m.procs, m.restart = nil, nil
	if s := m.wireHome("host", true); s != "; her home is wired at her next start" {
		t.Fatalf("no restart here: %q", s)
	}
}

// A plugin installed or upgraded while she runs that provides of her skills other than at her start (feeds 0.1.1 ->
// 0.2.0: its news skill new) makes her start again by herself, a few seconds on, and says so: her voice's skill tools
// (news, mail) are put together at her start (Pascal, 2026-12-13: "what is the news today?" went to a task and was
// refused until she was started again). CONTROL: a plugin providing nothing, or what it provided at her start,
// restarts nothing; where she cannot restart herself, the person is told.
func TestNoSkillAPluginProvidesRestartsHer(t *testing.T) {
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
			  {"name": "feeds", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-feeds-plugin"}},
			  {"name": "mailer", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-mailer-plugin"}},
			  {"name": "search", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-search-plugin"}},
			  {"name": "chat", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-chat-plugin"}},
			  {"name": "searx", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-searx-plugin"}},
			  {"name": "cal", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-cal-plugin"}},
			  {"name": "pics", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-pics-plugin"}}]}`}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-feeds-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: feeds\nversion: 0.2.0\nmodule: {wasm: nina-feeds.wasm}\nprovides: {news: [headlines]}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-mailer-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: mailer\nversion: 0.3.0\nmodule: {wasm: nina-mailer.wasm}\nprovides: {mail: [read, draft]}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-chat-plugin/"): // as the communication plugin: its book only
			w.Write(tgz(map[string]string{"plugin.yaml": "name: chat\nversion: 0.6.0\nmodule: {wasm: nina-chat.wasm}\nprovides: {contacts: [find, read]}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-cal-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: cal\nversion: 0.1.0\nmodule: {wasm: nina-cal.wasm}\nprovides: {agenda: {handles: {nina_cal: primary}}}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-pics-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: pics\nversion: 0.1.0\nmodule: {wasm: nina-pics.wasm}\nprovides: {media: [videos, photos]}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-searx-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: searx\nversion: 0.1.0\nmodule: {wasm: nina-searx.wasm}\nprovides: {search: true}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-search-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: search\nversion: 0.1.0\nmodule: {wasm: nina-search.wasm}\n"}))
		case strings.Contains(r.URL.Path, "/releases/download/"): // each one's module (market.Store.Releases)
			w.Write([]byte("\x00asm\x01\x00\x00\x00"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	was := HomeRestartAfter
	HomeRestartAfter = 10 * time.Millisecond
	defer func() { HomeRestartAfter = was }()
	restarted := make(chan bool, 4)
	m := newMarket(Config{PluginStore: t.TempDir()}, func() { restarted <- true })
	m.st.Codeload, m.st.Releases = srv.URL, srv.URL
	m.reload = func() {}
	restartedSoon := func() bool {
		select {
		case <-restarted:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	// every kind of skill a plugin provides is found among her running plugins at each use (skills.go liveSkill): none
	// asks a new start (the user, 2026-12-17: no plugin install restarts her): nothing, mail, contacts, web search,
	// news, agenda, media
	for _, name := range []string{"search", "mailer", "chat", "searx", "feeds", "cal", "pics"} {
		if _, err := m.Action("plugin_install", name); err != nil {
			t.Fatal(err)
		}
		if last := m.View()["last"].(string); strings.Contains(last, "skills") || restartedSoon() {
			t.Fatalf("%s: its skills as at her start, or asked at each call: %q, or she restarted", name, last)
		}
	}
	m.restart = nil
}

// An installed plugin's own rules (package:) go into her running gate as it is installed, with no new start (the
// user, 2026-12-17: installing a plugin must not restart her); rules in her composition (domains:) still wait for her
// next start, and say so.
func TestAPluginsOwnRulesAreLoadedAsItIsInstalled(t *testing.T) {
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
			  {"name": "kitchen", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-kitchen-plugin"}},
			  {"name": "oldstyle", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-oldstyle-plugin"}}]}`}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-kitchen-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: kitchen\nversion: 0.1.0\nmodule: {wasm: nina-kitchen.wasm}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-oldstyle-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: oldstyle\nversion: 0.1.0\nmodule: {wasm: nina-oldstyle.wasm}\ndomains: [oldstyle]\n"}))
		case strings.Contains(r.URL.Path, "/releases/download/"):
			w.Write([]byte("\x00asm\x01\x00\x00\x00"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	restarted := make(chan bool, 4)
	m := newMarket(Config{PluginStore: t.TempDir()}, func() { restarted <- true })
	m.st.Codeload, m.st.Releases = srv.URL, srv.URL
	var order []string
	m.reload = func() { order = append(order, "reload") }
	m.rules = func(name string) string { order = append(order, "rules "+name); return "; its own rules are hers now" }
	if _, err := m.Action("plugin_install", "kitchen"); err != nil {
		t.Fatal(err)
	}
	last := m.View()["last"].(string)
	if !strings.Contains(last, "its own rules are hers now") || strings.Contains(last, "next start") {
		t.Fatalf("its own rules, loaded as it is installed: %q", last)
	}
	if strings.Join(order, ", ") != "reload, rules kitchen" {
		t.Fatalf("its process first (reload), then its rules: %v", order)
	}
	// CONTROL: a plugin's domains: names where its packages are built into an image, and promises nothing at an
	// install: rules come with an image (skill: composition, taken by herself) or a package (above)
	if _, err := m.Action("plugin_install", "oldstyle"); err != nil {
		t.Fatal(err)
	}
	if last := m.View()["last"].(string); strings.Contains(last, "at her next start") {
		t.Fatalf("a plugin's domains: said to wait for her start: %q", last)
	}
	select {
	case <-restarted:
		t.Fatal("she restarted for an install")
	case <-time.After(100 * time.Millisecond):
	}
}

// No place keeps a plugin from starting (nina-narratives methodology/PREMISES-AND-ROLES.md: "every installed plugin's
// tools are hers"; before, Pascal 2026-12-18: feeds, kitchen and travel on office premises were installed and never
// ran, an older plugin's binds: tasks: plugins listing who was admitted). With such a plugin installed beside them,
// a plugin it does not list installs as any other: "installed", its entry with no "started" and no "why", and her
// store has nothing to say of it at her start.
func TestNoPlaceKeepsAPluginFromStarting(t *testing.T) {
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
			  {"name": "feeds", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-feeds-plugin"}},
			  {"name": "search", "kind": "endpoints", "source": {"source": "github", "repo": "nina-ai-dev/nina-search-plugin"}}]}`}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-feeds-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: feeds\nversion: 0.3.0\nmodule: {wasm: nina-feeds.wasm}\n"}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-search-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: search\nversion: 0.2.0\nmodule: {wasm: nina-search.wasm}\n"}))
		case strings.Contains(r.URL.Path, "/releases/download/"):
			w.Write([]byte("\x00asm\x01\x00\x00\x00"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	store := t.TempDir()
	older := filepath.Join(t.TempDir(), "office-worker") // an older plugin that listed whom its premises admit
	if err := os.MkdirAll(older, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(older, "plugin.yaml"), []byte("name: office-worker\nbinds: {premises: office, tasks: {plugins: [search], refuse: [feeds_read]}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := Config{PluginStore: store, Plugins: []Plugin{{Name: "office-worker", Path: older}}}
	if b, err := activeBinding(c.Plugins, nil, t.Logf); err != nil || b == nil || b.Plugin != "office-worker" {
		t.Fatalf("CONTROL: the older plugin is read: %+v %v", b, err)
	}
	m := newMarket(c, nil)
	m.st.Codeload, m.st.Releases = srv.URL, srv.URL
	m.reload = func() {}
	entry := func(name string) map[string]any {
		for _, in := range m.View()["installed"].([]map[string]any) {
			if in["name"] == name {
				return in
			}
		}
		return nil
	}
	for _, name := range []string{"search", "feeds"} { // the one it listed, and the one it did not
		if _, err := m.Action("plugin_install", name); err != nil {
			t.Fatal(name, err)
		}
		if last := m.View()["last"].(string); !strings.Contains(last, name+" ") || !strings.Contains(last, "installed") || strings.Contains(last, "not started") {
			t.Errorf("%s: its install's words: %q", name, last)
		}
		if in := entry(name); in == nil || in["started"] != nil || in["why"] != nil {
			t.Errorf("%s: its entry: %v", name, in)
		}
	}
	if m2 := newMarket(c, nil); m2.View()["last"].(string) != "" { // her next start
		t.Errorf("her store's words at her start: %q", m2.View()["last"])
	}
}

// Her own restart (plugin_restart with no name: her Backups' and Settings' "Restart her") is hers with no plugin store
// too (R2, 2026-12-18: with plugin_store none the action was unknown, and a restore never came back). CONTROLS: a
// named plugin's restart and a market's own are not taken from the market; another action is not hers.
func TestHerRestartWithNoPluginStore(t *testing.T) {
	restarted := make(chan bool, 1)
	restart := func() { restarted <- true }
	if ok, err := ownRestart(nil, restart, "plugin_restart", " "); !ok || err != nil {
		t.Fatalf("no market: %v %v", ok, err)
	}
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("no market: she was not started again")
	}
	if ok, _ := ownRestart(nil, restart, "plugin_restart", "home-assistant"); ok {
		t.Fatal("CONTROL: a named plugin's restart is not hers")
	}
	if ok, _ := ownRestart(newMarket(Config{PluginStore: t.TempDir()}, restart), restart, "plugin_restart", ""); ok {
		t.Fatal("CONTROL: with a market it is the market's")
	}
	if ok, _ := ownRestart(nil, restart, "plugin_refresh", ""); ok {
		t.Fatal("CONTROL: another action is not hers")
	}
	if ok, err := ownRestart(nil, nil, "plugin_restart", ""); !ok || err == nil {
		t.Fatal("no restart to call: said, not silent")
	}
	select {
	case <-restarted:
		t.Fatal("restarted by a CONTROL")
	default:
	}
}

// A device plugin asks for household in the marketplace, and installing one brings it (nina-narratives
// methodology/PREMISES-AND-ROLES.md: devices she sees and does nothing with until the household's rules are there).
// And her personality, which she ships (the user, 2026-12-19: "is default into Nina and can be upgraded"): its later
// version installed runs in place of hers after a start of hers, its uninstall brings hers back the same way.
// CONTROLS: a second device plugin brings nothing more (household is there); a plugin that asks for nothing brings
// nothing; the shipped one's same version installed waits beside it, no start.
func TestADevicePluginBringsHouseholdAndHerPersonalityUpgrades(t *testing.T) {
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
	personality := "0.6.2"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		repo := strings.Split(strings.TrimPrefix(r.URL.Path, "/nina-ai-dev/"), "/")[0]
		switch repo {
		case "nina-plugins":
			w.Write(tgz(map[string]string{market.ManifestPath: `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
			  {"name": "tuya", "source": {"source": "github", "repo": "nina-ai-dev/nina-tuya-plugin"}, "brings": ["household"]},
			  {"name": "prana", "source": {"source": "github", "repo": "nina-ai-dev/nina-prana-plugin"}, "brings": ["household"]},
			  {"name": "household", "source": {"source": "github", "repo": "nina-ai-dev/nina-household-plugin"}},
			  {"name": "feeds", "source": {"source": "github", "repo": "nina-ai-dev/nina-feeds-plugin"}},
			  {"name": "personality", "source": {"source": "github", "repo": "nina-ai-dev/nina-personality-plugin"}}]}`}))
		case "nina-personality-plugin":
			w.Write(tgz(map[string]string{"plugin.yaml": "name: personality\nversion: " + personality + "\n"}))
		case "nina-tuya-plugin", "nina-prana-plugin", "nina-household-plugin", "nina-feeds-plugin":
			name := strings.TrimSuffix(strings.TrimPrefix(repo, "nina-"), "-plugin")
			w.Write(tgz(map[string]string{"plugin.yaml": "name: " + name + "\nversion: 0.1.0\n"}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	store, opt := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(opt, "plugin.yaml"), []byte("name: personality\nversion: 0.6.1\n"), 0o644)
	c := Config{PluginStore: store, Plugins: []Plugin{{Name: "personality", Path: opt, Shipped: true}}}
	restarts := 0
	HomeRestartAfter = 0
	defer func() { HomeRestartAfter = 4 * time.Second }()
	m := newMarket(c, func() { restarts++ })
	m.st.Codeload, m.st.Releases = srv.URL, srv.URL
	m.reload = func() {}
	installed := func() []string {
		in, _ := m.st.Installed()
		var n []string
		for k := range in {
			n = append(n, k)
		}
		sort.Strings(n)
		return n
	}
	do := func(action, arg string) string {
		t.Helper()
		if _, err := m.Action(action, arg); err != nil {
			t.Fatal(action, arg, err)
		}
		time.Sleep(50 * time.Millisecond) // a start of hers, if one was asked, has been
		return m.View()["last"].(string)
	}
	if said := do("plugin_install", "feeds"); strings.Contains(said, "asks for") || !slices.Equal(installed(), []string{"feeds"}) {
		t.Errorf("CONTROL a plugin that asks for nothing: %q %v", said, installed())
	}
	if said := do("plugin_install", "tuya"); !strings.Contains(said, "with household, which it asks for") ||
		!slices.Equal(installed(), []string{"feeds", "household", "tuya"}) {
		t.Errorf("a device plugin: %q %v", said, installed())
	}
	if said := do("plugin_install", "prana"); strings.Contains(said, "asks for") || len(installed()) != 4 {
		t.Errorf("CONTROL household there already: %q %v", said, installed())
	}
	shown := false // her Plugins card: the one she ships is installed with her (K2: Off, no Uninstall; nina-kiosk)
	for _, a := range m.View()["available"].([]map[string]any) {
		if a["name"] == "personality" {
			shown = a["shipped"] == true && a["shipped_version"] == "0.6.1" && a["installed"] == false
		}
	}
	if !shown {
		t.Errorf("her Plugins card does not say she ships personality: %v", m.View()["available"])
	}
	before := restarts
	if said := do("plugin_install", "personality"); !strings.Contains(said, "in place of the one she ships (0.6.1)") ||
		!strings.Contains(said, "she starts again") || restarts != before+1 {
		t.Errorf("her personality's upgrade: %q, %d starts", said, restarts-before)
	}
	if got := withInstalled(c.Plugins, store, t.Logf); got[0].Name != "personality" || got[0].Path == opt {
		t.Errorf("at her start, the upgrade: %+v", got[0])
	}
	before = restarts
	if said := do("plugin_uninstall", "personality"); !strings.Contains(said, "she runs the one she ships again") || restarts != before+1 {
		t.Errorf("its uninstall: %q, %d starts", said, restarts-before)
	}
	if got := withInstalled(c.Plugins, store, t.Logf); got[0].Path != opt {
		t.Errorf("at her start, the one she ships: %+v", got[0])
	}
	personality, before = "0.6.1", restarts
	if said := do("plugin_install", "personality"); !strings.Contains(said, "she keeps the one she ships (0.6.1)") || restarts != before {
		t.Errorf("CONTROL the same version: %q, %d starts", said, restarts-before)
	}
}

// TestHerPluginsFollowHerOntology: the user, 2026-12-19: "if somebody installs older version, it will not be compatible
// with the pinned runtime ... when we release pinned runtime and new version for Nina, the plugins should be upgraded
// automatically". A listing offers each version for the ontologies it is certified with (market fit.go); a Nina installs
// the one for hers, and at her start her plugins follow her: a newer ontology moves them, a retired one is replaced.
func TestHerPluginsFollowHerOntology(t *testing.T) {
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
	const before, after = "bbbbbbbbbbbb", "aaaaaaaaaaaa" // her ontology before her release, and after it
	listing := `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
	  {"name": "feeds", "source": {"source": "github", "repo": "nina-ai-dev/nina-feeds-plugin", "ref": "v0.1.0"}},
	  {"name": "office-worker", "source": {"source": "github", "repo": "nina-ai-dev/nina-office-worker-plugin", "ref": "v0.4.8"}},
	  {"name": "household", "version": "0.2.0", "source": {"source": "github", "repo": "nina-ai-dev/nina-household-plugin", "ref": "v0.2.0"},
	   "versions": [
	     {"version": "0.3.0", "source": {"source": "github", "repo": "nina-ai-dev/nina-household-plugin", "ref": "v0.3.0"}, "ontologies": ["` + after + `"]},
	     {"version": "0.2.0", "source": {"source": "github", "repo": "nina-ai-dev/nina-household-plugin", "ref": "v0.2.0"}, "ontologies": ["` + before + `"]}]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/nina-ai-dev/"), "/")
		repo, ref := parts[0], parts[len(parts)-1]
		switch repo {
		case "nina-plugins":
			w.Write(tgz(map[string]string{market.ManifestPath: listing}))
		case "nina-feeds-plugin", "nina-office-worker-plugin", "nina-household-plugin", "nina-personality-plugin":
			name := strings.TrimSuffix(strings.TrimPrefix(repo, "nina-"), "-plugin")
			w.Write(tgz(map[string]string{"plugin.yaml": "name: " + name + "\nversion: " + strings.TrimPrefix(ref, "v") + "\n"}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := Config{PluginStore: t.TempDir()}
	HomeRestartAfter = 0
	defer func() { HomeRestartAfter = 4 * time.Second }()
	restarts := 0
	m := newMarket(c, func() { restarts++ })
	m.binder = func() (string, string, string) { return "household", "household", "" } // the image she runs: household's
	m.st.Codeload, m.st.Releases, m.st.API = srv.URL, srv.URL, srv.URL                 // never GitHub's: a ref's commit not found here, its archive by the ref
	m.reload = func() {}
	versions := func() map[string]string {
		in, _ := m.st.Installed()
		out := map[string]string{}
		for k, v := range in {
			out[k] = v.Version
		}
		return out
	}
	m.st.Ontology = before // a Nina of the ontology before
	for _, p := range []string{"feeds", "office-worker", "household"} {
		if _, err := m.Action("plugin_install", p); err != nil {
			t.Fatal(p, err)
		}
	}
	if v := versions(); v["household"] != "0.2.0" || v["office-worker"] != "0.4.8" || v["feeds"] != "0.1.0" {
		t.Fatalf("a Nina of the ontology before installs its versions: %v", v)
	}
	if done := m.follow(); len(done) != 0 {
		t.Errorf("CONTROL nothing moved: she follows nothing, %v", done)
	}
	// her release: a new ontology, and the listing retires office-worker for personality and household
	m.st.Ontology = after
	listing = strings.Replace(listing, `"ref": "v0.4.8"}}`, `"ref": "v0.4.8"}, "replaced_by": ["personality", "household"]}`, 1)
	listing = strings.Replace(listing, `"plugins": [`, `"plugins": [
	  {"name": "personality", "source": {"source": "github", "repo": "nina-ai-dev/nina-personality-plugin", "ref": "v0.6.0"},
	   "versions": [{"version": "0.6.0", "source": {"source": "github", "repo": "nina-ai-dev/nina-personality-plugin", "ref": "v0.6.0"}, "ontologies": ["`+after+`"]}]},`, 1)
	done := m.follow()
	time.Sleep(50 * time.Millisecond) // a start of hers, if one was asked, has been
	if restarts != 1 || !slices.ContainsFunc(done, func(s string) bool { return strings.HasPrefix(s, "household 0.2.0 (") }) {
		t.Errorf("the image she runs moved: %d starts of hers (want 1), %v", restarts, done)
	}
	if v := versions(); v["household"] != "0.3.0" || v["personality"] != "0.6.0" || v["office-worker"] != "" || v["feeds"] != "0.1.0" {
		t.Fatalf("her plugins did not follow her ontology: %v (%v)", v, done)
	}
	if done := m.follow(); len(done) != 0 || restarts != 1 {
		t.Errorf("CONTROL her next start: nothing to follow, %v, %d starts", done, restarts)
	}
	if _, err := m.Action("plugin_install", "office-worker"); err == nil || !strings.Contains(err.Error(), "retired") {
		t.Errorf("a retired plugin installed again: %v", err)
	}
	ids, all, _ := m.st.Available()
	if slices.Contains(ids, "office-worker@nina-plugins") || all["household@nina-plugins"].Version != "0.3.0" {
		t.Errorf("her Plugins card offers what is not for her: %v, household %s", ids, all["household@nina-plugins"].Version)
	}
	m.st.Ontology = "cccccccccccc" // a Nina of an ontology no version names: what is installed stays
	if done := m.follow(); len(done) != 0 || versions()["household"] != "0.3.0" {
		t.Errorf("no version for her ontology: %v %v", done, versions())
	}
	if _, err := m.Action("plugin_uninstall", "household"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action("plugin_install", "household"); err == nil || !strings.Contains(err.Error(), "certified with her ontology") {
		t.Errorf("a version not certified with her ontology installed: %v", err)
	}
}
