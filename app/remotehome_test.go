package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-core/core"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// fakeHome: a home's process as MCP (its nina_home_ tools and one of its own for her tasks), keeping what it was asked.
func fakeHome(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string         `json:"name"`
				Args map[string]any `json:"arguments"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var res any = map[string]any{}
		text := func(v any) map[string]any {
			b, _ := json.Marshal(v)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/list":
			res = map[string]any{"tools": []any{
				map[string]any{"name": "nina_home_do", "inputSchema": map[string]any{"type": "object"}},
				map[string]any{"name": "nina_plugin_test", "inputSchema": map[string]any{"type": "object"}},
				map[string]any{"name": "ha_search", "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			a, _ := json.Marshal(q.Params.Args)
			mu.Lock()
			got = append(got, q.Params.Name+" "+string(a))
			mu.Unlock()
			switch q.Params.Name {
			case "nina_home_wire":
				res = text(homeCaps{Has: []string{"hass"}, Device: true, Music: true, Agenda: true, Handles: map[string]string{"shopping": "todo.shopping"},
					Reader: true, Hosts: []homeHostCaps{{Package: "glow", Outcomes: []string{"done"}, MoodKind: "colour"}}, Watch: true, Observed: true, Presence: true})
			case "nina_home_do":
				res = text(map[string]bool{"ok": q.Params.Args["op"] == "on"})
			case "nina_home_agenda":
				res = text(map[string]any{"items": []string{"milk"}})
			case "nina_home_read":
				res = text(map[string]any{"lists": []registry.Named{{ID: "todo.shopping", Name: "Shopping"}}})
			case "nina_home_host":
				res = text(map[string]any{"lines": []string{"+glow_ready"}, "mood_now": "sleep"})
			default:
				res = text(map[string]any{})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

// Her home in its own process (the user, 2026-12-04: Home Assistant, its plugin and Nina three parts): what it says it
// brings is wired, her rules' commands, player, lists and the glow's beats cross its MCP; what it posts reaches her world
// only with its own token; her tasks see its own tools, never the nina_home_ ones. CONTROLS: a device it says no to is
// false; a post with another's token is refused; a reading before her world takes it is an error it retries on.
func TestHerHomeIsItsOwnProcess(t *testing.T) {
	srv, got := fakeHome(t)
	h := &remoteHome{name: "home-assistant", url: srv.URL}
	ctx := context.Background()
	var caps homeCaps
	if err := h.call(ctx, "nina_home_wire", map[string]any{"map": "{}"}, &caps); err != nil {
		t.Fatal(err)
	}
	var hw registry.HomeWiring
	h.wire(caps, &hw)
	if hw.Device == nil || hw.Music == nil || hw.Agenda == nil || hw.Reader == nil || len(hw.Hosts) != 1 || hw.Watch == nil || hw.Observed == nil {
		t.Fatalf("wired: %+v", hw)
	}
	if !hw.Device.Do("light", "bedroom", "on", 1) || hw.Device.Do("light", "bedroom", "off", nil) {
		t.Error("the device's answers: on true, off (CONTROL) false")
	}
	if err := hw.Music.Play(ctx, "http://jazz"); err != nil {
		t.Error(err)
	}
	if it, err := hw.Agenda.Items(ctx, "todo.shopping"); err != nil || len(it) != 1 || it[0] != "milk" {
		t.Errorf("items %v %v", it, err)
	}
	if ls := hw.Reader.Lists(); len(ls) != 1 || ls[0].Name != "Shopping" {
		t.Errorf("lists %v", ls)
	}
	host := hw.Hosts[0].Host
	if l := host.Tick(map[string]int{"x": 1}); len(l) != 1 || l[0] != "+glow_ready" {
		t.Errorf("tick %v", l)
	}
	if m, ok := host.(core.Moody); !ok || m.MoodNow() != "sleep" || m.MoodKind() != "colour" {
		t.Errorf("moody host: %v", ok)
	}
	host.OnEvent("glow", []string{"warm"}, nil)
	if c, ok := host.(metishome.Concluder); !ok {
		t.Error("a plugin's host is not told what a rule concluded")
	} else {
		c.OnConcluded("glow[O=amber]", []string{"engage(amber,asked)", "ok"}, nil)
		c.OnConcluded("her_off[]", nil, nil)
	}
	calls := strings.Join(got(), "\n")
	for _, w := range []string{`nina_home_do {"kind":"light","op":"on","role":"bedroom","value":1}`, `nina_home_music {"op":"play","url":"http://jazz"}`,
		`nina_home_host {"args":["warm"],"name":"glow","op":"event","package":"glow","payload":null}`,
		`nina_home_host {"effects":["engage(amber,asked)","ok"],"name":"glow[O=amber]","op":"event","package":"glow","payload":null}`,
		`nina_home_host {"effects":[],"name":"her_off[]","op":"event","package":"glow","payload":null}`} {
		if !strings.Contains(calls, w) {
			t.Errorf("not asked %s:\n%s", w, calls)
		}
	}

	// its posts, through her panel's action with its token
	p := &procs{logf: t.Logf, running: map[string]string{"home-assistant": "x"}, tokens: map[string]string{"tok": "home-assistant", "other": "tuya"}, home: h}
	post := func(action string, v map[string]any, tok string) error {
		v["token"] = tok
		b, _ := json.Marshal(v)
		_, err := p.Action(action, string(b))
		return err
	}
	ev := map[string]any{"event": semhome.Event{At: 1, Kind: "feed_down"}}
	if err := post("home_event", ev, "tok"); err == nil {
		t.Error("CONTROL: a reading before her world takes it was taken")
	}
	var applied []string
	var lines []string
	go hw.Watch(ctx, func(e semhome.Event) (semhome.Out, error) {
		applied = append(applied, e.Kind)
		return semhome.Out{}, nil
	},
		func(k, s string) { lines = append(lines, k+"="+s) })
	var pres []core.Presence
	go hw.Presence(ctx, func(x core.Presence) { pres = append(pres, x) })
	for i := 0; i < 200; i++ { // Watch and Presence take hold (her start)
		h.mu.Lock()
		ok := h.apply != nil && h.presence != nil
		h.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := post("home_event", ev, "tok"); err != nil {
		t.Fatal(err)
	}
	if err := post("home_line", map[string]any{"key": "weather.home", "text": "sunny"}, "tok"); err != nil {
		t.Fatal(err)
	}
	if err := post("home_observed", map[string]any{"lines": []string{"Shopping: milk"}}, "tok"); err != nil {
		t.Fatal(err)
	}
	if err := post("home_presence", map[string]any{"presence": core.Presence{Present: true, Distance: 1.2}}, "tok"); err != nil {
		t.Fatal(err)
	}
	if err := post("home_line", map[string]any{"key": "x", "text": "y"}, "other"); err == nil {
		t.Error("CONTROL: another plugin's token was taken for her home's")
	}
	if strings.Join(applied, ",") != "feed_down" || strings.Join(lines, ",") != "weather.home=sunny" || hw.Observed()[0] != "Shopping: milk" || len(pres) != 1 || pres[0].Distance != 1.2 {
		t.Errorf("posted: applied %v lines %v observed %v presence %v", applied, lines, hw.Observed(), pres)
	}

	// her tasks: its own tools, not her own (nina_home_*, nina_plugin_test)
	var tools []string
	p2 := &procs{logf: t.Logf}
	for _, tl := range p2.dial(ctx, "home-assistant", srv.URL) {
		tools = append(tools, tl.Name)
	}
	if strings.Join(tools, ",") != "ha_search" {
		t.Errorf("her tasks got %v", tools)
	}
}

// Her home's process started anew (plugin-lifecycle): its map and the hosts' moods she set given to it again.
// CONTROL: before her first wiring, nothing is sent.
func TestHerHomeIsWiredAgainWhenItsProcessStartsAnew(t *testing.T) {
	srv, got := fakeHome(t)
	h := &remoteHome{name: "home-assistant", url: srv.URL}
	h.rewire(context.Background())
	if len(got()) != 0 {
		t.Fatalf("CONTROL: before her wiring: %v", got())
	}
	path := filepath.Join(t.TempDir(), "home.map.json")
	os.WriteFile(path, []byte(`{"rooms":{}}`), 0o644)
	h.mapPath = path
	(&remoteMoodyHost{remoteHost: remoteHost{h: h, pkg: "glow"}, kind: "colour"}).SetMoods(map[string][]string{"calm": {"warm"}})
	before := len(got())
	h.rewire(context.Background())
	calls := strings.Join(got()[before:], "\n")
	for _, w := range []string{`nina_home_wire {"map":"{\"rooms\":{}}","map_path":"` + path + `"}`, `nina_home_host {"op":"set_moods","package":"glow","tags":{"calm":["warm"]}}`} {
		if !strings.Contains(calls, w) {
			t.Errorf("not given again: %s\n%s", w, calls)
		}
	}
}

// Her home's plugin turned off is off at her start too, like any plugin: not started, no home. CONTROL: on, it is
// started (here a module with no home tools: started, its wiring fails).
func TestHerHomeTurnedOffStaysOffAtHerStart(t *testing.T) {
	readyIn = 60 * time.Second
	t.Cleanup(func() { readyIn = 60 * time.Second })
	dir, _ := fakePlugin(t, t.TempDir(), "ok")
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: echo\nmodule: {wasm: echo.wasm, mcp: true, home: true}\n"), 0o644)
	store := t.TempDir()
	os.WriteFile(filepath.Join(store, "disabled_plugins.json"), []byte(`{"echo": true}`), 0o644)
	c := Config{PluginStore: store, Log: filepath.Join(t.TempDir(), "nina.db")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p, _, found, err := startRemoteHome(ctx, c, []Plugin{{Name: "echo", Path: dir}})
	if p != nil || found || err != nil {
		t.Fatalf("off: started %v, found %v, %v", p != nil, found, err)
	}
	os.WriteFile(filepath.Join(store, "disabled_plugins.json"), []byte(`{}`), 0o644)
	p, _, found, _ = startRemoteHome(ctx, c, []Plugin{{Name: "echo", Path: dir}})
	if p == nil || !found || p.sup("echo") == nil {
		t.Fatalf("CONTROL: on: started %v, found %v", p != nil, found)
	}
	p.StopPlugin("echo")
}
