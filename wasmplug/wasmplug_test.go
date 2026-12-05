package wasmplug

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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

func post(t *testing.T, hc *http.Client, path, body string) (int, string) {
	t.Helper()
	resp, err := hc.Post("http://plugin"+path, "text/plain", strings.NewReader(body))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// A plugin's module in Nina's process: its routes answer her requests, its loop runs in her ticks, its HTTP goes
// through her (her own panel in her process, anything else out), its data folder is the one she mounts; closed, it
// answers no more, and loaded again it starts afresh. CONTROL: a module without a plugin's exports is refused.
func TestAPluginModuleRunsInNinasProcess(t *testing.T) {
	wasm := guest(t)
	var told []string
	nina := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		told = append(told, r.URL.Path+" "+string(b))
		w.Write([]byte("hers"))
	})
	away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Write(append([]byte("away got: "), b...))
	}))
	defer away.Close()
	data := t.TempDir()
	ctx := context.Background()
	p, err := Load(ctx, wasm, Config{Name: "guest", Data: data, Nina: nina, Tick: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Transport: p}

	if code, b := post(t, hc, "/echo", "hello"); code != 200 || b != "echo: hello" {
		t.Errorf("echo: %d %q", code, b)
	}
	if code, b := post(t, hc, "/fetch", "http://nina/api/do"); code != 200 || b != "200 hers" || len(told) != 1 || !strings.Contains(told[0], "data /data") {
		t.Errorf("to her panel: %d %q, told %q", code, b, told)
	}
	if code, b := post(t, hc, "/fetch", away.URL); code != 200 || !strings.HasPrefix(b, "200 away got: from the guest") {
		t.Errorf("out: %d %q", code, b)
	}
	if code, _ := post(t, hc, "/save", "kept"); code != 200 {
		t.Errorf("save: %d", code)
	} else if b, _ := os.ReadFile(filepath.Join(data, "saved.txt")); string(b) != "kept" {
		t.Errorf("its data folder: %q", b)
	}
	time.Sleep(300 * time.Millisecond)
	resp, err := hc.Get("http://plugin/ticks")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if n, _ := strconv.Atoi(string(b)); n < 3 {
		t.Errorf("its loop ran %q times in 300 ms of ticks", b)
	}

	p.Close(ctx)
	if _, err := hc.Post("http://plugin/echo", "text/plain", bytes.NewReader(nil)); err == nil {
		t.Error("a closed module answered")
	}
	p, err = Load(ctx, wasm, Config{Name: "guest", Data: data, Nina: nina, Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(ctx)
	hc.Transport = p
	if code, b := post(t, hc, "/echo", "again"); code != 200 || b != "echo: again" {
		t.Errorf("reloaded: %d %q", code, b)
	}

	if _, err := Load(ctx, []byte("\x00asm\x01\x00\x00\x00"), Config{Name: "empty"}); err == nil || !strings.Contains(err.Error(), "not a Nina plugin module") {
		t.Errorf("CONTROL: an empty module: %v", err)
	}
}

// Her plugins share one environment (one runtime, WASI and her functions once): two of the same code side by side,
// each with its own memory and data folder, each one's HTTP to her told as its own; one closed, the other still
// answers, and the module loads again beside it. CONTROL: the closed one answers no more.
func TestHerPluginsShareOneEnvironment(t *testing.T) {
	wasm := guest(t)
	ctx := context.Background()
	h, err := NewHost(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close(ctx)
	var told []string
	nina := func(who string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { told = append(told, who); w.Write([]byte("ok")) })
	}
	da, db := t.TempDir(), t.TempDir()
	a, err := h.Load(ctx, wasm, Config{Name: "a", Data: da, Nina: nina("a"), Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Load(ctx, wasm, Config{Name: "b", Data: db, Nina: nina("b"), Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	ha, hb := &http.Client{Transport: a}, &http.Client{Transport: b}
	post(t, ha, "/save", "of a")
	post(t, hb, "/save", "of b")
	post(t, hb, "/fetch", "http://nina/api/do")
	post(t, ha, "/fetch", "http://nina/api/do")
	ga, _ := os.ReadFile(filepath.Join(da, "saved.txt"))
	gb, _ := os.ReadFile(filepath.Join(db, "saved.txt"))
	if string(ga) != "of a" || string(gb) != "of b" || strings.Join(told, ",") != "b,a" {
		t.Errorf("their folders %q %q; told by %q", ga, gb, told)
	}
	a.Close(ctx)
	if _, err := ha.Post("http://plugin/echo", "text/plain", nil); err == nil {
		t.Error("CONTROL: the closed one answered")
	}
	if code, s := post(t, hb, "/echo", "still"); code != 200 || s != "echo: still" {
		t.Errorf("the other after one closed: %d %q", code, s)
	}
	a, err = h.Load(ctx, wasm, Config{Name: "a", Data: da, Nina: nina("a"), Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(ctx)
	if code, s := post(t, &http.Client{Transport: a}, "/echo", "again"); code != 200 || s != "echo: again" {
		t.Errorf("reloaded beside it: %d %q", code, s)
	}
}
