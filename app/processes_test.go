package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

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

// A plugin whose plugin.yaml declares a process (process: exec:) is not started, and says why: Nina runs modules only
// (plugin-unification, 2026-12-09). CONTROL: a module is loaded, with its own data folder (0700).
func TestAProcessPluginIsNotStarted(t *testing.T) {
	readyIn = 60 * time.Second
	t.Cleanup(func() { readyIn = 60 * time.Second })
	data := t.TempDir()
	dir, _ := fakePlugin(t, data, "ok")
	old := t.TempDir()
	os.WriteFile(filepath.Join(old, "plugin.yaml"), []byte("name: old\nprocess:\n  exec: fake\n  mcp: true\n"), 0o644)
	lg := &logs{}
	p := &procs{logf: lg.logf, panel: panelURL(":8770"), data: data, tool: func(tl tasks.Tool) tasks.Tool { return tl }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "old", Path: old}, {Name: "echo", Path: dir}})
	waitState(t, p, "echo", "ready", 1)
	if p.sup("old") != nil || lg.count("no longer runs") != 1 {
		t.Errorf("a process plugin: started %v; logs %q", p.sup("old") != nil, lg.l)
	}
	if st, err := os.Stat(filepath.Join(data, "echo")); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("CONTROL: its data folder: %v %v", st, err)
	}
}

// A plugin asks her a quiet task (plugin_task) with its token: she runs it. CONTROL: the same call with another token
// is refused, and runs nothing.
func TestAPluginAsksHerATask(t *testing.T) {
	var mu sync.Mutex
	var goals []string
	ran := make(chan struct{}, 1)
	p := &procs{logf: t.Logf, tokens: map[string]string{"tok": "fake"}, task: func(ctx context.Context, goal string) (string, error) {
		mu.Lock()
		goals = append(goals, goal)
		mu.Unlock()
		ran <- struct{}{}
		return "hi there", nil
	}}
	if _, err := p.Action("plugin_task", `{"token":"wrong","id":"q1","goal":"say hi"}`); err == nil || !strings.Contains(err.Error(), "not a plugin of hers") {
		t.Errorf("CONTROL: another token: %v", err)
	}
	if _, err := p.Action("plugin_task", `{"token":"tok","id":"q1","goal":"say hi"}`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("her task never ran")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(goals) != 1 || goals[0] != "say hi" {
		t.Errorf("tasks run %q", goals)
	}
}

// A plugin's card calls its plugin through her panel (plugin_call): under its /ui/ only. CONTROLS: a path outside
// /ui/, and a plugin that is not running, are refused.
func TestAPluginsCardCallsItsPlugin(t *testing.T) {
	readyIn = 60 * time.Second
	t.Cleanup(func() { readyIn = 60 * time.Second })
	data := t.TempDir()
	dir, _ := fakePlugin(t, data, "ok")
	var got []string
	var mu sync.Mutex
	p := &procs{logf: t.Logf, panel: panelURL(""), data: data, tool: func(t tasks.Tool) tasks.Tool { return t },
		event: func(kind string, d map[string]any) { mu.Lock(); got = append(got, fmt.Sprint(kind, d)); mu.Unlock() }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "echo", Path: dir}})
	waitState(t, p, "echo", "ready", 1)
	if ok, err := p.Action("plugin_call", `{"plugin":"echo","path":"/ui/sensors/add","body":{"id":"abc"}}`); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for _, bad := range []string{`{"plugin":"echo","path":"/mcp","body":{}}`, `{"plugin":"echo","path":"/ui/../nina/answer"}`, `{"plugin":"other","path":"/ui/x"}`} {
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
