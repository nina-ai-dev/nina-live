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
	"strings"
	"time"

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
			p.tasksSay(a.List, "The task did not reach your list: "+err.Error())
			return true, nil
		}
	case "task_done":
		if strings.TrimSpace(a.ID) == "" {
			return true, errors.New("task_done: an id")
		}
		if err := ps.call(ctx, "nina_task_done", map[string]any{"list": a.List, "id": a.ID}, nil); err != nil {
			p.tasksSay(a.List, "The task was not ticked: "+err.Error())
			return true, nil
		}
	}
	var r struct {
		List  string     `json:"list"`
		Lists []TaskList `json:"lists"`
		Items []TaskItem `json:"items"`
	}
	if err := ps.call(ctx, "nina_tasks_read", map[string]any{"list": a.List}, &r); err != nil {
		p.tasksSay(a.List, "Your tasks could not be read: "+err.Error())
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

// CalEvent: one event of her calendar's week as her own Calendar panel draws it (the screens where Google's embed
// shows nothing: a WebView with no Google sign-in, Nina Pocket's): its date, its start (HH:MM, "" all day), its words.
type CalEvent struct {
	Date   string `json:"date"` // YYYY-MM-DD, her zone
	Time   string `json:"time,omitempty"`
	AllDay bool   `json:"all_day,omitempty"`
	Title  string `json:"title"`
}

// calendarDays: the week her Calendar panel shows, from today.
const calendarDays = 7

// calendarAction: her Calendar panel's calendar_read: the week from today, read through the plugin that provides the
// agenda (its own tool nina_agenda_events, as her voice's agenda reads it), never by the page from Google. The answer:
// the event calendar {from, days, zone, events} (error: why not, in her words). The controller, 2026-12-18: on
// Nina Pocket Google's embed said "no permission" (the WebView is signed in to nothing).
func (p *procs) calendarAction(action, arg string) (bool, error) {
	if action != "calendar_read" {
		return false, nil
	}
	now := time.Now()
	say := func(events []CalEvent, why string) {
		if p.event == nil {
			return
		}
		e := map[string]any{"from": now.Format("2006-01-02"), "days": calendarDays, "zone": now.Location().String(), "events": events}
		if why != "" {
			e["error"] = why
		}
		p.event("calendar", e)
	}
	plugin := p.tasksProvider()
	if plugin == "" {
		say([]CalEvent{}, "No plugin keeps your calendar here (her Settings: Plugins).")
		return true, nil
	}
	ps := &procSkill{name: plugin, procs: func() *procs { return p }}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	evs, err := calendarWeek(func(days int) ([]string, error) {
		var r struct{ Events []string }
		err := ps.call(ctx, "nina_agenda_events", map[string]any{"id": "primary", "days": days, "n": 50}, &r)
		return r.Events, err
	}, now)
	if err != nil {
		say([]CalEvent{}, "Your calendar could not be read: "+err.Error())
		return true, nil
	}
	say(evs, "")
	return true, nil
}

// calendarWeek: the week's events, each with its date. The provider words an event "Mon 15:04 What (where)" or
// "Mon (all day) What" (nina-google-plugin gmod Events: the weekday, not the date). So the week is read as seven
// windows from now, one day longer each: an event first in the k-day window starts within its k-th 24 hours, which
// hold two dates of two weekdays: its weekday is its date. One in the first window that started before now (going on)
// is on the last date of its weekday up to today. Words the provider did not word so are left out.
func calendarWeek(read func(days int) ([]string, error), now time.Time) ([]CalEvent, error) {
	seen := map[string]int{}
	var out []CalEvent
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for k := 1; k <= calendarDays; k++ {
		evs, err := read(k)
		if err != nil {
			return nil, err
		}
		count := map[string]int{}
		for _, s := range evs {
			count[s]++
			if count[s] <= seen[s] { // in an earlier window: dated there
				continue
			}
			seen[s]++
			wd, at, allDay, title, ok := calendarWords(s)
			if !ok {
				continue
			}
			from := now.Add(time.Duration(k-1) * 24 * time.Hour)
			var date time.Time
			for d := 0; d <= 1; d++ { // the window's two dates
				c := time.Date(from.Year(), from.Month(), from.Day()+d, 0, 0, 0, 0, now.Location())
				if c.Weekday() == wd {
					date = c
				}
			}
			if date.IsZero() { // going on since an earlier day: its weekday's last date up to today
				for d := 1; d < 7; d++ {
					if c := today.AddDate(0, 0, -d); c.Weekday() == wd {
						date = c
						break
					}
				}
			}
			out = append(out, CalEvent{Date: date.Format("2006-01-02"), Time: at, AllDay: allDay, Title: title})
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
	if out == nil {
		out = []CalEvent{}
	}
	return out, nil
}

// calendarWords: an event as the provider words it: its weekday, its start ("" all day), its words.
func calendarWords(s string) (wd time.Weekday, at string, allDay bool, title string, ok bool) {
	day, rest, found := strings.Cut(s, " ")
	if !found {
		return 0, "", false, "", false
	}
	w, known := map[string]time.Weekday{"Sun": time.Sunday, "Mon": time.Monday, "Tue": time.Tuesday, "Wed": time.Wednesday,
		"Thu": time.Thursday, "Fri": time.Friday, "Sat": time.Saturday}[day]
	if !known {
		return 0, "", false, "", false
	}
	if t, ok := strings.CutPrefix(rest, "(all day) "); ok {
		return w, "", true, strings.TrimSpace(t), true
	}
	hm, t, found := strings.Cut(rest, " ")
	if _, err := time.Parse("15:04", hm); !found || err != nil {
		return 0, "", false, "", false
	}
	return w, hm, false, strings.TrimSpace(t), true
}
