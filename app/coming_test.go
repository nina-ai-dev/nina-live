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

	"github.com/nina-ai-dev/nina-core/routines"
	"github.com/nina-ai-dev/nina-core/timers"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// A: her Agenda is one "what's coming", by time: her calendar's next two days, her open tasks, her timers with their
// time left, and today's runs of her routines that are on. CONTROLs: an off routine is not on it; a timer that has
// rung leaves it; an event past, or beyond two days, is not on it; a ticked task is not.
func TestHerAgendaIsWhatsComingByTime(t *testing.T) {
	now := time.Date(2027, 3, 8, 9, 0, 0, 0, time.Local)
	at := func(h, m int) time.Time { return time.Date(2027, 3, 8, h, m, 0, 0, time.Local) }
	rfc := func(t time.Time) string { return t.Format(time.RFC3339) }
	evs := []datedEvent{
		{Start: rfc(at(15, 0)), End: rfc(at(15, 30)), Summary: "Invented dentist"},
		{Start: rfc(at(7, 0)), End: rfc(at(8, 0)), Summary: "Invented breakfast"}, // CONTROL: over
		{Start: rfc(now.AddDate(0, 0, 1).Add(time.Hour)), End: rfc(now.AddDate(0, 0, 1).Add(2 * time.Hour)), Summary: "Invented rehearsal"},
		{Start: rfc(now.AddDate(0, 0, 5)), End: rfc(now.AddDate(0, 0, 5).Add(time.Hour)), Summary: "Invented trip"}, // CONTROL: beyond two days
		{Start: "2027-03-08", End: "2027-03-09", AllDay: true, Summary: "Invented holiday"},
	}
	tasks := []TaskItem{{Title: "Water the invented ferns", Due: "2027-03-09T00:00:00.000Z"}, {Title: "Call the invented plumber"},
		{Title: "Ticked invented chore", Done: true}} // CONTROL: done
	ts := []timers.Item{{Text: "pasta", At: at(9, 20)}, {Text: "rung invented timer", At: at(8, 59)}}                                      // CONTROL: rung
	rs := []routines.Item{{Name: "evening lights", On: true, Next: at(19, 0)}, {Name: "off invented routine", On: false, Next: at(20, 0)}, // CONTROL: off
		{Name: "tomorrow's routine", On: true, Next: now.AddDate(0, 0, 1)}, {Name: "on a change", On: true}} // CONTROLs: not today; no time
	got := comingOf(evs, tasks, ts, rs, now)
	var order []string
	for _, c := range got {
		order = append(order, c.Kind+" "+c.Text)
	}
	want := []string{"event Invented holiday", "timer pasta", "event Invented dentist", "routine evening lights", "task Water the invented ferns",
		"event Invented rehearsal", "task Call the invented plumber"}
	if strings.Join(order, "|") != strings.Join(want, "|") {
		t.Fatalf("what's coming:\n got %v\nwant %v", order, want)
	}
	if !got[1].Live || got[2].Live {
		t.Fatalf("a timer counts down, an event does not: %+v", got[:3])
	}
	if l := comingLine(got); !strings.HasPrefix(l, "coming: event Invented holiday Mon 8 Mar, all day; timer pasta Mon 09:20;") {
		t.Fatalf("her line: %q", l)
	}
	if cs := comingOf(nil, nil, nil, rs[1:2], now); len(cs) != 0 || comingLine(cs) != "coming: nothing" { // nothing coming: her screen's one line says so
		t.Fatalf("CONTROL: only an off routine: %v %q", cs, comingLine(cs))
	}
	// a timer leaves when it rings: a moment later, the same timer is not coming
	if later := comingOf(nil, nil, ts[:1], nil, at(9, 21)); len(later) != 0 {
		t.Fatalf("CONTROL: a rung timer is still coming: %+v", later)
	}
}

