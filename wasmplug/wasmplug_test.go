package wasmplug

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// guest builds testdata/guest as a module (the Go toolchain's wasip1 target).
func guest(t *testing.T) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "guest.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, ".")
	cmd.Dir = "testdata/guest"
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the guest: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type told struct {
	mu sync.Mutex
	l  []string
}

func (t *told) tell(action string, arg []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.l = append(t.l, action+" "+string(arg))
	return nil
}

func tool(t *testing.T, p *Plugin, name, args string) string {
	t.Helper()
	b, err := p.Tool(context.Background(), []byte(name), []byte(args))
	if err != nil {
		return "error: " + err.Error()
	}
	return string(b)
}

// A plugin's module in Nina's process on her contract (ABI.md): its tools and its card answer her calls, and it uses
// her facilities (HTTP out, JSON, its settings kept across loads, telling her, HMAC, AES-GCM, QR codes, her log); its
// ticks come every period. CONTROL: a tool it does not have is its failure, with its reason.
func TestAPluginModuleUsesNinasFacilities(t *testing.T) {
	wasm := guest(t)
	away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		w.Write([]byte("hello from " + r.Header.Get("X-From")))
	}))
	defer away.Close()
	data := t.TempDir()
	var tl told
	var log bytes.Buffer
	var logMu sync.Mutex
	ctx := context.Background()
	p, err := Load(ctx, wasm, Config{Name: "guest", Data: data, Tell: tl.tell, Tick: 10 * time.Millisecond,
		Log: writerFunc(func(b []byte) (int, error) { logMu.Lock(); defer logMu.Unlock(); return log.Write(b) })})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, args, want string }{
		{"echo", `{"text":"a \"quoted\" line é"}`, `a "quoted" line é`},
		{"fetch", `{"url":"` + away.URL + `"}`, "201 hello from the guest"},
		{"save", `{"text":"kept"}`, "saved"},
		{"tell", `{}`, "told"},
		{"hmac", `{}`, "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8"},
		{"aes", `{"text":"secret words"}`, "secret words"},
		{"qr", `{}`, "data:image/png;base64,"},
		{"log", `{}`, ""},
		{"nothing", `{}`, "error: no tool nothing"},
	} {
		if got := tool(t, p, c.name, c.args); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(data, "config")); string(b) != "kept" {
		t.Errorf("its settings: %q", b)
	}
	if st, _ := os.Stat(filepath.Join(data, "config")); st == nil || st.Mode().Perm() != 0o600 {
		t.Errorf("its settings' mode: %v", st)
	}
	if len(tl.l) != 1 || tl.l[0] != `observe {"key":"guest","line":"the guest is here"}` {
		t.Errorf("told her: %q", tl.l)
	}
	logMu.Lock()
	if !strings.Contains(log.String(), "a line from the guest") {
		t.Errorf("her log: %q", log.String())
	}
	logMu.Unlock()
	status, b, err := p.UI(ctx, []byte("POST"), []byte("/ui/state"), []byte("{}"))
	if err != nil || status != 200 || string(b) != `{"got":"POST /ui/state"}` {
		t.Errorf("its card: %d %q %v", status, b, err)
	}
	time.Sleep(200 * time.Millisecond)
	if n, _ := strconv.Atoi(tool(t, p, "ticks", "{}")); n < 5 {
		t.Errorf("ticked %d times in 200 ms", n)
	}
	p.Close(ctx)
	if got := tool(t, p, "echo", `{"text":"x"}`); !strings.HasPrefix(got, "error") {
		t.Errorf("a closed module answered: %q", got)
	}
	// loaded again: its settings are there at its start
	p, err = Load(ctx, wasm, Config{Name: "guest", Data: data, Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(ctx)
	if got := tool(t, p, "saved", "{}"); got != "4" {
		t.Errorf("its settings at its next start: %q bytes", got)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// A call between Nina and a module allocates nothing, on either side (the maintainer, 2026-12-05): her side counted by
// Go, its side by its own runtime (its mallocs before and after). A tool reading its arguments through her JSON, and
// its card. CONTROL: the count sees an allocation (her side: a call that copies its answer).
func TestACallBetweenThemAllocatesNothing(t *testing.T) {
	ctx := context.Background()
	p, err := Load(ctx, guest(t), Config{Name: "guest", Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(ctx)
	name, args := []byte("echo"), []byte(`{"text":"hello"}`)
	method, path, body := []byte("GET"), []byte("/ui/state"), []byte(nil)
	p.Tool(ctx, name, args) // warm
	p.UI(ctx, method, path, body)
	before := tool(t, p, "mallocs", "{}")
	hers := testing.AllocsPerRun(200, func() {
		if b, err := p.Tool(ctx, name, args); err != nil || string(b) != "hello" {
			t.Fatalf("echo: %q %v", b, err)
		}
		if s, _, err := p.UI(ctx, method, path, body); err != nil || s != 200 {
			t.Fatalf("ui: %d %v", s, err)
		}
	})
	after := tool(t, p, "mallocs", "{}")
	if hers != 0 {
		t.Errorf("her side: %v allocations a call", hers)
	}
	if before != after {
		t.Errorf("its side: mallocs %s before, %s after 201 calls", before, after)
	}
	copying := testing.AllocsPerRun(50, func() {
		b, _ := p.Tool(ctx, name, args)
		sink = string(b)
	})
	if copying == 0 {
		t.Error("CONTROL: a copied answer counted no allocation")
	}
}

// Her MCP client reaches its tools through its HTTP face (the tools from plugin.yaml, served by Nina), and her card
// proxy its /ui/… routes. CONTROL: a tool not in its list is an MCP error, and the module is not called.
func TestHerMCPAndCardsReachAModule(t *testing.T) {
	ctx := context.Background()
	p, err := Load(ctx, guest(t), Config{Name: "guest", Tick: -1,
		Tools: []Tool{{Name: "echo", Description: "says it back", Schema: map[string]any{"type": "object"}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(ctx)
	hc := &http.Client{Transport: p}
	rpc := func(method string, params any) map[string]any {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		resp, err := hc.Post("http://guest.plugin.nina/mcp", "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var a map[string]any
		json.NewDecoder(resp.Body).Decode(&a)
		return a
	}
	if a := rpc("tools/list", nil); !strings.Contains(asJSON(a), `"name":"echo"`) {
		t.Errorf("tools/list: %s", asJSON(a))
	}
	if a := rpc("tools/call", map[string]any{"name": "echo", "arguments": map[string]any{"text": "via MCP"}}); !strings.Contains(asJSON(a), `"text":"via MCP"`) {
		t.Errorf("tools/call: %s", asJSON(a))
	}
	if a := rpc("tools/call", map[string]any{"name": "hmac"}); a["error"] == nil {
		t.Errorf("CONTROL: a tool not in its list: %s", asJSON(a))
	}
	resp, err := hc.Post("http://guest.plugin.nina/ui/devices?x=1", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(b) != `{"got":"POST /ui/devices?x=1"}` {
		t.Errorf("its card: %d %q", resp.StatusCode, b)
	}
}

var sink string

func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// Lookup reads a value by path without allocating: members, indexes, counts, strings unquoted (escapes, a surrogate
// pair). CONTROL: a missing member, an index past the end, a buffer too small.
func TestLookupReadsJSONByPath(t *testing.T) {
	doc := []byte(` {"success":true,"t":1733,"result":{"list":[{"code":"va_temperature","value":215},{"code":"battery_state","value":"high"}],
	  "name":"Tab\there 😀","n":null}} `)
	out := make([]byte, 64)
	for path, want := range map[string]string{
		"success": "true", "t": "1733", "result.list.1.code": "battery_state", "result.list.0.value": "215",
		"result.list#": "2", "result#": "3", "result.name": "Tab\there 😀", "result.n": "null",
		"result.list.0": `{"code":"va_temperature","value":215}`,
	} {
		n, err := Lookup(doc, []byte(path), out)
		if err != nil || string(out[:n]) != want {
			t.Errorf("%s: %q %v, want %q", path, out[:n], err, want)
		}
	}
	for _, path := range []string{"result.nope", "result.list.2", "result.list.x", "t.x"} {
		if _, err := Lookup(doc, []byte(path), out); err == nil {
			t.Errorf("CONTROL: %s found", path)
		}
	}
	if _, err := Lookup(doc, []byte("result.list"), out[:8]); err == nil {
		t.Error("CONTROL: a value larger than the buffer")
	}
	path := []byte("result.list.1.value")
	if a := testing.AllocsPerRun(100, func() { Lookup(doc, path, out) }); a != 0 {
		t.Errorf("Lookup allocates: %v", a)
	}
}

// A module without her contract's exports is refused.
func TestAModuleWithoutHerContractIsRefused(t *testing.T) {
	if _, err := Load(context.Background(), []byte("\x00asm\x01\x00\x00\x00"), Config{Name: "empty"}); err == nil || !strings.Contains(err.Error(), "not a Nina plugin module") {
		t.Errorf("an empty module: %v", err)
	}
}

// A channel's module answers Nina's own calls on its routes (her settings' /whatsapp/…, her task's /nina/answer) through
// nina_ui, the path as it is. CONTROLS: a path outside its routes, one climbing out of them, and the same routes on a
// module that has none, are not found; the module is not called.
func TestAChannelModuleAnswersItsRoutes(t *testing.T) {
	ctx := context.Background()
	wasm := guest(t)
	p, err := Load(ctx, wasm, Config{Name: "guest", Tick: -1, Routes: []string{"/whatsapp/", "/nina/answer"}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(ctx)
	bare, err := Load(ctx, wasm, Config{Name: "bare", Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer bare.Close(ctx)
	post := func(m *Plugin, path string) (int, string) {
		resp, err := (&http.Client{Transport: m}).Post("http://guest.plugin.nina"+path, "application/json", strings.NewReader(`{"id":"1"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	for _, path := range []string{"/whatsapp/info", "/whatsapp/link", "/nina/answer"} {
		if s, b := post(p, path); s != 200 || b != `{"got":"POST `+path+`"}` {
			t.Errorf("%s: %d %q", path, s, b)
		}
	}
	for _, path := range []string{"/whatsapp", "/whatsapp/", "/nina/answer/x", "/nina/other", "/whatsapp/../mcp", "/telegram/info"} {
		if s, b := post(p, path); s != 404 {
			t.Errorf("CONTROL: %s reached it: %d %q", path, s, b)
		}
	}
	for _, path := range []string{"/whatsapp/info", "/nina/answer"} {
		if s, b := post(bare, path); s != 404 {
			t.Errorf("CONTROL: %s reached a module without routes: %d %q", path, s, b)
		}
	}
}
