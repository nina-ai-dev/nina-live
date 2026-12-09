package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// fakePlugin builds the test module (wasmplug/testdata/guest) into a plugin folder (plugin.yaml, bin/echo.wasm), and
// setMode writes its data file "mode" ("fail": its start fails) in its data folder under data.
func fakePlugin(t *testing.T, data, mode string) (dir string, setMode func(string)) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "echo")
	os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	buildGuest(t, filepath.Join(dir, "bin", "echo.wasm"))
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: echo\nmodule:\n  wasm: echo.wasm\n  mcp: true\n  tools:\n    - {name: hello, description: says hello, input_schema: {type: object}}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  hello: read\n"), 0o600) // its tool for her tasks (adapter.go)
	os.MkdirAll(filepath.Join(data, "echo"), 0o700)
	setMode = func(m string) { os.WriteFile(filepath.Join(data, "echo", "mode"), []byte(m), 0o600) }
	setMode(mode)
	return dir, setMode
}

// buildGuest builds the test module (wasmplug/testdata/guest) to out, once per test binary.
func buildGuest(t *testing.T, out string) {
	t.Helper()
	guestOnce.Do(func() {
		guestFile = filepath.Join(os.TempDir(), fmt.Sprintf("nina-guest-%d.wasm", os.Getpid()))
		cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", guestFile, ".")
		cmd.Dir = "../wasmplug/testdata/guest"
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			guestErr = fmt.Errorf("%v\n%s", err, b)
		}
	})
	if guestErr != nil {
		t.Fatalf("the guest: %v", guestErr)
	}
	b, err := os.ReadFile(guestFile)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(out, b, 0o644)
}

var (
	guestOnce sync.Once
	guestFile string
	guestErr  error
)

func waitState(t *testing.T, p *procs, name, want string, gen int) PluginStatus {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second) // a module's first compile under -race is slow
	for time.Now().Before(deadline) {
		if s := p.sup(name).status(); s.State == want && s.Generation >= gen {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s not %s (generation ≥ %d): %+v", name, want, gen, p.sup(name).status())
	return PluginStatus{}
}

func tokenOf(p *procs, name string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for t, n := range p.tokens {
		if n == name {
			return t
		}
	}
	return ""
}

// A plugin's module under its supervisor (plugin-lifecycle step 1): ready when loaded; a start that fails is tried
// again in a new generation on the same address with a new token (the old one's posts refused) and her side set up
// again; restarted, stopped and started alone; an upgrade to a version that never becomes ready goes back to the old
// one, which serves. CONTROLS: a stopped plugin has no token and is not started again by itself; StartPlugin on a
// running one is refused; a good upgrade is not rolled back.
func TestAPluginsLifecycleWithoutHer(t *testing.T) {
	readyIn, restartWait = 60*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	data := t.TempDir()
	dir, setMode := fakePlugin(t, data, "ok")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &procs{logf: t.Logf, data: data, root: ctx}
	proc, bin, ok, err := pluginProcess(dir)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	addr, err := p.launch(ctx, Plugin{Name: "echo", Path: dir}, proc, bin)
	if err != nil {
		t.Fatal(err)
	}
	var readied atomic.Int32
	s := p.sup("echo")
	s.mu.Lock()
	s.onReady = append(s.onReady, func(context.Context) { readied.Add(1) })
	s.mu.Unlock()
	st := waitState(t, p, "echo", "ready", 1)
	tok1 := tokenOf(p, "echo")
	if tok1 == "" || p.who(tok1) != "echo" || st.Addr != "echo"+moduleHost {
		t.Fatalf("ready: %+v token %q", st, tok1)
	}

	setMode("fail") // its start fails: tried again until it loads
	if err := p.RestartPlugin("echo"); err == nil || !strings.Contains(err.Error(), "asked to fail") {
		t.Fatalf("a failing start: %v", err)
	}
	setMode("ok")
	st2 := waitState(t, p, "echo", "ready", st.Generation+2)
	if st2.Addr != addr || p.who(tok1) != "" || tokenOf(p, "echo") == tok1 {
		t.Fatalf("after a failed start: %+v (was %+v); old token still taken: %v", st2, st, p.who(tok1) != "")
	}
	if readied.Load() < 1 {
		t.Error("her side not set up again after the failed start")
	}

	if err := p.RestartPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	st3 := p.sup("echo").status()
	if st3.State != "ready" || st3.Generation <= st2.Generation {
		t.Fatalf("restarted: %+v (was %+v)", st3, st2)
	}

	if err := p.StopPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // longer than restartWait: it must not come back by itself
	if st4 := p.sup("echo").status(); st4.State != "stopped" || modules.has(addr) || tokenOf(p, "echo") != "" {
		t.Fatalf("CONTROL: stopped: %+v loaded %v token %q", st4, modules.has(addr), tokenOf(p, "echo"))
	}
	if err := p.StartPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	if err := p.StartPlugin("echo"); err == nil {
		t.Error("CONTROL: a running plugin started again")
	}
	st5 := p.sup("echo").status()

	err = p.UpgradePlugin("echo", "", func() error { setMode("fail"); return nil }, func() error { setMode("ok"); return nil })
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("a broken upgrade: %v", err)
	}
	st6 := p.sup("echo").status()
	if st6.State != "ready" || st6.Generation <= st5.Generation || !strings.Contains(st6.Error, "upgrade rolled back") {
		t.Fatalf("after the rollback: %+v", st6)
	}

	if err := p.UpgradePlugin("echo", "", func() error { return nil }, func() error { t.Error("CONTROL: a good upgrade rolled back"); return nil }); err != nil {
		t.Fatal(err)
	}
	if st7 := p.sup("echo").status(); st7.State != "ready" || st7.Generation <= st6.Generation {
		t.Fatalf("a good upgrade: %+v", st7)
	}
	if got := p.Status(); len(got) != 1 || got[0].Name != "echo" {
		t.Errorf("status %+v", got)
	}
}

