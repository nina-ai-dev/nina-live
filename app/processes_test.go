package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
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
		p := &procs{logf: lg.logf, panel: panelURL(":8770"), data: data, tool: func(tl tasks.Tool) { mu.Lock(); got = append(got, tl); mu.Unlock() }}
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
		p := &procs{logf: lg.logf, panel: panelURL(""), data: t.TempDir(), tool: func(tasks.Tool) { ready <- struct{}{} }}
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
