// Package agenda is the agenda package's host (catalog/domains/agenda): it writes Nina's events and
// to-dos through Home Assistant's calendar and todo classes, whatever integration is behind them
// (Google Calendar and Google Tasks: the phone sees them; Local Calendar and Local To-do for tests).
// The rules decide where Nina may write; the host turns an accepted command and its payload (the
// summary, the start, the duration, the due date) into calendar.create_event or todo.add_item, and
// asserts unwritten(T) when Home Assistant refuses it (her rule then gives the outcome failed).
//
// Every write is recorded (stream "agenda", through Save), so an item that comes back from the
// phone is known as Nina's own; each also carries a mark in its description.
package agenda

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mark ends the description of what Nina writes: how she knows her own items when they come back.
const Mark = "(set by Nina)"

// Outcomes are the package's outcome atoms.
var Outcomes = []string{"done", "refused", "failed"}

// Write is one item written (the log's record).
type Write struct {
	Kind    string `json:"kind"` // event | todo | remove | remove_cal
	Target  string `json:"target"`
	Entity  string `json:"entity"`
	Summary string `json:"summary"`
	Start   string `json:"start,omitempty"`
	End     string `json:"end,omitempty"`
	Due     string `json:"due,omitempty"`
	Scope   string `json:"scope,omitempty"` // remove_cal on a repeating event: ScopeOne, ScopeAll (what was done)
	Err     string `json:"err,omitempty"`
}

// Host is the agenda's host.
type Host struct {
	// Entities: a target handle (agenda.llp's type target) → its id in the backend (a Home Assistant
	// entity, a Google calendar or task list)
	Entities map[string]string
	// EntitiesOf, when set, gives them at each write instead (a provider of her agenda found as she runs)
	EntitiesOf func() map[string]string
	// Names: a target handle → its name in Nina's lines
	Names map[string]string
	// Backend keeps the calendars and lists (Home Assistant's integrations: HA; Google's APIs; nil: none,
	// every write fails)
	Backend Backend
	Save    func(Write)
	Now     func() time.Time
	// HandleOf: the target handle a request's word names (its card's intent.yaml; metishome HandleOf), for Check:
	// nil, no check before a write
	HandleOf func(word string) (string, bool)

	mu     sync.Mutex
	failed []string
	left   []string     // why events were left on a calendar: +left_event(theirs,C), +left_event(shared,C), …
	next   []chan Write // who waits for the next write's outcome (Next)
}

// removals: the card's verbs that take an event off a calendar (intent.yaml REMOVE with a calendar slot).
var removals = []string{"REMOVE"}

// Check: a request the host would refuse, said before it is tried (core's Checker): a removal from a calendar whose
// event her backend would leave (the person's own, people invited, a calendar she only reads, none or several by those
// words, a repeating one with no scope), with its refusal in the words the write would have had. "" when it would go,
// when it is no removal from a calendar, or when nothing can say (no backend check, its handle not known, the check
// failing): then it is weighed and tried as before. Her consent's question is never asked of what would be refused
// (nina-controller 2026-12-19, claudia's S5e: on the office's premises the person's own event was held for a yes, then
// refused).
func (h *Host) Check(ctx context.Context, verb string, args map[string]any) string {
	word, summary := str(args["calendar"]), str(args["summary"])
	if !slices.Contains(removals, verb) || len(word) == 0 || len(summary) == 0 || h.HandleOf == nil || h.Backend == nil {
		return ""
	}
	target, ok := h.HandleOf(word)
	ents := h.Entities
	if h.EntitiesOf != nil {
		ents = h.EntitiesOf()
	}
	if !ok || len(ents[target]) == 0 {
		return ""
	}
	day := str(args["due"])
	if len(day) == 0 {
		day = str(args["start"])
	}
	if t, e := time.ParseInLocation("2006-01-02", day[:min(len(day), 10)], time.Local); e == nil {
		day = t.Format("2006-01-02")
	} else {
		day = ""
	}
	scope := str(args["scope"])
	if scope != ScopeOne && scope != ScopeAll {
		scope = ""
	}
	r, can, err := CheckHerEvent(ctx, h.Backend, ents[target], summary, day, scope, Mark)
	if !can || err != nil || len(r.Left) == 0 {
		return ""
	}
	_, text := h.Told(Write{Kind: "remove_cal", Target: target, Entity: ents[target], Summary: summary, Err: "left: " + string(r.Left.Known())})
	return text
}

// Next: the outcome of the next write (her voice's request waits for it, so she says what the calendar or the list
// answered, not done before it answered: nina-controller, 2026-12-13); stop: no longer waited for.
func (h *Host) Next() (<-chan Write, func()) {
	c := make(chan Write, 1)
	h.mu.Lock()
	h.next = append(h.next, c)
	h.mu.Unlock()
	return c, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i, o := range h.next {
			if o == c {
				h.next = append(h.next[:i], h.next[i+1:]...)
				return
			}
		}
	}
}

// NoStart: an event asked for with no day or time said; nothing is put on the calendar (Told: refused, asked when).
const NoStart = "no start said"

