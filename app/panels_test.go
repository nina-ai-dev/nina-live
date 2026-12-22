package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-core/explain"
	nlog "github.com/nina-ai-dev/nina-core/log"
)

// undated: fakeTasks answers nina_agenda_events as a provider older than its dated events
var undated bool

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
			case "nina_agenda_events": // its words, and the same dated (nina-google-plugin gmod: Dated); undated: an older one
				at := time.Now().Add(90 * time.Minute)
				ev := map[string]any{"Events": []string{at.Format("Mon 15:04") + " Invented dentist"}}
				if !undated {
					ev["Dated"] = []map[string]any{{"start": at.Format(time.RFC3339), "end": at.Add(time.Hour).Format(time.RFC3339), "all_day": false, "summary": "Invented dentist"}}
				}
				res = text(ev)
			case "nina_agenda_names":
				res = text(map[string]any{"Calendars": []map[string]string{{"ID": "primary", "Name": "Invented Pero"}}})
			case "nina_agenda_event":
				res = text(map[string]any{})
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
	var logged []string
	logf := func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)); t.Logf(f, a...) }
	p := &procs{logf: logf, sups: map[string]*plugSup{}, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://"), "tuya": "127.0.0.1:1"}}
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
	// the provider's own error is not shown on her panel (the user, 2026-12-18: "we don't need API error in the user
	// interface"): her words there, its error in her log
	if last := events[len(events)-1]; strings.Contains(last, "no open task") || !strings.Contains(last, `"error":"The task was not ticked."`) {
		t.Errorf("the provider's error on her panel: %s", last)
	}
	if !strings.Contains(strings.Join(logged, "\n"), "panel task_done: ") || !strings.Contains(strings.Join(logged, "\n"), "no open task") {
		t.Errorf("the provider's error not in her log: %v", logged)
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

// Her own Calendar panel's week (calendar_read) from the provider's dated events, in her zone, Friday 2026-12-18
// 20:00 (Bucharest): an event going on since 18:00 today is today's; an all-day of two days is on both; one late
// Saturday in UTC is Sunday's in her zone; a timed event through midnight is on its second day too, as all day; next
// Friday is past the week. CONTROL: dates that do not read are left out.
func TestHerCalendarWeekFromDatedEvents(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, zone)
	got := calendarWeek([]datedEvent{
		{Start: "2026-12-18T18:00:00+02:00", End: "2026-12-18T21:00:00+02:00", Summary: "Invented rehearsal", Location: "Hall"},
		{Start: "2026-12-19", End: "2026-12-21", AllDay: true, Summary: "Invented fair"},
		{Start: "2026-12-19T22:30:00Z", End: "2026-12-19T23:30:00Z", Summary: "Invented late call"},
		{Start: "2026-12-23T22:00:00+02:00", End: "2026-12-24T02:00:00+02:00", Summary: "Invented night shift"},
		{Start: "2026-12-25T10:00:00+02:00", End: "2026-12-25T11:00:00+02:00", Summary: "Invented next Friday"},
		{Start: "Fri 10:00", Summary: "Invented undated"},
	}, time.Date(2026, 12, 18, 0, 0, 0, 0, zone), 7)
	_ = now
	var lines []string
	for _, e := range got {
		lines = append(lines, fmt.Sprintf("%s %s-%s %v %s @%s", e.Date, e.Time, e.End, e.AllDay, e.Title, e.Where))
	}
	want := []string{
		"2026-12-18 18:00-21:00 false Invented rehearsal @Hall",
		"2026-12-19 - true Invented fair @",
		"2026-12-20 - true Invented fair @",
		"2026-12-20 00:30-01:30 false Invented late call @",
		"2026-12-23 22:00-24:00 false Invented night shift @",
		"2026-12-24 00:00-02:00 false Invented night shift @",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("the week:\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// calendar_read through the provider's own tool, once, answered as the event calendar. CONTROLS: a provider without
// dated events (older) is said to need an update, nothing guessed from weekdays; no provider running says so and asks
// nothing.
func TestHerCalendarPanelReadsThroughTheProvider(t *testing.T) {
	srv, calls := fakeTasks(t)
	p := &procs{logf: t.Logf, sups: map[string]*plugSup{}, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}}
	s := &plugSup{name: "google-services", state: "ready", gen: 1}
	s.proc.Provides.Agenda = &AgendaProvides{}
	s.pp.Store(p)
	p.sups["google-services"] = s
	var events []map[string]any
	p.event = func(kind string, data map[string]any) {
		if kind == "calendar" {
			events = append(events, data)
		}
	}
	if ok, err := p.Action("calendar_read", ""); !ok || err != nil {
		t.Fatal(ok, err)
	}
	today := time.Now().Format("2006-01-02")
	if c := calls(); len(c) != 2 || c[0] != `nina_agenda_events {"days":7,"from":"`+today+`","id":"primary","n":50}` || c[1] != `nina_agenda_names {}` {
		t.Errorf("asked: %v", c)
	}
	if len(events) != 1 || events[0]["error"] != nil || events[0]["days"] != calendarDays {
		t.Fatalf("the event: %v", events)
	}
	at := time.Now().Add(90 * time.Minute) // the fake's dentist: in 90 minutes, worded by its weekday
	if evs, _ := events[0]["events"].([]CalEvent); len(evs) < 1 || len(evs) > 2 || evs[0].Title != "Invented dentist" || evs[0].Time != at.Format("15:04") ||
		evs[0].Date != at.Format("2006-01-02") {
		t.Errorf("the week: %+v", events[0]["events"])
	}
	undated = true
	if ok, err := p.Action("calendar_read", ""); !ok || err != nil || !strings.Contains(fmt.Sprint(events[len(events)-1]["error"]), "gives no dates yet") ||
		len(events[len(events)-1]["events"].([]CalEvent)) != 0 {
		t.Errorf("CONTROL: an older provider: %v %v %v", ok, err, events[len(events)-1])
	}
	undated = false
	s.state = "stopped"
	n := len(calls())
	if ok, err := p.Action("calendar_read", ""); !ok || err != nil || len(calls()) != n ||
		!strings.Contains(events[len(events)-1]["error"].(string), "No plugin keeps your calendar") {
		t.Errorf("CONTROL: no provider: %v %v %v", ok, err, events[len(events)-1])
	}
}

// An event kind the panel does not know never reaches a page (fsttm-live's web plugin draws its own kinds and the
// host's declared ones): her Calendar panel's "calendar" answer was dropped so on an AVD (2026-12-18, the panel stayed
// "…"). So her host declares it, shown. CONTROL: "card" is declared kept with the conversation as well.
func TestHerCalendarAnswerIsADeclaredShownKind(t *testing.T) {
	src, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	decl := regexp.MustCompile(`(?s)d\.DeclareKinds\(map\[string\]dialogue\.Kind\{(.*?)\}\)`).FindSubmatch(src)
	if decl == nil {
		t.Fatal("no DeclareKinds in app.go")
	}
	for _, want := range []string{`"calendar": {Shown: true}`, `"card": {Shown: true, Convo: true}`} {
		if !strings.Contains(string(decl[1]), want) {
			t.Errorf("declared %s; want %s in it", decl[1], want)
		}
	}
}

// Her Calendar panel's +: calendar_add {title, date, start, end} adds the event to her own calendar through the
// provider's nina_agenda_event (local times), then reads the days the panel shows again (a month's here). CONTROLS: an
// end not after its start, and no title, are refused and nothing is asked of the provider.
func TestHerCalendarPanelAddsAnEvent(t *testing.T) {
	srv, calls := fakeTasks(t)
	p := &procs{logf: t.Logf, sups: map[string]*plugSup{}, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}}
	s := &plugSup{name: "google-services", state: "ready", gen: 1}
	s.proc.Provides.Agenda = &AgendaProvides{}
	s.pp.Store(p)
	p.sups["google-services"] = s
	var events []map[string]any
	p.event = func(kind string, data map[string]any) {
		if kind == "calendar" {
			events = append(events, data)
		}
	}
	ok, err := p.Action("calendar_add", `{"title":" Invented tea ","date":"2026-12-22","start":"16:00","end":"17:30","from":"2026-11-29","days":35}`)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	c := calls()
	if len(c) < 2 || c[0] != `nina_agenda_event {"end":"2026-12-22 17:30:00","id":"primary","start":"2026-12-22 16:00:00","summary":"Invented tea"}` ||
		c[1] != `nina_agenda_events {"days":35,"from":"2026-11-29","id":"primary","n":50}` {
		t.Errorf("asked: %v", c)
	}
	if len(events) != 1 || events[0]["from"] != "2026-11-29" || events[0]["days"] != 35 || events[0]["calendar"] != "Invented Pero" {
		t.Errorf("the answer: %v", events)
	}
	// its name asked once per generation: read again after the provider restarts (an upgrade), not before (CONTROL)
	names := func() (n int) {
		for _, c := range calls() {
			if strings.HasPrefix(c, "nina_agenda_names") {
				n++
			}
		}
		return n
	}
	before := names()
	p.Action("calendar_read", `{"from":"2026-11-29","days":35}`)
	if names() != before {
		t.Errorf("CONTROL: the name asked again in the same generation")
	}
	s.mu.Lock()
	s.gen++
	s.mu.Unlock()
	p.Action("calendar_read", `{"from":"2026-11-29","days":35}`)
	if names() != before+1 {
		t.Errorf("the name not asked again after a restart: %d", names()-before)
	}
	n := len(calls())
	for _, bad := range []string{
		`{"title":"Invented tea","date":"2026-12-22","start":"17:00","end":"16:00"}`,
		`{"title":" ","date":"2026-12-22","start":"16:00","end":"17:00"}`,
	} {
		if ok, err := p.Action("calendar_add", bad); !ok || err == nil {
			t.Errorf("CONTROL %s: %v %v", bad, ok, err)
		}
	}
	if len(calls()) != n {
		t.Errorf("CONTROL: the provider was asked: %v", calls()[n:])
	}
}

// Her Surprises page through her panel (the user, 2026-12-19): surprises_read answers surprises_page with the page's
// entries; surprises_seen closes the tapped ones and answers the page again. CONTROL: an untapped one stays.
func TestHerSurprisesPagePanel(t *testing.T) {
	ws := &explain.Workspace{Dir: t.TempDir()}
	now := time.Now()
	a, _ := ws.Drop("world", map[string]any{"key": "the lab light (power)", "why": "commanded off, no reading after 15 s"}, "", now)
	ws.Drop("conversation", map[string]any{"kind": "heard", "heard": "the person says the TV is on", "believed": "the TV is off", "key": "tv"}, "", now.Add(-time.Minute))
	var got []map[string]any
	p := &procs{surprises: func() *explain.Workspace { return ws },
		event: func(kind string, e map[string]any) {
			if kind == "surprises_page" {
				got = append(got, e)
			}
		}}
	if ok, err := p.Action("surprises_read", ""); !ok || err != nil {
		t.Fatalf("surprises_read: %v %v", ok, err)
	}
	if n := len(got[0]["entries"].([]explain.Entry)); n != 2 {
		t.Fatalf("entries: %d", n)
	}
	if ok, err := p.Action("surprises_seen", `{"ids":["`+a+`"]}`); !ok || err != nil {
		t.Fatalf("surprises_seen: %v %v", ok, err)
	}
	e := got[1]["entries"].([]explain.Entry)
	if len(e) != 1 || e[0].Member != "conversation" {
		t.Fatalf("after the tap: %+v", e)
	}
}
