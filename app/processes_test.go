package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// fakePlugin: this test binary, started as a plugin's process (NINA_FAKE_PLUGIN=1), serves one MCP tool and writes
// its environment to its data folder; with NINA_FAKE_PLUGIN=die it stops at once the first time (a crash).
func init() {
	mode := os.Getenv("NINA_FAKE_PLUGIN")
	if mode == "" {
		return
	}
	data := os.Getenv("NINA_PLUGIN_DATA")
	if mode == "die" {
		if _, err := os.Stat(filepath.Join(data, "died")); err != nil {
			os.WriteFile(filepath.Join(data, "died"), nil, 0o600)
			os.Exit(3)
		}
	}
	os.WriteFile(filepath.Join(data, "env"), []byte(os.Getenv("NINA_PLUGIN_NAME")+" "+os.Getenv("NINA_URL")), 0o600)
	http.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/list":
			res = map[string]any{"tools": []any{map[string]any{"name": "fake_hello", "description": "hello",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
		case "tools/call":
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "hello from the plugin"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	})
	http.HandleFunc("/nina/answer", func(w http.ResponseWriter, r *http.Request) {
		var a map[string]string
		json.NewDecoder(r.Body).Decode(&a)
		os.WriteFile(filepath.Join(data, "answer"), []byte(a["id"]+" "+a["text"]+" "+a["error"]), 0o600)
	})
	var shown []string
	http.HandleFunc("/whatsapp/show", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Show []string }
		json.NewDecoder(r.Body).Decode(&a)
		shown = a.Show
	})
	http.HandleFunc("/whatsapp/shown", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"show": shown})
	})
	http.HandleFunc("/whatsapp/info", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"linked": true, "phone": "fake"})
	})
	http.HandleFunc("/ui/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		os.WriteFile(filepath.Join(data, "ui"), []byte(r.URL.Path+" "+string(b)), 0o600)
		w.Write([]byte("{}"))
	})
	if mode == "ask" { // once up: a task for her, with its token (and one with a wrong token first)
		go func() {
			time.Sleep(300 * time.Millisecond)
			for _, tok := range []string{"wrong", os.Getenv("NINA_PLUGIN_TOKEN")} {
				arg, _ := json.Marshal(map[string]string{"token": tok, "id": "q1", "goal": "say hi"})
				body, _ := json.Marshal(map[string]string{"action": "plugin_task", "arg": string(arg)})
				resp, err := http.Post(os.Getenv("NINA_URL")+"/api/do", "application/json", bytes.NewReader(body))
				if err == nil {
					b, _ := io.ReadAll(resp.Body)
					os.WriteFile(filepath.Join(data, "posted-"+tok[:5]), b, 0o600)
					resp.Body.Close()
				}
			}
		}()
	}
	fmt.Println("fake plugin up")
	http.ListenAndServe(os.Getenv("NINA_PLUGIN_LISTEN"), nil)
	os.Exit(0)
}

