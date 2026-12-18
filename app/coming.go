package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/routines"
	"github.com/nina-ai-dev/nina-live/timers"
)

// Her Agenda card is one "what's coming" (the user, choice-cards item A: "put timers and routines on the agenda", and
// the rest of the recommendation): what her calendar holds in the next two days, her open tasks, her timers with their
// time left, and today's runs of her routines that are on, one list by time, assembled here and never by a page. A
// routine turned off is not on it; a timer leaves it when it rings. Nothing coming: her screen says so in one line.

// ComingKey is her Agenda card's one line.
const ComingKey = "coming.nina"

// comingDays: how many days ahead her calendar's events are on it.
const comingDays = 2

// Coming is one thing coming, as her Agenda card shows it.
type Coming struct {
	Kind   string    `json:"kind"` // event, task, timer or routine
	Text   string    `json:"text"`
	At     time.Time `json:"at,omitempty"` // when it starts, rings or is due; zero: an open task with no date
	End    time.Time `json:"end,omitempty"`
	AllDay bool      `json:"all_day,omitempty"`
	Live   bool      `json:"live,omitempty"` // its time left counts down on her screens (a timer)
}

// comingOf: what is coming at NOW, by time (an open task with no date last). Events that have not ended and start
// within comingDays (an all-day one on a day it covers); open tasks; timers that have not rung; the runs of routines
// that are on, today. now's zone is her day's.
func comingOf(evs []datedEvent, tasks []TaskItem, ts []timers.Item, rs []routines.Item, now time.Time) []Coming {
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	ahead, tonight := now.AddDate(0, 0, comingDays), today.AddDate(0, 0, 1)
	var out []Coming
	for _, e := range evs {
		if e.AllDay {
			s, err := time.ParseInLocation("2006-01-02", e.Start, loc)
			if err != nil {
				continue
			}
			end, err := time.ParseInLocation("2006-01-02", e.End, loc)
			if err != nil || !end.After(s) {
				end = s.AddDate(0, 0, 1)
			}
			if end.After(today) && s.Before(ahead) {
				out = append(out, Coming{Kind: "event", Text: e.Summary, At: s, End: end, AllDay: true})
			}
			continue
		}
		s, err := time.Parse(time.RFC3339, e.Start)
		if err != nil {
			continue
		}
		end, err := time.Parse(time.RFC3339, e.End)
		if err != nil || end.Before(s) {
			end = s
		}
		if end.After(now) && s.Before(ahead) {
			out = append(out, Coming{Kind: "event", Text: e.Summary, At: s.In(loc), End: end.In(loc)})
		}
	}
	for _, t := range tasks {
		if t.Done {
			continue
		}
		c := Coming{Kind: "task", Text: t.Title}
		if d, err := time.ParseInLocation("2006-01-02", t.Due, loc); err == nil {
			c.At = d
		} else if d, err := time.Parse(time.RFC3339, t.Due); err == nil { // Google's due: its date at midnight UTC
			c.At = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
		}
		out = append(out, c)
	}
	for _, t := range ts {
		if t.At.After(now) {
			out = append(out, Coming{Kind: "timer", Text: t.Text, At: t.At, Live: len(t.When) == 0})
		}
	}
	for _, r := range rs {
		if r.On && !r.Next.Before(now) && r.Next.Before(tonight) {
			out = append(out, Coming{Kind: "routine", Text: r.Name, At: r.Next})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].At, out[j].At
		if a.IsZero() || b.IsZero() {
			return !a.IsZero() && b.IsZero()
		}
		return a.Before(b)
	})
	return out
}

// comingLine: what is coming as her screens' line ("coming: nothing": her Agenda says so in her words, and a screen
// knows her host keeps it). No time left in it: it changes when what is coming does, not each second (her screens
// count down from the items).
func comingLine(cs []Coming) string {
	if len(cs) == 0 {
		return "coming: nothing"
	}
	parts := make([]string, len(cs))
	for i, c := range cs {
		switch {
		case c.At.IsZero():
			parts[i] = fmt.Sprintf("%s %s", c.Kind, c.Text)
		case c.AllDay:
			parts[i] = fmt.Sprintf("%s %s %s, all day", c.Kind, c.Text, c.At.Format("Mon 2 Jan"))
		default:
			parts[i] = fmt.Sprintf("%s %s %s", c.Kind, c.Text, c.At.Format("Mon 15:04"))
		}
	}
	return "coming: " + strings.Join(parts, "; ")
}