// Told: a write's outcome in her words, for the request that asked for it. status "": it went (said: her rules' own
// line, or what was taken off); refused: left on the calendar, and why; failed: it did not reach the calendar or list.
func (h *Host) Told(w Write) (status, text string) {
	where, ok := h.Name(w.Target)
	if !ok {
		where = w.Target
	}
	switch {
	case w.Err == "" && w.Kind == "remove_cal" && w.Scope == ScopeAll:
		return "done", fmt.Sprintf("I took every %q off %s.", w.Summary, where)
	case w.Err == "" && w.Kind == "remove_cal" && w.Scope == ScopeOne:
		return "done", fmt.Sprintf("I took %q off %s, just that one: the others stay.", w.Summary, where)
	case w.Err == "" && w.Kind == "remove_cal":
		return "done", fmt.Sprintf("I took %q off %s.", w.Summary, where)
	case w.Err == "":
		return "", ""
	case w.Err == "left: "+string(LeftTheirs):
		return "refused", fmt.Sprintf("That event on %s is yours, not one I put there: I left it. You remove it yourself.", where)
	case w.Err == "left: "+string(LeftShared):
		return "refused", fmt.Sprintf("That event on %s has people invited: cancelling it is yours. I left it.", where)
	case w.Err == "left: "+string(LeftUnclear):
		return "refused", fmt.Sprintf("I did not find one event by that name on %s: there is none, or there are several. Tell me its day.", where)
	case w.Err == "left: "+string(LeftRepeating):
		return "refused", fmt.Sprintf("That event on %s repeats. Just this one, or all of them?", where)
	case w.Err == "left: "+string(LeftReadonly):
		return "refused", "That calendar is read-only for me, so I can't take it off."
	case w.Err == NoStart:
		return "refused", fmt.Sprintf("I put nothing on %s: no time was said for %q. Ask the person when it is, "+
			"unless they did not ask for a new event at all.", where, w.Summary)
	case strings.HasPrefix(w.Err, `no "`) && strings.HasSuffix(w.Err, `" on it`):
		return "refused", fmt.Sprintf("There is no %s on %s.", strings.TrimSuffix(strings.TrimPrefix(w.Err, "no "), " on it"), where)
	}
	return "failed", fmt.Sprintf("It did not reach %s, so it is not done.", where)
}

// GoogleDefault are the handles on Google's own services (the agenda on Google by the person's choice, no
// agenda: map in her config): her calendar and the person's are the account's primary calendar, the tasks
// Google Tasks' default list, the shopping list a list titled so (made by the person; none: refused).
var GoogleDefault = map[string]string{
	"nina_cal": "primary", "person_cal": "primary", "my_tasks": "@default", "shopping": "Shopping list",
}

var names = map[string]string{"nina_cal": "my calendar", "nina_local": "the local test calendar",
	"person_cal": "your calendar", "my_tasks": "your tasks", "nina_todo": "my local list", "shopping": "the shopping list"}

func (h *Host) Tick(map[string]int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, t := range h.failed {
		out = append(out, "+unwritten("+t+")") // the write that did not reach: her rule gives its outcome, failed
	}
	out = append(out, h.left...)
	h.failed, h.left = nil, nil
	return out
}

func (h *Host) Name(handle string) (string, bool) {
	if n, ok := h.Names[handle]; ok {
		return n, true
	}
	n, ok := names[handle]
	return n, ok
}

// OnEvent takes an accepted write (an event is named after its rule: event[C=nina_cal]).
func (h *Host) OnEvent(name string, args []string, payload map[string]any) {
	rule, _, _ := strings.Cut(name, "[")
	if (rule != "event" && rule != "todo" && rule != "remove" && rule != "remove_cal") || len(args) == 0 {
		return
	}
	target := args[0]
	go h.write(rule, target, payload) // a call may take a while: never inside the beat
}

