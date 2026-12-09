package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// fakePlugin builds testdata/fakeplugin into a plugin folder (plugin.yaml, bin/<os>-<arch>/fake, its mode file).
func fakePlugin(t *testing.T, mode string) (dir string, setMode func(string)) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "echo")
	bin := filepath.Join(dir, "bin", runtime.GOOS+"-"+runtime.GOARCH)
	os.MkdirAll(bin, 0o755)
	cmd := exec.Command("go", "build", "-o", filepath.Join(bin, "fake"), "./testdata/fakeplugin")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fake plugin: %v %s", err, out)
	}
	os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: echo\nprocess: {exec: fake, mcp: true}\n"), 0o644)
	setMode = func(m string) { os.WriteFile(filepath.Join(bin, "mode"), []byte(m), 0o644) }
	setMode(mode)
	return dir, setMode
}

func waitState(t *testing.T, p *procs, name, want string, gen int) PluginStatus {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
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

func alive(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }

// A plugin's process under its supervisor (plugin-lifecycle step 1): ready when its MCP answers; a crash starts a new
// generation on the same address with a new token (the old one's posts refused) and her side set up again; restarted,
// stopped and started alone; an upgrade to a version that never becomes ready goes back to the old one, which serves.
// CONTROLS: a stopped plugin has no token and no process and is not started again by itself; StartPlugin on a running
// one is refused; a good upgrade is not rolled back.
func TestAPluginsLifecycleWithoutHer(t *testing.T) {
	readyIn, restartWait = 5*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	dir, setMode := fakePlugin(t, "ok")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &procs{logf: t.Logf, data: t.TempDir(), root: ctx}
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
	if !alive(st.PID) || tok1 == "" || p.who(tok1) != "echo" {
		t.Fatalf("ready: %+v token %q", st, tok1)
	}

	syscall.Kill(st.PID, syscall.SIGKILL) // a crash
	st2 := waitState(t, p, "echo", "ready", st.Generation+1)
	if st2.PID == st.PID || st2.Addr != addr || p.who(tok1) != "" || tokenOf(p, "echo") == tok1 {
		t.Fatalf("after a crash: %+v (was %+v); old token still taken: %v", st2, st, p.who(tok1) != "")
	}
	if readied.Load() < 1 {
		t.Error("her side not set up again after the crash")
	}

	if err := p.RestartPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	st3 := p.sup("echo").status()
	if st3.State != "ready" || st3.Generation <= st2.Generation || st3.PID == st2.PID || alive(st2.PID) {
		t.Fatalf("restarted: %+v (was %+v)", st3, st2)
	}

	if err := p.StopPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // longer than restartWait: it must not come back by itself
	if st4 := p.sup("echo").status(); st4.State != "stopped" || alive(st3.PID) || tokenOf(p, "echo") != "" {
		t.Fatalf("CONTROL: stopped: %+v alive %v token %q", st4, alive(st3.PID), tokenOf(p, "echo"))
	}
	if err := p.StartPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	if err := p.StartPlugin("echo"); err == nil {
		t.Error("CONTROL: a running plugin started again")
	}
	st5 := p.sup("echo").status()

	err = p.UpgradePlugin("echo", "", func() error { setMode("noready"); return nil }, func() error { setMode("ok"); return nil })
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("a broken upgrade: %v", err)
	}
	st6 := p.sup("echo").status()
	if st6.State != "ready" || !alive(st6.PID) || st6.PID == st5.PID || !strings.Contains(st6.Error, "upgrade rolled back") {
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

	// a new version that is a module (Pascal's WhatsApp, 0.2.0 process to 0.4.0 module): its files kept, the process
	// stopped, ErrAtStart (her next start loads it); never exec'd, never rolled back
	st7 := p.sup("echo").status()
	err = p.UpgradePlugin("echo", "", func() error {
		os.WriteFile(filepath.Join(dir, "bin", "echo.wasm"), []byte("\x00asm"), 0o644)
		return os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte("name: echo\nmodule: {wasm: echo.wasm}\n"), 0o644)
	}, func() error { t.Error("a module's version rolled back"); return nil })
	if !errors.Is(err, ErrAtStart) {
		t.Fatalf("a process to a module: %v", err)
	}
	if st8 := p.sup("echo").status(); st8.State != "stopped" || alive(st7.PID) || tokenOf(p, "echo") != "" || !strings.Contains(st8.Error, "restart her") {
		t.Fatalf("after a process to a module: %+v", st8)
	}
}

// Her tasks' tools follow her plugins (plugin-lifecycle step 3): a ready plugin's MCP tools are in the next task's
// list; a tool a task took from a process replaced since is refused, not sent to the new one; the new process's
// tools are listed again; a stopped plugin brings none. CONTROL: the current generation's tool is called.
func TestHerTasksToolsFollowHerPlugins(t *testing.T) {
	readyIn, restartWait = 5*time.Second, 100*time.Millisecond
	t.Cleanup(func() { readyIn, restartWait = 60*time.Second, 5*time.Second })
	dir, _ := fakePlugin(t, "ok")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &procs{logf: t.Logf, data: t.TempDir(), root: ctx}
	proc, bin, _, _ := pluginProcess(dir)
	if _, err := p.launch(ctx, Plugin{Name: "echo", Path: dir}, proc, bin); err != nil {
		t.Fatal(err)
	}
	listed := func(gen int) []tasks.Tool {
		deadline := time.Now().Add(15 * time.Second)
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
	if len(t1) != 1 || t1[0].Name != "echo_hello" {
		t.Fatalf("tools %+v", t1)
	}
	if st, text := t1[0].Call(ctx, map[string]any{}); st == "error" || !strings.Contains(text, "hello from pid") {
		t.Fatalf("CONTROL: the current generation's call: %s %s", st, text)
	}
	if err := p.RestartPlugin("echo"); err != nil {
		t.Fatal(err)
	}
	if st, text := t1[0].Call(ctx, map[string]any{}); st != "error" || !strings.Contains(text, "changed since this task began") {
		t.Errorf("a task's tool from the replaced process: %s %s", st, text)
	}
	t2 := listed(2)
	if st, text := t2[0].Call(ctx, map[string]any{}); st == "error" || !strings.Contains(text, fmt.Sprint(p.sup("echo").status().PID)) {
		t.Errorf("the new process's tool: %s %s", st, text)
	}
	p.StopPlugin("echo")
	if ts := p.Tools(); len(ts) != 0 {
		t.Errorf("a stopped plugin's tools: %v", ts)
	}
}