// comingAgenda: her calendar's events and her open tasks, as the plugin that keeps her agenda last gave them. It is
// read at each of her observer's rounds (Backends.AgendaFollow): at her start, every few minutes, and at once whenever
// her agenda may have changed (procs.touched, her agenda's writes).
type comingAgenda struct {
	mu    sync.Mutex
	evs   []datedEvent
	tasks []TaskItem
	read  func(ctx context.Context) ([]datedEvent, []TaskItem, error)
}

func newComingAgenda(read func(ctx context.Context) ([]datedEvent, []TaskItem, error)) *comingAgenda {
	return &comingAgenda{read: read}
}

// refresh reads it again; a read that fails keeps the last.
func (a *comingAgenda) refresh(ctx context.Context) {
	evs, tasks, err := a.read(ctx)
	if err != nil {
		return
	}
	a.mu.Lock()
	a.evs, a.tasks = evs, tasks
	a.mu.Unlock()
}

func (a *comingAgenda) now() ([]datedEvent, []TaskItem) {
	if a == nil {
		return nil, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.evs, a.tasks
}

// watchComing puts her Agenda's line on her screens and keeps it as what is coming changes (at her view's own pace:
// her timers and routines are read from memory; her agenda as comingAgenda last read it).
// now: her clock (a harness's simulated one too: her timers and routines are by it).
func (v *view) watchComing(ctx context.Context, a *comingAgenda, ts func() []timers.Item, rs func() []routines.Item, now func() time.Time) {
	last := "-"
	for {
		evs, tasks := a.now()
		var t []timers.Item
		var r []routines.Item
		if ts != nil {
			t = ts()
		}
		if rs != nil {
			r = rs()
		}
		cs := comingOf(evs, tasks, t, r, now())
		if l := comingLine(cs); l != last {
			if cs == nil {
				cs = []Coming{} // an empty list, never none: her screens show their empty line
			}
			v.mu.Lock()
			v.coming = cs
			v.mu.Unlock()
			v.set(ComingKey, l)
			last = l
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(v.every):
		}
	}
}

// herClock: her clock as a time (core.Config.Now: a harness's simulated one too).
func herClock(k *core.Core) func() time.Time {
	return func() time.Time { n := k.Cfg.Now(); return time.Unix(int64(n), int64((n-float64(int64(n)))*1e9)) }
}

// herComing: her timers' and her routines' items, for her Agenda (nil: she has none).
func herComing(k *core.Core) (ts func() []timers.Item, rs func() []routines.Item) {
	if k.Timers != nil {
		ts = k.Timers.Items
	}
	if k.Routines != nil {
		rs = k.Routines.Items
	}
	return ts, rs
}

// agendaComing reads her calendar's next days (nina_agenda_events, dated) and her default list's open tasks
// (nina_tasks_read) through the plugin that keeps her agenda now.
func agendaComing(procsOf func() *procs, now func() time.Time) func(ctx context.Context) ([]datedEvent, []TaskItem, error) {
	ps := liveSkill(procsOf, func(p Provides) bool { return p.Agenda != nil })
	return func(ctx context.Context) ([]datedEvent, []TaskItem, error) {
		if ps.who() == "" {
			return nil, nil, nil // no plugin keeps her agenda: nothing of it is coming
		}
		// each read on its own: a provider with no tasks (or no dated events) still gives the other
		var e struct{ Dated *[]datedEvent }
		today := now().Format("2006-01-02")
		errE := ps.call(ctx, "nina_agenda_events", map[string]any{"id": "primary", "from": today, "days": 3, "n": 50}, &e)
		var t struct {
			Items []TaskItem `json:"items"`
		}
		errT := ps.call(ctx, "nina_tasks_read", map[string]any{"list": ""}, &t)
		if errE != nil && errT != nil {
			return nil, nil, errE
		}
		var evs []datedEvent
		if e.Dated != nil {
			evs = *e.Dated
		}
		return evs, t.Items, nil
	}
}