// fakeInstall: a plugin's install with plugin.yaml (process: exec fake, mcp) and, unless noBin, its binary (this test
// binary) in bin/<os>-<arch>/.
func fakeInstall(t *testing.T, noBin bool) string {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte("name: fake\nprocess:\n  exec: fake\n  mcp: true\n"), 0o644)
	if !noBin {
		dir := filepath.Join(root, "bin", runtime.GOOS+"-"+runtime.GOARCH)
		os.MkdirAll(dir, 0o755)
		exe, _ := os.Executable()
		if err := os.Symlink(exe, filepath.Join(dir, "fake")); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

type logs struct {
	mu sync.Mutex
	l  []string
}

func (l *logs) logf(f string, a ...any) {
	l.mu.Lock()
	l.l = append(l.l, fmt.Sprintf(f, a...))
	l.mu.Unlock()
}
func (l *logs) count(sub string) (n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.l {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return
}

// A plugin that declares a process is started from its install with its own data folder and her panel's address,
// and its MCP tools reach her tasks (a call answers). CONTROL: the same plugin without its binary is not started
// and says why.
func TestAPluginsProcessGivesHerTasksItsTools(t *testing.T) {
	for _, noBin := range []bool{true, false} {
		t.Setenv("NINA_FAKE_PLUGIN", "1")
		root := fakeInstall(t, noBin)
		var mu sync.Mutex
		var got []tasks.Tool
		lg := &logs{}
		data := t.TempDir()
		p := &procs{logf: lg.logf, panel: panelURL(":8770"), data: data, tool: func(tl tasks.Tool) tasks.Tool { mu.Lock(); got = append(got, tl); mu.Unlock(); return tl }}
		ctx, cancel := context.WithCancel(context.Background())
		p.start(ctx, []Plugin{{Name: "fake", Path: root}})
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			n := len(got)
			mu.Unlock()
			if n > 0 || noBin {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if noBin {
			time.Sleep(300 * time.Millisecond)
			if len(got) != 0 || lg.count("not started") != 1 {
				t.Errorf("CONTROL: no binary: tools %d, logs %q", len(got), lg.l)
			}
			cancel()
			continue
		}
		mu.Lock()
		tools := got
		mu.Unlock()
		if len(tools) != 1 || tools[0].Name != "fake_hello" {
			cancel()
			t.Fatalf("tools %+v; logs %q", tools, lg.l)
		}
		if _, text := tools[0].Call(context.Background(), map[string]any{}); !strings.Contains(text, "hello from the plugin") {
			t.Errorf("a call: %q", text)
		}
		env, _ := os.ReadFile(filepath.Join(data, "fake", "env"))
		if string(env) != "fake http://127.0.0.1:8770" {
			t.Errorf("its environment: %q", env)
		}
		if st, err := os.Stat(filepath.Join(data, "fake")); err != nil || st.Mode().Perm() != 0o700 {
			t.Errorf("its data folder: %v %v", st, err)
		}
		cancel()
	}
}

// A plugin's process that stops is started again. CONTROL: one that keeps running is started once.
func TestAStoppedPluginIsStartedAgain(t *testing.T) {
	for _, mode := range []string{"1", "die"} {
		t.Setenv("NINA_FAKE_PLUGIN", mode)
		root := fakeInstall(t, false)
		lg := &logs{}
		ready := make(chan struct{}, 4)
		p := &procs{logf: lg.logf, panel: panelURL(""), data: t.TempDir(), tool: func(t tasks.Tool) tasks.Tool {
			select {
			case ready <- struct{}{}:
			default:
			}
			return t
		}}
		ctx, cancel := context.WithCancel(context.Background())
		p.start(ctx, []Plugin{{Name: "fake", Path: root}})
		select {
		case <-ready:
		case <-time.After(30 * time.Second):
			cancel()
			t.Fatalf("%s: its tools never came; logs %q", mode, lg.l)
		}
		cancel()
		starts := lg.count("plugin fake: started")
		if mode == "die" && (starts != 2 || lg.count("stopped") != 1) {
			t.Errorf("a crash: started %d times; logs %q", starts, lg.l)
		}
		if mode == "1" && starts != 1 {
			t.Errorf("CONTROL: running: started %d times", starts)
		}
	}
}

// A plugin's process asks her a task (a channel's answer) with its token: she runs it and posts the result to the
// plugin. CONTROL: the same call with another token is refused, and runs nothing.
func TestAPluginAsksHerAndGetsHerAnswer(t *testing.T) {
	t.Setenv("NINA_FAKE_PLUGIN", "ask")
	root := fakeInstall(t, false)
	var mu sync.Mutex
	var goals []string
	lg := &logs{}
	p := &procs{logf: lg.logf, data: t.TempDir(), tool: func(t tasks.Tool) tasks.Tool { return t },
		task: func(ctx context.Context, goal string) (string, error) {
			mu.Lock()
			goals = append(goals, goal)
			mu.Unlock()
			return "hi there", nil
		}}
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Action, Arg string }
		json.NewDecoder(r.Body).Decode(&a)
		if ok, err := p.Action(a.Action, a.Arg); !ok || err != nil {
			http.Error(w, fmt.Sprint(ok, err), http.StatusBadRequest)
			return
		}
		w.Write([]byte("{}"))
	}))
	defer panel.Close()
	p.panel = panel.URL
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "fake", Path: root}})
	ans := filepath.Join(p.data, "fake", "answer")
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(ans); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	b, _ := os.ReadFile(ans)
	if string(b) != "q1 hi there " {
		t.Fatalf("its answer: %q; logs %q", b, lg.l)
	}
	refused, _ := os.ReadFile(filepath.Join(p.data, "fake", "posted-wrong"))
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(string(refused), "not a plugin of hers") || len(goals) != 1 || goals[0] != "say hi" {
		t.Errorf("CONTROL: another token: %q; tasks run %q", refused, goals)
	}
}

// Her settings see a channel: whatsapp plugin through its endpoints: its state, and the groups she shows, given again
// once it answers (her settings are read before it is up). CONTROL: before it runs, its state says it is not linked.
func TestHerSettingsReachAPluginsWhatsApp(t *testing.T) {
	t.Setenv("NINA_FAKE_PLUGIN", "1")
	root := fakeInstall(t, false)
	os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte("name: fake\nprocess:\n  exec: fake\n  mcp: true\n  channel: whatsapp\n"), 0o644)
	var w *remoteWhatsApp
	up := make(chan struct{}, 1)
	p := &procs{logf: t.Logf, panel: panelURL(""), data: t.TempDir(), tool: func(t tasks.Tool) tasks.Tool {
		select {
		case up <- struct{}{}:
		default:
		}
		return t
	},
		whatsapp: func(r *remoteWhatsApp) { w = r }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "fake", Path: root}})
	if w == nil {
		t.Fatal("no WhatsApp for her settings")
	}
	w.SetShow([]string{"Office"}) // as her saved settings, before the plugin answers
	if l, _ := w.Info()["linked"].(bool); l {
		t.Error("CONTROL: linked before it runs")
	}
	select {
	case <-up:
	case <-time.After(20 * time.Second):
		t.Fatal("it never answered")
	}
	if l, _ := w.Info()["linked"].(bool); !l {
		t.Errorf("its state: %v", w.Info())
	}
	if got := w.Shown(); len(got) != 1 || got[0] != "Office" {
		t.Errorf("the groups it shows: %v, want [Office]", got)
	}
}