// Her Agenda's line goes out with its items, and follows a change of her agenda (her observer's poke: any call into
// her agenda's plugin, procs.touched). CONTROL: before the change, the line had the event.
func TestHerAgendaLineFollowsHerAgenda(t *testing.T) {
	var mu sync.Mutex
	summary := "Invented dentist"
	start := time.Now().Add(time.Hour)
	a := newComingAgenda(func(ctx context.Context) ([]datedEvent, []TaskItem, error) {
		if !isOwnRead(ctx) {
			t.Error("her agenda read outside her observer's own reading (it would poke itself)")
		}
		mu.Lock()
		defer mu.Unlock()
		return []datedEvent{{Start: start.Format(time.RFC3339), End: start.Add(time.Hour).Format(time.RFC3339), Summary: summary}}, nil, nil
	})
	o := &observer{poke: make(chan struct{}, 1)}
	o.Follow(a.refresh)
	sent := make(chan []map[string]any, 32)
	v := newView(func(_ string, d map[string]any) { sent <- d["lines"].([]map[string]any) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go o.Run(ctx, nil)
	go v.watchComing(ctx, a, nil, nil, time.Now)
	shows := func(what string) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case ls := <-sent:
				for _, l := range ls {
					cs, _ := l["items"].([]Coming)
					if l["key"] == ComingKey && len(cs) == 1 && cs[0].Text == what {
						return
					}
				}
			case <-deadline:
				t.Fatalf("her Agenda never showed %q", what)
			}
		}
	}
	shows("Invented dentist")
	mu.Lock()
	summary = "Invented dentist, moved"
	mu.Unlock()
	o.Poke()
	shows("Invented dentist, moved")
}

// A deployment with no lines of its own (the office harness: no weather, no plugin lines) still follows her agenda:
// her Agenda's what's coming is read at its start and after any change (2026-12-19: Direct returned early, its
// observer with it, and the Agenda showed no event, no task).
func TestHerAgendaIsFollowedWithNoLinesOfItsOwn(t *testing.T) {
	b, err := Direct(Config{}, Backends{Reader: baseReader{}}, registry.Wiring{})
	if err != nil || b.AgendaChanged == nil || b.AgendaFollow == nil || b.Watch == nil {
		t.Fatalf("no following: %v", err)
	}
	read := make(chan struct{}, 8)
	b.AgendaFollow(func(context.Context) { read <- struct{}{} })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go b.Watch(ctx, nil, func(string, string) {})
	for i, why := range []string{"at its start", "after a change"} {
		if i > 0 {
			b.AgendaChanged()
		}
		select {
		case <-read:
		case <-time.After(3 * time.Second):
			t.Fatalf("her agenda not read %s", why)
		}
	}
}

// Her Agenda reads her calendar's dated events and her open tasks through the plugin that keeps her agenda, each read
// on its own: one with no tasks tool still gives its events (the office harness's desk, before it had them).
func TestHerAgendaReadsEventsAndTasksEachOnItsOwn(t *testing.T) {
	for _, tasksToo := range []bool{true, false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params struct {
					Name string `json:"name"`
				} `json:"params"`
			}
			json.NewDecoder(r.Body).Decode(&q)
			if len(q.ID) == 0 {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			text := func(s string) any { return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}} }
			var res any = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
			switch {
			case q.Params.Name == "nina_agenda_events":
				res = text(`{"Dated":[{"start":"2027-03-09T15:00:00+02:00","end":"2027-03-09T15:30:00+02:00","summary":"Water the plants"}]}`)
			case q.Params.Name == "nina_tasks_read" && tasksToo:
				res = text(`{"items":[{"id":"t1","title":"Send signed contract","due":"2027-03-10"}]}`)
			case q.Params.Name == "nina_tasks_read":
				res = map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "no tool nina_tasks_read"}}}
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
		}))
		p := &procs{logf: t.Logf, sups: map[string]*plugSup{}, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}}
		s := &plugSup{name: "google-services", state: "ready", gen: 1}
		s.proc.Provides.Agenda = &AgendaProvides{}
		s.pp.Store(p)
		p.sups["google-services"] = s
		evs, tasks, err := agendaComing(func() *procs { return p }, time.Now)(context.Background())
		srv.Close()
		if err != nil || len(evs) != 1 || evs[0].Summary != "Water the plants" {
			t.Fatalf("tasks too %v: events %v, %v", tasksToo, evs, err)
		}
		if n := len(tasks); tasksToo && (n != 1 || tasks[0].Title != "Send signed contract") || !tasksToo && n != 0 {
			t.Fatalf("tasks too %v: tasks %v", tasksToo, tasks)
		}
	}
}
