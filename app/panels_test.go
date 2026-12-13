package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// fakeTasks: a plugin's MCP endpoint with her Tasks panel's tools (nina-google-plugin 0.18.5), its calls recorded.
func fakeTasks(t *testing.T) (*httptest.Server, func() []string) {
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
		text := func(v any) map[string]any {
			b, _ := json.Marshal(v)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/call":
			a, _ := json.Marshal(q.Params.Args)
			mu.Lock()
			got = append(got, q.Params.Name+" "+string(a))
			mu.Unlock()
			list, _ := q.Params.Args["list"].(string)
			if list == "" {
				list = "l-mine"
			}
			switch q.Params.Name {
			case "nina_tasks_read":
				items := []map[string]any{}
				if list == "l-mine" {
					items = append(items, map[string]any{"id": "t1", "title": "Water the invented ferns", "due": "2026-12-14", "done": false})
				}
				res = text(map[string]any{"list": list, "lists": []map[string]string{{"id": "l-mine", "title": "My Tasks"}, {"id": "l-shop", "title": "Invented shop"}}, "items": items})
			case "nina_task_add", "nina_task_done":
				res = text(map[string]any{"ok": true})
				if q.Params.Args["id"] == "t9" {
					res = map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "no open task with that id on that list"}}}
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

// Her Tasks panel (docs/design/google-panels.md): the plugin that provides the agenda is asked by its own tools for
// her host; its lists and a list's open tasks are her event tasks; a typed task added and a tick, each followed by the
// list read again. CONTROLS: a plugin that provides no agenda is not asked; a tick the plugin refuses is said, the list
// not read as if done; with no provider running, that is said and nothing asked.
func TestHerTasksPanelsActions(t *testing.T) {
	srv, calls := fakeTasks(t)
	p := &procs{logf: t.Logf, sups: map[string]*plugSup{}, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://"), "tuya": "127.0.0.1:1"}}
	for _, name := range []string{"google-services", "tuya"} {
		s := &plugSup{name: name, state: "ready", gen: 1}
		if name == "google-services" {
			s.proc.Provides.Agenda = &AgendaProvides{}
		}
		s.pp.Store(p)
		p.sups[name] = s
	}
	var events []string
	p.event = func(kind string, data map[string]any) {
		b, _ := json.Marshal(data)
		events = append(events, kind+" "+string(b))
	}
	for _, c := range [][2]string{{"tasks_read", `{}`}, {"task_add", `{"list":"l-mine","title":" Buy invented bulbs "}`},
		{"task_done", `{"list":"l-mine","id":"t1"}`}, {"tasks_read", `{"list":"l-shop"}`}} {
		if ok, err := p.Action(c[0], c[1]); !ok || err != nil {
			t.Fatal(c, ok, err)
		}
	}
	want := `nina_tasks_read {"list":""}|nina_task_add {"due":"","list":"l-mine","title":"Buy invented bulbs"}|nina_tasks_read {"list":"l-mine"}|` +
		`nina_task_done {"id":"t1","list":"l-mine"}|nina_tasks_read {"list":"l-mine"}|nina_tasks_read {"list":"l-shop"}`
	if got := strings.Join(calls(), "|"); got != want {
		t.Errorf("asked:\n got %s\nwant %s", got, want)
	}
	if len(events) != 4 || events[0] != `tasks {"items":[{"id":"t1","title":"Water the invented ferns","due":"2026-12-14","done":false}],"list":"l-mine","lists":[{"id":"l-mine","title":"My Tasks"},{"id":"l-shop","title":"Invented shop"}]}` ||
		!strings.HasPrefix(events[3], `tasks {"items":[],"list":"l-shop"`) {
		t.Errorf("events: %v", events)
	}
	n := len(calls())
	if ok, err := p.Action("task_done", `{"list":"l-mine","id":"t9"}`); !ok || err != nil || !strings.Contains(events[len(events)-1], `"error":"The task was not ticked`) || len(calls()) != n+1 {
		t.Errorf("CONTROL: a refused tick: %v %v %v", ok, err, events[len(events)-1])
	}
	if ok, err := p.Action("task_add", `{"list":"l-mine","title":"  "}`); !ok || err == nil {
		t.Errorf("CONTROL: a task without a title: %v %v", ok, err)
	}
	p.sups["google-services"].state = "stopped"
	n = len(calls())
	if ok, err := p.Action("tasks_read", `{}`); !ok || err != nil || !strings.Contains(events[len(events)-1], "No plugin keeps your tasks") || len(calls()) != n {
		t.Errorf("CONTROL: no provider running: %v %v %v", ok, err, events[len(events)-1])
	}
}

// Her Keep panel is her memory (the maintainer, 2026-12-13: "the keep … should integrate with the memory, because she
// can query for recall there … add check to validate recall"): a note typed there is a saved note her recall finds; a
// note removed there is forgotten, never recalled again, and the others stay recalled. Its words find notes. CONTROLS:
// an id that is no note, and a note without text, change nothing.
func TestHerKeepIsHerMemory(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1765630000.0
	clock := func() float64 { now++; return now }
	var last map[string]any
	event := func(kind string, data map[string]any) {
		if kind != "notes" {
			t.Errorf("event %s", kind)
		}
		last = data
	}
	do := func(action, arg string) {
		t.Helper()
		if ok, err := notesAction(L, clock, event, action, arg); !ok || err != nil {
			t.Fatal(action, ok, err)
		}
	}
	recalled := func(q, want string) bool {
		eps, err := L.Recall(context.Background(), q, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range eps {
			if strings.Contains(e.Text, want) {
				return true
			}
		}
		return false
	}
	items := func() []map[string]any {
		b, _ := json.Marshal(last["items"])
		var x []map[string]any
		json.Unmarshal(b, &x)
		return x
	}
	do("note_add", `{"text":"The invented boiler's service is in March"}`)
	do("note_add", `{"text":"The invented spare key is under the blue pot"}`)
	if its := items(); len(its) != 2 || its[0]["text"] != "The invented spare key is under the blue pot" {
		t.Fatalf("her notes: %v", its)
	}
	if !recalled("boiler service", "boiler's service is in March") || !recalled("spare key", "under the blue pot") {
		t.Fatal("a note kept in Keep is not recalled")
	}
	do("notes_read", `{"words":"BOILER"}`)
	if its := items(); len(its) != 1 || last["words"] != "BOILER" {
		t.Errorf("found: %v", its)
	}
	boiler := items()[0]["id"].(string)
	if ok, err := notesAction(L, clock, event, "note_remove", `{"id":"999999"}`); !ok || err == nil {
		t.Errorf("CONTROL: an id that is no note: %v %v", ok, err)
	}
	if ok, err := notesAction(L, clock, event, "note_add", `{"text":"  "}`); !ok || err == nil {
		t.Errorf("CONTROL: a note without text: %v %v", ok, err)
	}
	do("note_remove", `{"id":"`+boiler+`"}`)
	if its := items(); len(its) != 1 || its[0]["text"] != "The invented spare key is under the blue pot" {
		t.Errorf("after the remove: %v", its)
	}
	if recalled("boiler service", "boiler") {
		t.Error("a note removed from Keep is still recalled")
	}
	if !recalled("spare key", "under the blue pot") {
		t.Error("CONTROL: the other note is no longer recalled")
	}
	if ok, err := notesAction(L, clock, event, "contacts_find", `{}`); ok || err != nil {
		t.Errorf("CONTROL: not one of hers: %v %v", ok, err)
	}
}
