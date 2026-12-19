package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/market"
)

// Her store and the image she runs (nina-narratives methodology/PREMISES-AND-ROLES.md): a plugin that brings an image
// installed, turned on, turned off or uninstalled changes which image is the widest, and she takes it by herself (she
// starts again a few seconds on; nothing is asked of the person, and no role in her config chooses). Two images of
// which neither contains the other: the install says which one she runs, and her Plugins card keeps saying it.
// CONTROLS: a plugin that brings no image changes nothing; the image she runs already is not taken again.
func TestHerStoreTakesTheWidestImage(t *testing.T) {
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
	comp := func(members string) string { return "specialists: [" + members + "]\n" }
	skill := "kind: knowledge\nskill: {composition: domains/composition.yaml}\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-plugins/"):
			w.Write(tgz(map[string]string{market.ManifestPath: `{"name": "nina-plugins", "owner": {"name": "nina-ai-dev"}, "plugins": [
			  {"name": "household", "kind": "knowledge", "source": {"source": "github", "repo": "nina-ai-dev/nina-household-plugin"}},
			  {"name": "personality", "kind": "knowledge", "source": {"source": "github", "repo": "nina-ai-dev/nina-personality-plugin"}},
			  {"name": "car", "kind": "knowledge", "source": {"source": "github", "repo": "nina-ai-dev/nina-car-plugin"}},
			  {"name": "search", "kind": "full", "source": {"source": "github", "repo": "nina-ai-dev/nina-search-plugin"}}]}`}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-household-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: household\nversion: 0.3.0\n" + skill, "domains/composition.yaml": comp("timers, music, attention, devices, air")}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-personality-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: personality\nversion: 0.6.0\n" + skill, "domains/composition.yaml": comp("timers, music, attention")}))
		case strings.HasPrefix(r.URL.Path, "/nina-ai-dev/nina-car-plugin/"):
			w.Write(tgz(map[string]string{"plugin.yaml": "name: car\nversion: 0.1.0\n" + skill, "domains/composition.yaml": comp("timers, music, seats, route")}))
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

	restarted := make(chan bool, 4)
	m.restart = func() { restarted <- true }
	m.disable = func(name string) error { return m.st.SetDisabled(name, true) }
	m.enable = func(name string) error { return m.st.SetDisabled(name, false) }
	running := "" // the plugin whose image she runs ("" her own): after each start, what her next start would take
	m.binder = func() (string, string, string) { next, called := nextBinding(c, nil); return running, next, called }
	old := HomeRestartAfter
	HomeRestartAfter = 10 * time.Millisecond
	defer func() { HomeRestartAfter = old }()
	took := func(what, whose string) {
		t.Helper()
		if !strings.Contains(last(), "she starts again in a few seconds, with "+whose) {
			t.Fatalf("%s: said %q, not that she takes %s", what, last(), whose)
		}
		select {
		case <-restarted:
			running, _ = nextBinding(c, nil)
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: she did not start again", what)
		}
	}
	stays := func(what string) {
		t.Helper()
		select {
		case <-restarted:
			t.Fatalf("CONTROL: %s, and she started again (%q)", what, last())
		case <-time.After(60 * time.Millisecond):
		}
		if strings.Contains(last(), "she starts again") {
			t.Fatalf("CONTROL: %s: said %q", what, last())
		}
	}
	do := func(action, name string) {
		t.Helper()
		if _, err := m.Action(action, name); err != nil {
			t.Fatal(action, name, err)
		}
	}
	// CONTROL: a plugin that brings no image
	do("plugin_install", "search")
	stays("a plugin with no image installed")
	// her personality installed: its image is the widest, she takes it
	do("plugin_install", "personality")
	took("her personality installed", "personality's rules")
	// the household on top: its image contains her personality's, she takes it, and nothing is left to choose
	do("plugin_install", "household")
	took("the household installed", "household's rules")
	if strings.Contains(last(), "each bring") || m.View()["premises"] != nil {
		t.Fatalf("CONTROL: one image contains the other: %q, card %v", last(), m.View()["premises"])
	}
	// CONTROL: a plugin with no image turned off: the same image
	do("plugin_disable", "search")
	stays("a plugin with no image turned off")
	// the household turned off: her personality's is the widest left; on again: the household's
	do("plugin_disable", "household")
	took("the household turned off", "personality's rules")
	do("plugin_enable", "household")
	took("the household turned on", "household's rules")
	// an image apart: the larger still runs, the install says so and her card keeps saying it
	do("plugin_install", "car")
	stays("an image apart installed beside a larger one")
	for _, want := range []string{"car 0.1.0 installed", "household and car each bring a whole set of rules", "she runs household's"} {
		if !strings.Contains(last(), want) {
			t.Fatalf("the install said %q: no %q", last(), want)
		}
	}
	if p, _ := m.View()["premises"].(string); !strings.HasPrefix(p, "household and car each bring a whole set of rules") {
		t.Fatalf("her Plugins card is told %q", p)
	}
	do("plugin_uninstall", "car")
	stays("the image apart uninstalled")
	if m.View()["premises"] != nil {
		t.Fatalf("the image apart gone, her card still told %v", m.View()["premises"])
	}
	// uninstalled down to none: back to her personality's, then to her own
	do("plugin_uninstall", "household")
	took("the household uninstalled", "personality's rules")
	do("plugin_uninstall", "personality")
	took("her personality uninstalled", "her own rules")
	// no way to restart here: the person is told
	m.restart = nil
	do("plugin_install", "personality")
	if !strings.Contains(last(), "she runs personality's rules at her next start") {
		t.Fatalf("no restart here: %q", last())
	}
}
