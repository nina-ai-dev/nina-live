package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The user (2026-12-19): "I removed the task by opening task list from agenda, but agenda did not update. should be in
// regression test case." Whatever changes her tasks (here her Tasks panel, opened on the Agenda), every card showing
// them follows at once: the Agenda's line is read again, not at the observer's next poll (five minutes). CONTROL: an
// untouched task stays on it.
func TestATaskRemovedFromTheAgendasListLeavesTheAgenda(t *testing.T) {
	var mu sync.Mutex
	reads := 0
	open := []map[string]any{{"id": "t1", "title": "Water the invented ferns"}, {"id": "t2", "title": "Call the invented plumber"}}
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
		var res any = map[string]any{}
		if q.Method == "initialize" {
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		}
		if q.Method == "tools/call" {
			mu.Lock()
			reads++
			if q.Params.Name == "nina_task_done" {
				for i, it := range open {
					if it["id"] == q.Params.Args["id"] {
						open = append(open[:i:i], open[i+1:]...)
						break
					}
				}
			}
			b, _ := json.Marshal(map[string]any{"list": "l-mine", "lists": []map[string]string{{"id": "l-mine", "title": "My Tasks"}}, "items": open})
			mu.Unlock()
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)

	p := &procs{logf: t.Logf, sups: map[string]*plugSup{}, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}}
	s := &plugSup{name: "google-services", state: "ready", gen: 1}
	s.proc.Provides.Agenda = &AgendaProvides{}
	s.pp.Store(p)
	p.sups["google-services"] = s
	p.event = func(string, map[string]any) {}

	// the Agenda's line, as her observer reads it: through the plugin's own tool, in the observer's context
	ps := &procSkill{name: "google-services", procs: func() *procs { return p }}
	o := &observer{poke: make(chan struct{}, 1), parts: []func(context.Context) []line{func(ctx context.Context) []line {
		var r struct {
			Items []TaskItem `json:"items"`
		}
		if err := ps.call(ctx, "nina_tasks_read", map[string]any{"list": "l-mine"}, &r); err != nil {
			t.Log(err)
			return nil
		}
		titles := make([]string, len(r.Items))
		for i, it := range r.Items {
			titles[i] = it.Title
		}
		return []line{{key: "todo.my_tasks", text: "tasks: " + strings.Join(titles, "; ")}}
	}}}
	p.agendaChanged = o.Poke // as her app wires it (Backends.AgendaChanged)
	lines := make(chan string, 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go o.Run(ctx, func(_, text string) { lines <- text })
	agenda := func(want func(string) bool, what string) string {
		t.Helper()
		for {
			select {
			case l := <-lines:
				if want(l) {
					return l
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("the Agenda's line: %s", what)
			}
		}
	}
	agenda(func(l string) bool { return strings.Contains(l, "Water the invented ferns") }, "never showed the task")

	if ok, err := p.Action("task_done", `{"list":"l-mine","id":"t1"}`); !ok || err != nil { // her Tasks panel, opened on the Agenda
		t.Fatal(ok, err)
	}
	l := agenda(func(l string) bool { return !strings.Contains(l, "Water the invented ferns") }, "still shows the removed task")
	if !strings.Contains(l, "Call the invented plumber") {
		t.Fatalf("CONTROL: the untouched task left too: %q", l)
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return reads }
	time.Sleep(100 * time.Millisecond)
	n := count()
	time.Sleep(300 * time.Millisecond) // the observer's own reads poke nobody: it does not read on and on
	if m := count(); m != n {
		t.Fatalf("the observer read again by itself: %d calls in 300 ms", m-n)
	}
}
