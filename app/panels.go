package app

// Her Agenda card's panels (docs/design/google-panels.md): Tasks, Google Tasks' shape, over the plugin that provides
// the agenda (its own tools for her host: nina_tasks_read, nina_task_add, nina_task_done); Keep, Keep's shape, over her
// memory: what she was asked to keep is what her recall finds, and a note removed there is forgotten exactly (the
// maintainer, 2026-12-13: "the keep is its proper name for Nina to store notes … if the user is not happy, he can clean
// the keep notes"). Each answers as an event on her screens (tasks, notes), never in her log or her voice. A write is
// the person's own touch on her screen, as their typing in Google's own page would be.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/explain"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// TaskList and TaskItem: her Tasks panel's lists and open tasks (the event tasks).
type TaskList struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type TaskItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Due   string `json:"due"`
	Done  bool   `json:"done"`
}

// tasksProvider: the running plugin that provides the agenda ("": none)
func (p *procs) tasksProvider() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var names []string
	for _, s := range p.sups {
		if s.proc.Provides.Agenda != nil && s.status().State != "stopped" {
			names = append(names, s.name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// panelFailed: what a panel says when its provider failed: her words only, the provider's error kept in her log (the
// user, 2026-12-18: "we don't need API error in the user interface"; Nina Pocket's Calendar showed Google's DNS error).
func (p *procs) panelFailed(said, action string, err error) string {
	if p.logf != nil {
		p.logf("panel %s: %v", action, err)
	}
	return said
}

// tasksAction: her Tasks panel's tasks_read {list}, task_add {list, title, due}, task_done {list, id}; after a write
// the list is read again. The answer: the event tasks {list, lists, items} (error: why not, in her words).
func (p *procs) tasksAction(action, arg string) (bool, error) {
	if action != "tasks_read" && action != "task_add" && action != "task_done" {
		return false, nil
	}
	var a struct {
		List  string `json:"list"`
		Title string `json:"title"`
		Due   string `json:"due"`
		ID    string `json:"id"`
	}
	if strings.TrimSpace(arg) != "" {
		if err := json.Unmarshal([]byte(arg), &a); err != nil {
			return true, fmt.Errorf("%s: JSON {list, title, due, id} (%v)", action, err)
		}
	}
	plugin := p.tasksProvider()
	if plugin == "" {
		p.tasksSay(a.List, "No plugin keeps your tasks here (her Settings: Plugins).")
		return true, nil
	}
	ps := &procSkill{name: plugin, procs: func() *procs { return p }}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch action {
	case "task_add":
		if strings.TrimSpace(a.Title) == "" {
			return true, errors.New("task_add: a title")
		}
		if err := ps.call(ctx, "nina_task_add", map[string]any{"list": a.List, "title": strings.TrimSpace(a.Title), "due": a.Due}, nil); err != nil {
			p.tasksSay(a.List, p.panelFailed("The task did not reach your list.", "task_add", err))
			return true, nil
		}
	case "task_done":
		if strings.TrimSpace(a.ID) == "" {
			return true, errors.New("task_done: an id")
		}
		if err := ps.call(ctx, "nina_task_done", map[string]any{"list": a.List, "id": a.ID}, nil); err != nil {
			p.tasksSay(a.List, p.panelFailed("The task was not ticked.", "task_done", err))
			return true, nil
		}
	}
	var r struct {
		List  string     `json:"list"`
		Lists []TaskList `json:"lists"`
		Items []TaskItem `json:"items"`
	}
	if err := ps.call(ctx, "nina_tasks_read", map[string]any{"list": a.List}, &r); err != nil {
		p.tasksSay(a.List, p.panelFailed("Your tasks could not be read just now.", "tasks_read", err))
		return true, nil
	}
	if r.Lists == nil {
		r.Lists = []TaskList{}
	}
	if r.Items == nil {
		r.Items = []TaskItem{}
	}
	if p.event != nil {
		p.event("tasks", map[string]any{"list": r.List, "lists": r.Lists, "items": r.Items})
	}
	return true, nil
}

func (p *procs) tasksSay(list, why string) {
	if p.event != nil {
		p.event("tasks", map[string]any{"list": list, "lists": []TaskList{}, "items": []TaskItem{}, "error": why})
	}
}

// keepTyped: the source a note typed in her Keep panel is kept with (her memory's: what the person said)
const keepTyped = "the person typed in her Keep: "

// notesAction: her Keep panel's notes_read {words}, note_add {text}, note_remove {id} over her memory's saved notes;
// the answer, the event notes {words, items: [{id, text, at}]} (after a write: all of them again).
func notesAction(l *nlog.Log, now func() float64, event func(string, map[string]any), action, arg string) (bool, error) {
	if action != "notes_read" && action != "note_add" && action != "note_remove" {
		return false, nil
	}
	if l == nil {
		return true, errors.New(action + ": no memory here")
	}
	var a struct {
		Words string `json:"words"`
		Text  string `json:"text"`
		ID    string `json:"id"`
	}
	if strings.TrimSpace(arg) != "" {
		if err := json.Unmarshal([]byte(arg), &a); err != nil {
			return true, fmt.Errorf("%s: JSON {words}, {text} or {id} (%v)", action, err)
		}
	}
	switch action {
	case "note_add":
		text := strings.TrimSpace(a.Text)
		if text == "" {
			return true, errors.New("note_add: its text")
		}
		if err := l.RememberFact(now(), text, keepTyped+text); err != nil {
			return true, err
		}
		a.Words = ""
	case "note_remove":
		var seq int64
		if _, err := fmt.Sscan(a.ID, &seq); err != nil || seq <= 0 {
			return true, fmt.Errorf("note_remove: a note's id, not %q", a.ID)
		}
		if _, err := l.ForgetFactSeq(seq); err != nil {
			return true, err
		}
		a.Words = ""
	}
	fs, err := l.Facts(a.Words)
	if err != nil {
		return true, err
	}
	items := make([]map[string]any, 0, len(fs))
	for _, f := range fs {
		items = append(items, map[string]any{"id": fmt.Sprint(f.Seq), "text": f.Fact,
			"at": time.Unix(int64(f.At), 0).UTC().Format(time.RFC3339)})
	}
	if event != nil {
		event("notes", map[string]any{"words": a.Words, "items": items})
	}
	return true, nil
}

// CalEvent: one event of her calendar's week on one of its days, as her own Calendar panel draws it (the screens where
// Google's embed shows nothing: a WebView with no Google sign-in, Nina Pocket's): its date; from and to on that day
// (HH:MM; "00:00" for one going on since an earlier day, "24:00" for one going on past it); all day; its words.
type CalEvent struct {
	Date   string `json:"date"` // YYYY-MM-DD, her zone
	Time   string `json:"time,omitempty"`
	End    string `json:"end,omitempty"`
	AllDay bool   `json:"all_day,omitempty"`
	Title  string `json:"title"`
	Where  string `json:"where,omitempty"`
}

// calendarDays: the days her Calendar panel reads when it names none (a week); calendarMost: the most it reads at once
// (a month's six weeks).
const (
	calendarDays = 7
	calendarMost = 42
)

// calendarAction: her Calendar panel's calendar_read: the week from today, read through the plugin that provides the
// agenda (its own tool nina_agenda_events, one call: its Dated events), never by the page from Google. The answer:
// the event calendar {from, days, zone, events} (error: why not, in her words). The controller, 2026-12-18: on
// Nina Pocket Google's embed said "no permission" (the WebView is signed in to nothing).
//
// The panel is the same on every screen (the user, 2026-12-18: "use same code on Pascal and on the Pixel", Google's
// embed's look): it reads the days it shows, calendar_read {from, days} (a week, a month's weeks, a schedule), and its
// + adds an event, calendar_add {title, date, start, end} (her own calendar, local times), the person's own touch as
// task_add is; then the same days are read again.
func (p *procs) calendarAction(action, arg string) (bool, error) {
	if action != "calendar_read" && action != "calendar_add" {
		return false, nil
	}
	var q struct {
		From  string `json:"from"`
		Days  int    `json:"days"`
		Title string `json:"title"`
		Date  string `json:"date"`
		Start string `json:"start"`
		End   string `json:"end"`
	}
	if strings.TrimSpace(arg) != "" {
		if err := json.Unmarshal([]byte(arg), &q); err != nil {
			return true, fmt.Errorf("%s: {from: YYYY-MM-DD, days, title, date, start, end}: %v", action, err)
		}
	}
	days := calendarDays
	if q.Days > 0 {
		days = min(q.Days, calendarMost)
	}
	now := time.Now()
	first := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()) // today, or the day asked for
	if q.From != "" {
		d, err := time.ParseInLocation("2006-01-02", q.From, now.Location())
		if err != nil {
			return true, fmt.Errorf("calendar_read: from %q: YYYY-MM-DD", q.From)
		}
		first = d
	}
	say := func(events []CalEvent, name, why string) {
		if p.event == nil {
			return
		}
		e := map[string]any{"from": first.Format("2006-01-02"), "days": days, "zone": now.Location().String(), "events": events}
		if name != "" {
			e["calendar"] = name
		}
		if why != "" {
			e["error"] = why
		}
		p.event("calendar", e)
	}
	plugin := p.tasksProvider()
	if plugin == "" {
		say([]CalEvent{}, "", "No plugin keeps your calendar here (her Settings: Plugins).")
		return true, nil
	}
	ps := &procSkill{name: plugin, procs: func() *procs { return p }}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if action == "calendar_add" {
		start, end, err := eventTimes(q.Date, q.Start, q.End)
		if strings.TrimSpace(q.Title) == "" {
			err = errors.New("a title")
		}
		if err != nil {
			return true, fmt.Errorf("calendar_add: %v", err)
		}
		if err := ps.call(ctx, "nina_agenda_event", map[string]any{"id": "primary", "summary": strings.TrimSpace(q.Title), "start": start, "end": end}, nil); err != nil {
			say([]CalEvent{}, "", p.panelFailed("The event did not reach your calendar.", "calendar_add", err))
			return true, nil
		}
	}
	var r struct {
		Events []string
		Dated  *[]datedEvent
	}
	if err := ps.call(ctx, "nina_agenda_events", map[string]any{"id": "primary", "from": first.Format("2006-01-02"), "days": days, "n": 50}, &r); err != nil {
		say([]CalEvent{}, "", p.panelFailed("Your calendar could not be read just now.", "calendar_read", err))
		return true, nil
	}
	if r.Dated == nil { // a provider older than its dated events: its words name weekdays, never dates
		say([]CalEvent{}, "", "The plugin that keeps your calendar gives no dates yet: update it (her Settings: Plugins).")
		return true, nil
	}
	say(calendarWeek(*r.Dated, first, days), p.calendarName(ctx, ps), "")
	return true, nil
}

// eventTimes: an event's start and end as its provider takes them ("YYYY-MM-DD HH:MM:SS", local), from a date and two
// clock times (HH:MM); an end at or before the start is refused.
func eventTimes(date, start, end string) (string, string, error) {
	s, err := time.Parse("2006-01-02 15:04", date+" "+start)
	if err != nil {
		return "", "", fmt.Errorf("date %q and start %q: YYYY-MM-DD and HH:MM", date, start)
	}
	e, err := time.Parse("2006-01-02 15:04", date+" "+end)
	if err != nil {
		return "", "", fmt.Errorf("end %q: HH:MM", end)
	}
	if !e.After(s) {
		return "", "", fmt.Errorf("the end %s is not after the start %s", end, start)
	}
	const out = "2006-01-02 15:04:05"
	return s.Format(out), e.Format(out), nil
}

// calendarName: her primary calendar's name as its provider calls it (nina_agenda_names), asked once and kept with the
// provider ("": none told).
func (p *procs) calendarName(ctx context.Context, ps *procSkill) string {
	key := ps.name // by its generation: an upgraded or restarted provider is asked again (its name may have changed)
	p.mu.Lock()
	if s := p.sups[ps.name]; s != nil {
		s.mu.Lock()
		key += "#" + strconv.Itoa(s.gen)
		s.mu.Unlock()
	}
	p.mu.Unlock()
	p.calMu.Lock()
	defer p.calMu.Unlock()
	if n, ok := p.calNames[key]; ok {
		return n
	}
	var r struct{ Calendars []struct{ ID, Name string } }
	if ps.call(ctx, "nina_agenda_names", map[string]any{}, &r) != nil {
		return ""
	}
	name := ""
	for _, c := range r.Calendars {
		if c.ID == "primary" || name == "" {
			name = c.Name
		}
	}
	if p.calNames == nil {
		p.calNames = map[string]string{}
	}
	if name != "" {
		p.calNames[key] = name
	}
	return name
}

// datedEvent: an event as the agenda's provider dates it (nina_agenda_events Dated): start and end in RFC 3339, or, all
// day, dates with the end the day after the last.
type datedEvent struct {
	Start    string `json:"start"`
	End      string `json:"end"`
	AllDay   bool   `json:"all_day"`
	Summary  string `json:"summary"`
	Location string `json:"location"`
}

// calendarWeek: the provider's dated events on the days (n) from first, in first's zone: an event on each day it
// covers, from and to on that day (one going on since an earlier day from 00:00, one going on past it to 24:00; an
// all-day one of three days on each, all day), a day's all-day events first, then by start. An event whose dates do
// not read is left out.
func calendarWeek(evs []datedEvent, first time.Time, n int) []CalEvent {
	loc := first.Location()
	last := first.AddDate(0, 0, n)
	out := []CalEvent{}
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc) }
	for _, e := range evs {
		if e.AllDay {
			s, err1 := time.ParseInLocation("2006-01-02", e.Start, loc)
			t, err2 := time.ParseInLocation("2006-01-02", e.End, loc)
			if err1 != nil {
				continue
			}
			if err2 != nil || !t.After(s) {
				t = s.AddDate(0, 0, 1)
			}
			for d := s; d.Before(t); d = d.AddDate(0, 0, 1) {
				if !d.Before(first) && d.Before(last) {
					out = append(out, CalEvent{Date: d.Format("2006-01-02"), AllDay: true, Title: e.Summary, Where: e.Location})
				}
			}
			continue
		}
		s, err := time.Parse(time.RFC3339, e.Start)
		if err != nil {
			continue
		}
		s = s.In(loc)
		t, err := time.Parse(time.RFC3339, e.End)
		if err != nil || t.Before(s) {
			t = s
		}
		t = t.In(loc)
		for d := day(s); d.Before(t) || d.Equal(day(s)); d = d.AddDate(0, 0, 1) {
			if d.Before(first) || !d.Before(last) {
				continue
			}
			from, to := "00:00", "24:00"
			if d.Equal(day(s)) {
				from = s.Format("15:04")
			}
			if d.Equal(day(t)) {
				to = t.Format("15:04")
			}
			out = append(out, CalEvent{Date: d.Format("2006-01-02"), Time: from, End: to, Title: e.Summary, Where: e.Location})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		if out[i].AllDay != out[j].AllDay { // a day's all-day events first, as Google's week shows them
			return out[i].AllDay
		}
		return out[i].Time < out[j].Time
	})
	return out
}

// surprisesAction: her Surprises page (explain/page.go): surprises_read answers the event surprises_page {entries};
// surprises_seen {ids} closes those the person tapped, then the page again. The same on every screen.
func (p *procs) surprisesAction(action, arg string) (bool, error) {
	if action != "surprises_read" && action != "surprises_seen" {
		return false, nil
	}
	if p.surprises == nil {
		return true, errors.New("no surprises here")
	}
	ws := p.surprises()
	if ws == nil {
		return true, errors.New("no surprises here")
	}
	if action == "surprises_seen" {
		var q struct {
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal([]byte(arg), &q); err != nil {
			return true, fmt.Errorf("surprises_seen: {ids: [...]}: %v", err)
		}
		if err := ws.Seen(q.IDs); err != nil {
			return true, err
		}
	}
	if p.event != nil {
		e := ws.Page(time.Now())
		if e == nil {
			e = []explain.Entry{}
		}
		p.event("surprises_page", map[string]any{"entries": e})
	}
	return true, nil
}
