package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/setup"
)

const oldKey = "made-up-old-openrouter-key"

// androidConf is the Android app's settings where they name keys and models (nina-pocket tests its own).
const androidConf = `
tasks:
  enabled: true
  provider: google
  model: gemini-3.8-flash
  key: ~/.config/fsttm/gemini.key
  fallback:
    - {provider: google, model: gemini-3.5-flash, key: ~/.config/fsttm/gemini.key}
narration: {enabled: true, start_on: false, provider: google, google_key: ~/.config/fsttm/gemini.key}
`

// onlyFake lets a request go only to the fake server: no real address is called.
type onlyFake struct{ addr string }

func (o onlyFake) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != o.addr {
		return nil, fmt.Errorf("not the fake server")
	}
	return http.DefaultTransport.RoundTrip(r)
}

// openRouterSetup is her setup from the config, on a device with an old key at the old default path and its setup's
// OpenRouter a fake one. What OpenRouter got is asked of the function it returns.
func openRouterSetup(t *testing.T, conf string) (s *setup.Setup, home string, got func() []string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OPENROUTER_API_KEY", "")
	for _, f := range []string{".config/nina/openrouter.env", "named/openrouter.env"} {
		os.MkdirAll(filepath.Dir(filepath.Join(home, f)), 0o700)
		if err := os.WriteFile(filepath.Join(home, f), []byte("OPENROUTER_API_KEY="+oldKey+"-"+strings.Split(f, "/")[0]+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var seen []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		fmt.Fprint(w, `{"data":{}}`)
	}))
	t.Cleanup(fake.Close)
	L, err := nlog.Open(filepath.Join(t.TempDir(), "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { L.Close() })
	var c Config
	if err := LoadConfig([]byte(conf), &c); err != nil {
		t.Fatal(err)
	}
	s = newSetup(c, "", "", Backends{}, nil, &App{}, L)
	s.Say = func(string) {}
	s.E = setup.Endpoints{OpenRouter: fake.URL}
	s.HTTP = &http.Client{Transport: onlyFake{fake.Listener.Addr().String()}}
	return s, home, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// Where the config names no OpenRouter (the Android app, nina-core's first settings), a key left on the device from before
// goes nowhere: not at a start, not by any setup action, and it is left as it was (claudia's review, run: every
// start sent it to OpenRouter).
func TestAnOldOpenRouterKeyIsLeftAlone(t *testing.T) {
	core, err := os.ReadFile("../packaging/deb/nina.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for what, conf := range map[string]string{"Android": androidConf, "nina-core": strings.NewReplacer("@CFG@", "/cfg", "@DATA@", "/data", "@MPD@", "").Replace(string(core)), // as nina-start fills it "nothing named": "log: x\n",
		"narration on this machine": "narration: {enabled: true, provider: local, key: ~/.config/nina/openrouter.env}\n"} {
		s, home, got := openRouterSetup(t, conf)
		file := filepath.Join(home, ".config/nina/openrouter.env")
		before, _ := os.ReadFile(file)
		s.Refresh(context.Background())
		for _, a := range [][2]string{{"setup_add", "openrouter"}, {"setup_check", ""}, {"setup_value", "a-new-key"}, {"setup_done", ""}, {"setup_next", ""},
			{"setup_add", " openrouter "}, {"setup_status", ""}, {"setup_close", ""}} {
			s.Action(a[0], a[1])
		}
		if g := got(); len(g) != 0 {
			t.Errorf("%s: OpenRouter was called: %q", what, g)
		}
		if s.P.OpenRouter != "" {
			t.Errorf("%s: it knows the file %q", what, s.P.OpenRouter)
		}
		for _, in := range s.List {
			if in.ID == "openrouter" {
				t.Errorf("%s: the setup has the OpenRouter step", what)
			}
		}
		if len(s.List) < 2 { // her own steps (Home Assistant's is its plugin's since 2026-12-03)
			t.Errorf("CONTROL, %s: the setup has only %d steps", what, len(s.List))
		}
		if after, _ := os.ReadFile(file); string(after) != string(before) {
			t.Errorf("%s: the person's old file was changed", what)
		}
	}
}

// A device whose own config names OpenRouter and its key's file keeps it: that file, and no other.
func TestANamedOpenRouterStillWorks(t *testing.T) {
	for what, conf := range map[string]string{
		"a fallback":        "tasks: {enabled: true, provider: google, model: m, key: k, fallback: [{provider: openrouter, model: x, key: ~/named/openrouter.env}]}\n",
		"the tasks":         "tasks: {enabled: true, provider: openrouter, model: x, key: ~/named/openrouter.env}\n",
		"narration, auto":   "narration: {enabled: true, provider: auto, key: ~/named/openrouter.env}\n",
		"narration through": "narration: {enabled: true, provider: openrouter, key: ~/named/openrouter.env}\n",
	} {
		s, _, got := openRouterSetup(t, conf)
		s.Refresh(context.Background())
		if g := got(); len(g) != 1 || g[0] != "/key Bearer "+oldKey+"-named" {
			t.Errorf("%s: OpenRouter got %q", what, g)
		}
	}
	// named with no file for its key (the environment's): nothing to check or to save to, and no default file
	s, _, got := openRouterSetup(t, "tasks: {enabled: true, provider: openrouter, model: x}\n")
	if s.Refresh(context.Background()); len(got()) != 0 || s.P.OpenRouter != "" {
		t.Errorf("no file is named, and %q was used: %q", s.P.OpenRouter, got())
	}
}
