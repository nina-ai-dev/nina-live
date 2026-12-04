package tasks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A run's tools are asked as it starts (plugin-lifecycle step 3): the catalog adds to the runner's own or narrows
// them; a running task keeps the list it began with; RemoveTool takes one of the runner's own away from the next
// runs. CONTROLS: no catalog, the runner's own; removing a tool it has not is false; a catalog set while runs start
// races nothing (-race).
func TestARunsToolsAreAskedAsItStarts(t *testing.T) {
	f := fauxSaying(t, "faux-catalog", "ok")
	tool := func(n string) Tool {
		return Tool{Name: n, Call: func(context.Context, map[string]any) (string, string) { return "done", n }}
	}
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte("faux"), 0o600)
	r, err := New(Config{ModelValue: f.GetModel(), KeyFile: key, System: "test", Tools: []Tool{tool("home_lights"), tool("web_search")}})
	if err != nil {
		t.Fatal(err)
	}
	newTask := func() *Task {
		return &Task{ID: "t", used: map[string]bool{}, pending: map[string]bool{}, named: map[string]bool{}, refusedOn: map[string]bool{}}
	}
	got := func(task *Task) string {
		var n []string
		for _, a := range r.tools(task) {
			n = append(n, a.Name)
		}
		return strings.Join(n, ",")
	}
	if g := got(newTask()); g != "home_lights,web_search" {
		t.Fatalf("CONTROL: no catalog: %s", g)
	}
	var mu sync.Mutex
	plugin := []Tool{tool("google_tasks")}
	r.SetCatalog(func(_ *Task, base []Tool) []Tool {
		mu.Lock()
		defer mu.Unlock()
		return append(base, plugin...)
	})
	first := r.tools(newTask()) // a run that has begun: its list is its own
	if g := got(newTask()); g != "home_lights,web_search,google_tasks" {
		t.Fatalf("with her plugins: %s", g)
	}
	mu.Lock()
	plugin = nil // the plugin turned off
	mu.Unlock()
	if g := got(newTask()); g != "home_lights,web_search" {
		t.Errorf("the next run, the plugin off: %s", g)
	}
	if len(first) != 3 || first[2].Name != "google_tasks" {
		t.Errorf("the running task's list changed: %d", len(first))
	}
	r.SetCatalog(func(_ *Task, base []Tool) []Tool { // a task allowed only reads (Codex's restriction, the same hook)
		var out []Tool
		for _, b := range base {
			if b.Name == "web_search" {
				out = append(out, b)
			}
		}
		return out
	})
	if g := got(newTask()); g != "web_search" {
		t.Errorf("narrowed: %s", g)
	}
	r.SetCatalog(nil)
	if !r.RemoveTool("web_search") || r.RemoveTool("nothing") {
		t.Error("RemoveTool: its own true, CONTROL: one it has not false")
	}
	if g := got(newTask()); g != "home_lights" {
		t.Errorf("removed: %s", g)
	}
	var wg sync.WaitGroup // CONTROL: catalogs and tools changing while runs start
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); r.tools(newTask()) }()
		go func() { defer wg.Done(); r.AddTool(tool("x")); r.SetCatalog(nil); r.RemoveTool("x") }()
	}
	wg.Wait()
}