// Her tasks' tools follow her plugins (plugin-lifecycle step 3): a ready plugin's MCP tools are in the next task's
// list; a tool a task took from a generation replaced since is refused, not sent to the new one; the new
// generation's tools are listed again; a stopped plugin brings none. CONTROL: the current generation's tool is called.
func TestHerTasksToolsFollowHerPlugins(t *testing.T) {
	readyIn, restartWait = 60*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	data := t.TempDir()
	dir, _ := fakePlugin(t, data, "ok")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &procs{logf: t.Logf, data: data, root: ctx}
	proc, bin, _, _ := pluginProcess(dir)
	if _, err := p.launch(ctx, Plugin{Name: "echo", Path: dir}, proc, bin); err != nil {
		t.Fatal(err)
	}
	listed := func(gen int) []tasks.Tool {
		deadline := time.Now().Add(90 * time.Second)
		for time.Now().Before(deadline) {
			s := p.sup("echo")
			s.mu.Lock()
			n := len(s.tools)
			s.mu.Unlock()
			if st := s.status(); n > 0 && st.Generation >= gen && st.State == "ready" {
				if ts := p.Tools(); len(ts) > 0 {
					return ts
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no tools listed (generation %d): %+v", gen, p.sup("echo").status())
		return nil
	}
	t1 := listed(1)
	if len(t1) != 1 || !strings.HasSuffix(t1[0].Name, "hello") {
		t.Fatalf("tools %+v", t1)
	}
	if st, text := t1[0].Call(ctx, map[string]any{}); st == "error" || !strings.Contains(text, "hello from start 1") {
		t.Fatalf("CONTROL: the current generation's call: %s %s", st, text)
	}
	if err := p.RestartPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	if st, text := t1[0].Call(ctx, map[string]any{}); st != "error" || !strings.Contains(text, "changed since this task began") {
		t.Errorf("a task's tool from the replaced generation: %s %s", st, text)
	}
	t2 := listed(2)
	if st, text := t2[0].Call(ctx, map[string]any{}); st == "error" || !strings.Contains(text, "hello from start 2") {
		t.Errorf("the new generation's tool: %s %s", st, text)
	}
	p.StopPlugin("echo")
	if ts := p.Tools(); len(ts) != 0 {
		t.Errorf("a stopped plugin's tools: %v", ts)
	}
}
