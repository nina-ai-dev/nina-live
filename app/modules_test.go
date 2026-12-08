package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin whose code is a module (module: {wasm: …, tools: …}) runs in her process under its supervisor: loaded,
// reached at its own host name by her calls (its card's /ui/…, its tools through the MCP Nina serves for it), its tells
// taken as a process's posts are (its own token added: a line in her world under its name); stopped, it is unloaded.
// CONTROL: a tool not in its plugin.yaml is an MCP error; stopped, it answers nothing.
func TestAPluginModuleRunsInHerProcess(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte(`name: guest
module:
  wasm: guest.wasm
  mcp: true
  tools:
    - {name: echo, description: says it back, input_schema: {type: object}}
    - {name: tell, description: tells her, input_schema: {type: object}}
`), 0o644)
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", filepath.Join(root, "bin", "guest.wasm"), ".")
	cmd.Dir = "../wasmplug/testdata/guest"
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the guest: %v\n%s", err, b)
	}
	var mu sync.Mutex
	var lines []string
	lg := &logs{}
	p := &procs{logf: lg.logf, data: t.TempDir(), tool: func(t tasks.Tool) tasks.Tool { return t },
		observe: func(key, line string) { mu.Lock(); lines = append(lines, key+" "+line); mu.Unlock() }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "guest", Path: root}})
	for i := 0; i < 100; i++ {
		if st := p.Status(); len(st) == 1 && st[0].State == "ready" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	post := func(path, body string) string {
		resp, err := pluginHTTP.Post("http://guest"+moduleHost+path, "application/json", strings.NewReader(body))
		if err != nil {
			return "error: " + err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	call := func(name string, args any) string {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		return post("/mcp", string(b))
	}
	if got := post("/ui/state", "{}"); got != `{"got":"POST /ui/state"}` {
		t.Fatalf("its card: %q; logs %q", got, lg.l)
	}
	if got := call("echo", map[string]any{"text": "hi"}); !strings.Contains(got, `"text":"hi"`) {
		t.Errorf("its tool: %q", got)
	}
	if got := call("tell", map[string]any{}); !strings.Contains(got, `"text":"told"`) {
		t.Errorf("its tell: %q", got)
	}
	mu.Lock()
	if len(lines) != 1 || lines[0] != "plugin:guest the guest is here" {
		t.Errorf("her world: %q", lines)
	}
	mu.Unlock()
	if got := call("hmac", map[string]any{}); !strings.Contains(got, `"error"`) {
		t.Errorf("CONTROL: a tool not in its plugin.yaml: %q", got)
	}
	if st := p.Status(); len(st) != 1 || st[0].State != "ready" || st[0].Addr != "guest"+moduleHost {
		t.Errorf("its status: %+v", st)
	}
	if err := p.StopPlugin("guest"); err != nil {
		t.Fatal(err)
	}
	if modules.has("guest"+moduleHost) || !strings.HasPrefix(post("/ui/state", "{}"), "error") {
		t.Error("CONTROL: stopped, it still answers")
	}
}

// A channel's module (module: {channel: whatsapp}) is her WhatsApp as a process was: her settings reach its
// /whatsapp/… and her task's answer its /nina/answer, both through its nina_ui. CONTROL: a card's plugin_call still
// reaches only its /ui/ (her answer cannot be forged from a card, nor her settings' calls made).
func TestAChannelModuleIsHerWhatsApp(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte("name: chan\nmodule:\n  wasm: guest.wasm\n  channel: whatsapp\n"), 0o644)
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", filepath.Join(root, "bin", "guest.wasm"), ".")
	cmd.Dir = "../wasmplug/testdata/guest"
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the guest: %v\n%s", err, b)
	}
	lg := &logs{}
	var w *remoteWhatsApp
	p := &procs{logf: lg.logf, data: t.TempDir(), tool: func(t tasks.Tool) tasks.Tool { return t },
		whatsapp: func(r *remoteWhatsApp) { w = r },
		task:     func(ctx context.Context, goal string) (string, error) { return "an answer", nil }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "chan", Path: root}})
	for i := 0; i < 600; i++ { // a minute at most (a first compile under -race is slow)
		if st := p.Status(); len(st) == 1 && st[0].State == "ready" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if w == nil {
		t.Fatal("not her WhatsApp")
	}
	if st := p.Status(); len(st) != 1 || st[0].State != "ready" {
		t.Fatalf("not ready: %+v %q", st, lg.l)
	}
	if info := w.Info(); info["got"] != "POST /whatsapp/info" {
		t.Errorf("her settings: %v", info)
	}
	var got map[string]any
	if err := p.post("chan", "/nina/answer", map[string]string{"id": "1", "text": "hi"}, &got); err != nil || got["got"] != "POST /nina/answer" {
		t.Errorf("her answer: %v %v", got, err)
	}
	p.answer("chan", "2", "a goal")
	if lg.count("its answer 2") != 0 {
		t.Error("her task's answer did not reach it")
	}
	for _, bad := range []string{`{"plugin":"chan","path":"/nina/answer","body":{"id":"1","text":"forged"}}`,
		`{"plugin":"chan","path":"/whatsapp/unlink"}`, `{"plugin":"chan","path":"/ui/../nina/answer"}`} {
		if _, err := p.Action("plugin_call", bad); err == nil {
			t.Errorf("CONTROL: a card's %s was taken", bad)
		}
	}
}