// A plugin's card calls its plugin through her panel (plugin_call): under its /ui/ only. CONTROLS: a path outside
// /ui/, and a plugin that is not running, are refused.
func TestAPluginsCardCallsItsPlugin(t *testing.T) {
	t.Setenv("NINA_FAKE_PLUGIN", "1")
	root := fakeInstall(t, false)
	up := make(chan struct{}, 1)
	p := &procs{logf: t.Logf, panel: panelURL(""), data: t.TempDir(), tool: func(t tasks.Tool) tasks.Tool {
		select {
		case up <- struct{}{}:
		default:
		}
		return t
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "fake", Path: root}})
	select {
	case <-up:
	case <-time.After(20 * time.Second):
		t.Fatal("it never answered")
	}
	if ok, err := p.Action("plugin_call", `{"plugin":"fake","path":"/ui/sensors/add","body":{"id":"abc"}}`); !ok || err != nil {
		t.Fatal(ok, err)
	}
	b, _ := os.ReadFile(filepath.Join(p.data, "fake", "ui"))
	if string(b) != `/ui/sensors/add {"id":"abc"}` {
		t.Errorf("it got %q", b)
	}
	for _, bad := range []string{`{"plugin":"fake","path":"/mcp","body":{}}`, `{"plugin":"fake","path":"/ui/../nina/answer"}`, `{"plugin":"other","path":"/ui/x"}`} {
		if _, err := p.Action("plugin_call", bad); err == nil {
			t.Errorf("CONTROL: %s was taken", bad)
		}
	}
}

// A plugin's event reaches her screens as its own kind and as a plugin event (her panel streams that kind always).
// CONTROL: without its token, nothing reaches them.
func TestAPluginsEventReachesHerScreens(t *testing.T) {
	var got []string
	p := &procs{logf: t.Logf, tokens: map[string]string{"tok": "tuya"},
		event: func(kind string, d map[string]any) {
			got = append(got, fmt.Sprintf("%s %v %v %v", kind, d["plugin"], d["event"], d["n"]))
		}}
	if _, err := p.Action("plugin_event", `{"token":"bad","kind":"tuya_state","data":{"n":1}}`); err == nil || len(got) != 0 {
		t.Fatalf("CONTROL: another token: %v %v", err, got)
	}
	if _, err := p.Action("plugin_event", `{"token":"tok","kind":"tuya_state","data":{"n":1}}`); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "tuya_state <nil> <nil> 1|plugin tuya tuya_state 1" {
		t.Errorf("her screens got %q", got)
	}
}

// A channel's state event redraws her settings (they carry the channel's state); another kind of its, or another
// plugin's *_state, does not (the maintainer's Pixel, 2026-12-09: her settings kept "connected: false").
func TestAChannelsStateRedrawsHerSettings(t *testing.T) {
	// redrawn after the event's call, not in it: the redraw asks the module, which answers one call at a time; a
	// redraw that waits for the event's call to end shows it (in the call, it would wait on itself)
	inCall, redrawn := make(chan struct{}), make(chan bool, 4)
	p := &procs{logf: t.Logf, tokens: map[string]string{"wa": "communication", "tu": "tuya"},
		channels: map[string]string{"communication": "whatsapp"}, event: func(string, map[string]any) {},
		changed: func() { <-inCall; redrawn <- true }}
	for _, a := range []string{`{"token":"wa","kind":"chat_state","data":{}}`, `{"token":"tu","kind":"tuya_state","data":{}}`} {
		if _, err := p.Action("plugin_event", a); err != nil {
			t.Fatalf("CONTROL %s: %v", a, err)
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := p.Action("plugin_event", `{"token":"wa","kind":"whatsapp_state","data":{"connected":true}}`)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the event's call waited on her settings' redraw")
	}
	close(inCall)
	select {
	case <-redrawn:
	case <-time.After(5 * time.Second):
		t.Fatal("whatsapp_state: her settings not redrawn")
	}
	select {
	case <-redrawn:
		t.Error("CONTROL: another kind, or another plugin's *_state, redrew them")
	case <-time.After(100 * time.Millisecond):
	}
}
