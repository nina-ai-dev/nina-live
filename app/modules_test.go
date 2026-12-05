package app

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin whose code is a module (module: {wasm: …}) runs in her process under its supervisor: loaded, reached at its
// own host name by her plugin calls, its posts to her panel taken as a process's are (its token: its event on her
// screens, by its name); stopped, it is unloaded. CONTROL: its post with another token is refused, and no event.
func TestAPluginModuleRunsInHerProcess(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte("name: guest\nmodule: {wasm: guest.wasm}\n"), 0o644)
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", filepath.Join(root, "bin", "guest.wasm"), ".")
	cmd.Dir = "../wasmplug/testdata/guest"
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the guest: %v\n%s", err, b)
	}
	var mu sync.Mutex
	var events []map[string]any
	lg := &logs{}
	p := &procs{logf: lg.logf, data: t.TempDir(), tool: func(t tasks.Tool) tasks.Tool { return t },
		event: func(kind string, d map[string]any) {
			if kind == "plugin" {
				mu.Lock()
				events = append(events, d)
				mu.Unlock()
			}
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "guest", Path: root}})
	for i := 0; i < 100; i++ {
		if st := p.Status(); len(st) == 1 && st[0].State == "ready" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	call := func(path, body string) string {
		resp, err := pluginHTTP.Post("http://guest"+moduleHost+path, "text/plain", strings.NewReader(body))
		if err != nil {
			return "error: " + err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if got := call("/echo", "hi"); got != "echo: hi" {
		t.Fatalf("its route: %q; logs %q", got, lg.l)
	}
	if got := call("/tell", "good"); got != "200" {
		t.Errorf("its event: %q", got)
	}
	if got := call("/tell", "bad"); got != "400" {
		t.Errorf("CONTROL: another token: %q", got)
	}
	mu.Lock()
	if len(events) != 1 || events[0]["plugin"] != "guest" || events[0]["event"] != "hello" || events[0]["from"] != "guest" {
		t.Errorf("events on her screens: %v", events)
	}
	mu.Unlock()
	if st := p.Status(); len(st) != 1 || st[0].State != "ready" || st[0].Addr != "guest"+moduleHost {
		t.Errorf("its status: %+v", st)
	}
	if err := p.StopPlugin("guest"); err != nil {
		t.Fatal(err)
	}
	if modules.has("guest"+moduleHost) || !strings.HasPrefix(call("/echo", "x"), "error") {
		t.Error("stopped, it still answers")
	}
	_ = http.StatusOK
}