func (h *Host) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Host) write(kind, target string, p map[string]any) {
	ents := h.Entities
	if h.EntitiesOf != nil {
		ents = h.EntitiesOf()
	}
	w := Write{Kind: kind, Target: target, Entity: ents[target], Summary: str(p["summary"])}
	if w.Summary == "" && kind == "event" {
		w.Summary = "Reminder"
	}
	var err error
	switch {
	case w.Summary == "": // a to-do or a removal of nothing (2026-11-26: "what alarms do I have" had added "Reminder")
		err = fmt.Errorf("no item named")
	case w.Entity == "":
		err = fmt.Errorf("no entity for %s", target)
	case h.Backend == nil:
		err = fmt.Errorf("no calendar or list service")
	case kind == "event":
		var start time.Time
		at := str(p["start"])
		if at == "" {
			at = str(p["due"]) // the voice put the time there (pero, 2026-11-26: the event had gone to the next hour)
		}
		if strings.TrimSpace(at) == "" || dateOnly(at) { // no time said: asked, never made up (Pascal, 2026-12-13:
			w.Err = NoStart // "invite X to my Y event" put a Y event at the next hour, and with a day alone at midnight)
			break
		}
		if start, err = parseTime(at, h.now()); err == nil {
			mins := num(p["minutes"])
			if mins <= 0 {
				mins = 30
			}
			end := start.Add(time.Duration(mins) * time.Minute)
			w.Start, w.End = start.Format("2006-01-02 15:04:05"), end.Format("2006-01-02 15:04:05")
			err = h.do(func(ctx context.Context) error {
				return h.Backend.CreateEvent(ctx, w.Entity, w.Summary, w.Start, w.End, Mark)
			})
		}
	case kind == "todo":
		if d := str(p["due"]); d != "" {
			if t, e := time.ParseInLocation("2006-01-02", d, time.Local); e == nil {
				w.Due = t.Format("2006-01-02")
			}
		}
		err = h.do(func(ctx context.Context) error { return h.Backend.AddItem(ctx, w.Entity, w.Summary, w.Due, Mark) })
	case kind == "remove":
		item := w.Summary
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		items, e := h.Backend.Items(ctx, w.Entity)
		cancel()
		if e != nil && !errors.Is(e, ErrNoItems) {
			err = e
			break
		}
		if e == nil { // the list's own item, by its name as said (else: removed by the name as said)
			if item = Match(items, w.Summary); item == "" {
				err = fmt.Errorf("no %q on it", w.Summary)
				break
			}
		}
		w.Summary = item
		err = h.do(func(ctx context.Context) error { return h.Backend.RemoveItem(ctx, w.Entity, item) })
	case kind == "remove_cal": // one of her own events off a calendar: the backend's to judge by her mark
		er, ok := h.Backend.(EventRemover)
		if !ok {
			err = fmt.Errorf("its calendar service takes no event off")
			break
		}
		day := str(p["due"])
		if day == "" {
			day = str(p["start"])
		}
		if t, e := time.ParseInLocation("2006-01-02", day[:min(len(day), 10)], time.Local); e == nil {
			w.Due = t.Format("2006-01-02")
		}
		scope := str(p["scope"]) // the person's word on a repeating event: one or all, else not said
		if scope != ScopeOne && scope != ScopeAll {
			scope = ""
		}
		var r Removal
		err = h.do(func(ctx context.Context) (e error) {
			r, e = er.RemoveHerEvent(ctx, w.Entity, w.Summary, w.Due, scope, Mark)
			return
		})
		if r.Event != "" {
			w.Summary = r.Event
		}
		if err == nil && r.Left == "" && (r.Scope == ScopeOne || r.Scope == ScopeAll) {
			w.Scope = r.Scope
		}
		if err == nil && r.Left != "" {
			why := string(r.Left.Known())
			w.Err = "left: " + why
			h.mu.Lock()
			h.left = append(h.left, r.Left.Known().Atom(target))
			h.mu.Unlock()
		}
	}
	if err != nil {
		w.Err = err.Error()
		h.mu.Lock()
		h.failed = append(h.failed, target)
		h.mu.Unlock()
	}
	if h.Save != nil {
		h.Save(w)
	}
	h.mu.Lock()
	for _, c := range h.next {
		c <- w // each has room for one: taken off the list as it is given
	}
	h.next = nil
	h.mu.Unlock()
}

// Match is the list's own item for one said ("call the plumber" → "Call the plumber"): the same
// words, case and punctuation aside; else the one item containing them; else "".
func Match(items []string, said string) string {
	key := func(s string) string {
		return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if r == '\'' || r == '"' || r == '.' || r == ',' || r == '!' || r == '?' {
				return -1
			}
			return r
		}, strings.ToLower(s))), " ")
	}
	k := key(said)
	for _, it := range items {
		if key(it) == k {
			return it
		}
	}
	var one string
	for _, it := range items {
		if k != "" && strings.Contains(key(it), k) {
			if one != "" {
				return "" // more than one: not this way
			}
			one = it
		}
	}
	return one
}

func (h *Host) do(f func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return f(ctx)
}

// parseTime reads a local date and time: YYYY-MM-DDTHH:MM, with seconds or a zone, or HH:MM
// (today, or tomorrow when it has passed), or "in N minutes".
// dateOnly: a day with no time of it ("2026-12-14").
func dateOnly(s string) bool {
	_, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(s), time.Local)
	return err == nil
}

func parseTime(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return now.Add(time.Hour).Truncate(time.Hour), nil
	}
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, nil
		}
	}
	if day, hm, ok := strings.Cut(strings.ToLower(s), " "); ok && (day == "today" || day == "tomorrow") { // the voice's "tomorrow 13:00"
		if t, err := time.ParseInLocation("15:04", strings.TrimSpace(hm), time.Local); err == nil {
			d := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
			if day == "tomorrow" {
				d = d.AddDate(0, 0, 1)
			}
			return d, nil
		}
	}
	if t, err := time.ParseInLocation("15:04", s, time.Local); err == nil {
		d := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if d.Before(now) {
			d = d.AddDate(0, 0, 1)
		}
		return d, nil
	}
	if f := strings.Fields(s); len(f) >= 2 && f[0] == "in" {
		if n, err := strconv.ParseFloat(f[1], 64); err == nil {
			return now.Add(time.Duration(n * float64(time.Minute))), nil
		}
	}
	return time.Time{}, fmt.Errorf("a time I can't read: %q", s)
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}
