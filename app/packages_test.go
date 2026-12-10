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
)

// A plugin's module: package: in its plugin.yaml is its own rules, its files inside its install, pinned by its
// listing (or her plugin entry). CONTROLS: no pin, a path leaving its install, no package: not a package.
func TestAPluginsPackageIsInItsInstallAndPinned(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "bin", "kitchen.wasm"), []byte("\x00asm"), 0o644)
	write := func(pkg string) Process {
		os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte("name: kitchen\nmodule: {wasm: kitchen.wasm, mcp: true"+pkg+"}\n"), 0o644)
		proc, _, ok, err := pluginProcess(root)
		if !ok || err != nil {
			t.Fatalf("%v %v", ok, err)
		}
		return proc
	}
	pin := strings.Repeat("cd", 32)
	proc := write(", package: {name: kitchen, dir: rules, image: image}")
	p, err := packageOf(Plugin{Name: "kitchen", Path: root, PackageSHA256: pin}, proc)
	if err != nil || p.Name != "kitchen" || p.Dir != filepath.Join(root, "rules") || p.Image != filepath.Join(root, "image") || p.SHA256 != pin {
		t.Errorf("%+v %v", p, err)
	}
	if _, err := packageOf(Plugin{Name: "kitchen", Path: root}, proc); err == nil || !strings.Contains(err.Error(), "package_sha256") {
		t.Errorf("CONTROL: no pin: %v", err)
	}
	for _, bad := range []string{", package: {name: kitchen, dir: ../rules, image: image}", ", package: {name: kitchen, dir: rules, image: /tmp/image}"} {
		if _, err := packageOf(Plugin{Name: "kitchen", Path: root, PackageSHA256: pin}, write(bad)); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Errorf("CONTROL: %s: %v", bad, err)
		}
	}
	if _, err := packageOf(Plugin{Name: "kitchen", Path: root, PackageSHA256: pin}, write("")); err == nil {
		t.Errorf("CONTROL: no package declared")
	}
}

// Its rules' readings are its module's tool, called over its MCP with the verb and the frame; its answer's text is
// what the rules read. CONTROL: before its module runs, an error and nothing asked.
func TestItsReadingsAreItsModulesTool(t *testing.T) {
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
		var res any = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		if q.Method == "tools/call" {
			a, _ := json.Marshal(q.Params.Args)
			mu.Lock()
			got = append(got, q.Params.Name+" "+string(a))
			mu.Unlock()
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": `{"atoms": ["laid_out", "supplies"]}`}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)
	a := &App{procs: &procs{logf: t.Logf}}
	read := a.moduleRead("kitchen")
	ctx := context.Background()
	if _, err := read(ctx, "kitchen_readings", map[string]any{"verb": "COOK"}); err == nil || len(got) != 0 {
		t.Errorf("CONTROL: before its module runs: %v %v", err, got)
	}
	a.procs.running = map[string]string{"kitchen": strings.TrimPrefix(srv.URL, "http://")}
	text, err := read(ctx, "kitchen_readings", map[string]any{"verb": "COOK", "frame": map[string]any{"recipe": "soup"}})
	if err != nil || text != `{"atoms": ["laid_out", "supplies"]}` {
		t.Fatalf("%q %v", text, err)
	}
	if len(got) != 1 || got[0] != `kitchen_readings {"frame":{"recipe":"soup"},"verb":"COOK"}` {
		t.Errorf("asked: %v", got)
	}
}
