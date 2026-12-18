// Package routines is the routines package's host (catalog/domains/routines): what Nina does by herself
// when its moment comes. A routine is a moment (a time of the world's schedule, or a change one of the world's
// watches saw), a test (what the world believes then) and steps (stored calls to the cards, each decided by its
// own card's rules as if it were asked now, or a wait). The rules keep a run's lifecycle in their slots; the host
// keeps what they cannot: the definitions (as many as the person wants), which routine a run is of, and where the
// run is.
//
// Nothing here knows a home, an office or a tool: a moment is the world's (Schedule, Watches), a test reads a
// belief of the world (Read), and a step is a call to a card by its name (Call), whose outcome is the card's.
//
// Everything is a projection of the log (stream "routines"): the definitions (proposed, armed, disarmed,
// retired) and the runs (started, begin, step, wait, resumed, ended). A restart rebuilds both: a run that waited
// goes on waiting (the world kept its wake), one that was between steps goes on with its next, and a step that
// was under way when she stopped is not done twice: it is told as interrupted.
package routines

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

// Outcomes are the package's outcome atoms.
var Outcomes = []string{"done", "refused", "said"}

// Owner is the routines' name in the world's schedule and watches.
const Owner = "routines"

// HandGrace is how long a person's own setting of something outranks a routine's step on it (s).
const HandGrace = 15 * 60

// Schedule is the world's schedule as the host writes it (its own entries).
type Schedule interface {
	Set(e sw.Sched) error
	Cancel(slot string) error
	Entries() []sw.Sched
}

// Watches are the world's watches as the host writes them (its own).
type Watches interface {
	Set(e sw.Watch) error
	Cancel(slot string) error
	Entries() []sw.Watch
}

// When is a routine's moment: a clock time on some days (Cron), a period (Every, s), or a change (Key and the rest).
type When struct {
	At     string  `json:"at,omitempty"`     // as the person said it (HH:MM), for telling
	Days   string  `json:"days,omitempty"`   // … and its days
	Cron   string  `json:"cron,omitempty"`   // the schedule's spec for them
	Every  float64 `json:"every,omitempty"`  // a period (s)
	Once   float64 `json:"once,omitempty"`   // one time only (s): the routine is gone when its run has ended
	Sun    string  `json:"sun,omitempty"`    // sunrise | sunset at her place, each day
	Offset float64 `json:"offset,omitempty"` // … and so long after it (s; before: negative)
	Gap    float64 `json:"gap,omitempty"`    // not again within this long of its last start (s; 0: no gap)
	Key    string  `json:"key,omitempty"`    // a change of this variable of the world
	From   string  `json:"from,omitempty"`
	To     string  `json:"to,omitempty"`
	Thresh string  `json:"thresh,omitempty"` // above | below
	Level  float64 `json:"level,omitempty"`
	Held   float64 `json:"held,omitempty"` // the change must stay this long (s)
}

// Test is one reading that must hold at the moment.
type Test struct {
	Key    string  `json:"key"`
	Is     string  `json:"is,omitempty"`     // the reading
	Thresh string  `json:"thresh,omitempty"` // or a quantity above | below a level
	Level  float64 `json:"level,omitempty"`
}

// Step is a stored call, or a wait (for a time, or for a change within a time).
type Step struct {
	Card   string         `json:"card,omitempty"`
	Args   map[string]any `json:"args,omitempty"`
	Wait   float64        `json:"wait,omitempty"`    // s
	WaitOn string         `json:"wait_on,omitempty"` // a variable of the world
	To     string         `json:"to,omitempty"`
	Within float64        `json:"within,omitempty"` // s: the wait for a change gives up, and the run goes on
}

// Def is a routine.
type Def struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	When  When    `json:"when"`
	If    []Test  `json:"if,omitempty"`
	Steps []Step  `json:"steps"`
	Armed bool    `json:"armed,omitempty"`
	By    string  `json:"by,omitempty"`   // who said yes
	Turn  string  `json:"turn,omitempty"` // … in which turn
	Since float64 `json:"since,omitempty"`
	Last  float64 `json:"last,omitempty"` // when it last started
	Hers  bool    `json:"hers,omitempty"` // her character's own (its day's plan): not the person's to forget
	// Lasting are the steps' deeds that are not taken back at a word ("open a door"), as the agency names them: what
	// the person's yes consents to when the routine is kept. A step whose deed is not here is asked without consent.
	Lasting []string `json:"lasting,omitempty"`
}

// Origin is where a step's call comes from: what the agency is asked with, and what the trace keeps.
type Origin struct {
	Routine string `json:"routine"`
	Name    string `json:"name"`
	Run     string `json:"run"`
	Step    int    `json:"step"`
	By      string `json:"by,omitempty"`
	Turn    string `json:"turn,omitempty"`
	// Consent is the step's lasting deed the person said yes to when the routine was kept ("" for a mild step, or
	// one the yes did not cover).
	Consent string `json:"consent,omitempty"`
}

// Event is one of the host's log events (stream "routines").
type Event struct {
	Kind   string  `json:"kind"` // proposed | armed | disarmed | retired | started | missed | ignored | unmet | begin | step | wait | resumed | ended
	ID     string  `json:"id,omitempty"`
	Def    *Def    `json:"def,omitempty"`
	Run    string  `json:"run,omitempty"`
	N      int     `json:"n,omitempty"`
	Moment string  `json:"moment,omitempty"` // what started it, in words
	Card   string  `json:"card,omitempty"`
	Status string  `json:"status,omitempty"`
	Text   string  `json:"text,omitempty"`
	Why    string  `json:"why,omitempty"`
	By     string  `json:"by,omitempty"`
	Turn   string  `json:"turn,omitempty"`
	At     float64 `json:"at,omitempty"`
}

type run struct {
	id     string // the routine's
	n      int    // the next step
	state  string // starting | running | waiting
	moment string
	held   bool // to re-assert after a restart
	going  bool // … and to go on with, once the rules have it again
}

// Host is the routines' host.
type Host struct {
	Now func() float64
	// Sun gives the next sunrise or sunset at her place after a time (nil, or not ok: she has no place for it).
	Sun  func(after float64, what string) (float64, bool)
	Save func(Event)                                                            // each change, to the log (nil: kept in memory only)
	Read func(key string) (sw.Var, bool)                                        // a variable of the world, as believed now
	Call func(o Origin, card string, args map[string]any) (status, text string) // a step, asked of its card
	Card func(card string) bool                                                 // the card is one she has
	// Touches are the world's variables a call would set, when that can be told (nil: it cannot): a step on
	// something a person set by hand within HandGrace is left alone.
	Touches func(card string, args map[string]any) []string
	// Deed is what a call is to the agency ("open a door") and whether it is lasting (nil, or "": it cannot be told).
	Deed func(card string, args map[string]any) (deed string, lasting bool)

	mu       sync.Mutex
	sched    Schedule
	watches  Watches
	defs     map[string]*Def
	draft    *Def
	runs     map[string]*run
	queue    []moment        // moments waiting for a slot's start
	inflight *moment         // the one the rules have been told of
	lines    []string        // for the next beat
	names    []string        // the runs' names for the rules, r1 on: under way and free
	flags    map[string]bool // sound, unsound, known, unknown: what the last request's words came to
	why      string          // … and why not
}

type moment struct{ id, words string }

// New is the host, its routines and runs rebuilt from the log's events (in order).
func New(now func() float64, save func(Event), past []Event) *Host {
	h := &Host{Now: now, Save: save, defs: map[string]*Def{}, runs: map[string]*run{}, flags: map[string]bool{}}
	begun := map[string]bool{}
	for _, e := range past {
		h.apply(e)
		switch e.Kind {
		case "begin":
			begun[e.Run] = true
		case "step", "ended", "started":
			delete(begun, e.Run)
		}
	}
	for _, name := range h.names {
		r := h.runs[name]
		if r == nil {
			continue
		}
		r.held = true
		if r.state != "waiting" {
			r.going = true
			if begun[name] { // a call was under way when she stopped: never done twice
				h.record(Event{Kind: "step", Run: name, N: r.n, Status: "interrupted", Text: "she was restarted during this step"})
			}
			r.state = "waiting"
		}
	}
	return h
}

func (h *Host) grow() { h.names = append(h.names, "r"+strconv.Itoa(len(h.names)+1)) }

// Members: the runs there are, under way, one free for a moment that comes (one a beat) and one for each request of
// the coming beat, for the rules' open type (dagent.Peopled).
func (h *Host) Members(coming int) [][2]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.names) < len(h.runs)+1+coming {
		h.grow()
	}
	out := make([][2]string, len(h.names))
	for i, name := range h.names {
		out[i] = [2]string{"run", name}
	}
	return out
}

// apply folds one log event into the host's state.
func (h *Host) apply(e Event) {
	switch e.Kind {
	case "proposed":
		if e.Def != nil {
			d := *e.Def
			h.draft = &d
		}
	case "armed":
		if e.Def != nil {
			d := *e.Def
			d.Armed, d.By, d.Turn, d.Since = true, e.By, e.Turn, e.At
			if old := h.defs[d.ID]; old != nil {
				d.Last = old.Last
			}
			h.defs[d.ID] = &d
			if h.draft != nil && h.draft.ID == d.ID {
				h.draft = nil
			}
		} else if d := h.defs[e.ID]; d != nil {
			d.Armed, d.By, d.Turn, d.Since = true, e.By, e.Turn, e.At
		}
	case "disarmed":
		if d := h.defs[e.ID]; d != nil {
			d.Armed = false
		}
	case "retired":
		delete(h.defs, e.ID)
	case "started":
		if n, err := strconv.Atoi(strings.TrimPrefix(e.Run, "r")); err == nil { // the log's, however many it had
			for len(h.names) < n {
				h.grow()
			}
		}
		h.runs[e.Run] = &run{id: e.ID, state: "starting", moment: e.Moment}
		if d := h.defs[e.ID]; d != nil {
			d.Last = e.At
		}
	case "step":
		if r := h.runs[e.Run]; r != nil {
			r.n, r.state = e.N+1, "running"
		}
	case "wait":
		if r := h.runs[e.Run]; r != nil {
			r.n, r.state = e.N+1, "waiting"
		}
	case "resumed":
		if r := h.runs[e.Run]; r != nil {
			r.state = "running"
		}
	case "unmet", "ended":
		if r := h.runs[e.Run]; r != nil {
			if d := h.defs[r.id]; d != nil && d.When.Once > 0 { // its one time is over
				delete(h.defs, r.id)
			}
		}
		delete(h.runs, e.Run)
	}
}

func (h *Host) record(e Event) {
	if e.At == 0 {
		e.At = h.Now()
	}
	h.apply(e)
	if h.Save != nil {
		h.Save(e)
	}
}

// Attach gives the host the world's schedule and watches and makes them agree with the routines: an armed
// routine's moment the world does not hold is set; a moment of one that is off or gone is taken away.
func (h *Host) Attach(s Schedule, w Watches) error {
	h.mu.Lock()
	h.sched, h.watches = s, w
	var ids []string
	for id := range h.defs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	want := map[string]*Def{}
	for _, id := range ids {
		if d := h.defs[id]; d.Armed {
			want["m:"+id] = d
		}
	}
	h.mu.Unlock()
	have := map[string]bool{}
	for _, e := range s.Entries() {
		have[e.Slot] = true
		if strings.HasPrefix(e.Slot, "m:") && want[e.Slot] == nil {
			if err := s.Cancel(e.Slot); err != nil {
				return err
			}
		}
	}
	for _, e := range w.Entries() {
		have[e.Slot] = true
		if strings.HasPrefix(e.Slot, "m:") && want[e.Slot] == nil {
			if err := w.Cancel(e.Slot); err != nil {
				return err
			}
		}
	}
	for _, id := range ids {
		if d := want["m:"+id]; d != nil && !have["m:"+id] {
			if err := h.setMoment(d); err != nil {
				return err
			}
		}
	}
	return nil
}

// setMoment enters the routine's moment in the world (replacing it).
func (h *Host) setMoment(d *Def) error {
	slot := "m:" + d.ID
	if h.sched == nil || h.watches == nil {
		return nil
	}
	if d.When.Key != "" {
		h.sched.Cancel(slot)
		return h.watches.Set(sw.Watch{Slot: slot, Subject: d.Name, Key: d.When.Key, From: d.When.From, To: d.When.To,
			Thresh: d.When.Thresh, Level: d.When.Level, For: d.When.Held})
	}
	h.watches.Cancel(slot)
	if d.When.Sun != "" { // one time, set again at each firing: the sun's hour moves with the days
		if h.Sun == nil {
			return fmt.Errorf("no place is known for the %s", d.When.Sun)
		}
		t, ok := h.Sun(h.Now()-d.When.Offset, d.When.Sun)
		if !ok {
			return fmt.Errorf("there is no %s at her place these days", d.When.Sun)
		}
		return h.sched.Set(sw.Sched{Slot: slot, Subject: d.Name, At: t + d.When.Offset})
	}
	if d.When.Once > 0 {
		return h.sched.Set(sw.Sched{Slot: slot, Subject: d.Name, At: d.When.Once})
	}
	return h.sched.Set(sw.Sched{Slot: slot, Subject: d.Name, Cron: d.When.Cron, Every: d.When.Every})
}

func (h *Host) dropMoment(id string) {
	if h.sched != nil {
		h.sched.Cancel("m:" + id)
	}
	if h.watches != nil {
		h.watches.Cancel("m:" + id)
	}
}

// Due is a firing of the world's schedule for one of the host's entries; Changed, of one of its watches.
func (h *Host) Due(slot string) { h.fired(slot, "its time came") }

// Changed is a firing of one of the host's watches.
func (h *Host) Changed(c sw.Changed) {
	words := "it changed"
	if c.Is != "" {
		words = fmt.Sprintf("%s went from %s to %s", c.Watch.Key, c.Was, c.Is)
	} else if c.Watch.Key != "" {
		words = c.Watch.Key + " happened"
	}
	h.fired(c.Watch.Slot, words)
}

// fired is called from inside the world's Apply (its schedule's or its watches' firing), the world's lock held: what
// it changes in the schedule or the watches (Apply again) is done after, on its own goroutine, once that Apply has
// returned. Done here, it waited on the lock its own caller held: the world and the routines stopped (Pascal,
// 2026-12-18: a routine's wait woke, and her routines tool hung).
func (h *Host) fired(slot, words string) {
	var after []func()
	defer func() {
		if len(after) > 0 {
			go func() {
				for _, f := range after {
					f()
				}
			}()
		}
	}()
	h.mu.Lock()
	defer h.mu.Unlock()
	kind, id, _ := strings.Cut(slot, ":")
	switch kind {
	case "m":
		d := h.defs[id]
		if d == nil || !d.Armed {
			return
		}
		if d.When.Sun != "" { // tomorrow's
			after = append(after, func() {
				if err := h.setMoment(d); err != nil {
					h.mu.Lock()
					h.record(Event{Kind: "ignored", ID: id, Moment: words, Why: err.Error()})
					h.mu.Unlock()
				}
			})
		}
		// its own gap ("at most once in …"): too soon after its last start, this moment is let go. A change that
		// flaps is the watch's to hold back (its margin, its held-for), not this
		if since, gap := h.Now()-d.Last, d.When.Gap; gap > 0 && d.Last > 0 && since < gap {
			h.record(Event{Kind: "ignored", ID: id, Moment: words, Why: fmt.Sprintf("it started %s ago", ago(since))})
			return
		}
		for _, r := range h.runs {
			if r.id == id { // its own run is under way: this moment is let go
				h.record(Event{Kind: "ignored", ID: id, Moment: words})
				return
			}
		}
		for _, q := range h.queue {
			if q.id == id {
				return
			}
		}
		if h.inflight != nil && h.inflight.id == id {
			return
		}
		h.queue = append(h.queue, moment{id, words})
	case "w": // a waiting run's wake: whichever came first, the change or the time
		if r := h.runs[id]; r != nil && r.state == "waiting" {
			after = append(after, func() { h.unwait(id) })
			h.lines = append(h.lines, "+reported(wake,"+id+")")
		}
	}
}

func (h *Host) unwait(runSlot string) {
	if h.sched != nil {
		h.sched.Cancel("w:" + runSlot)
	}
	if h.watches != nil {
		h.watches.Cancel("w:" + runSlot)
	}
}

// Pending: the host has lines for the next beat.
func (h *Host) Pending() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.lines) > 0 || (len(h.queue) > 0 && h.inflight == nil) {
		return true
	}
	for _, r := range h.runs {
		if r.held {
			return true
		}
	}
	return false
}

// Tick is one beat: the host's lines for the rules.
func (h *Host) Tick(counts map[string]int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, f := range []string{"sound", "unsound", "known", "unknown"} { // what the last request's words came to
		switch {
		case h.flags[f] && counts[f] == 0:
			out = append(out, "+"+f)
		case !h.flags[f] && counts[f] > 0:
			out = append(out, "-"+f)
		}
	}
	for _, name := range h.names {
		if r := h.runs[name]; r != nil && r.held {
			r.held = false
			out = append(out, "+reported(held,"+name+")")
		}
	}
	if h.inflight == nil && len(h.queue) > 0 && counts["moment"] == 0 {
		m := h.queue[0]
		h.queue = h.queue[1:]
		h.inflight = &m
		out = append(out, "+moment")
	}
	out = append(out, h.lines...)
	h.lines = nil
	return out
}

// Before reads a request's words before the rules see it: whether what it names is here (sound) and whether the
// routine it names is one she keeps (known). The rules answer from those; the reason is Why's.
func (h *Host) Before(args map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	in := strings.ToUpper(str(args["intent"]))
	h.flags, h.why = map[string]bool{}, ""
	name := str(args["name"])
	switch in {
	case "PROPOSE", "CHANGE":
		d, err := h.parse(args)
		if in == "CHANGE" {
			if h.find(name) == nil {
				h.flags["unknown"], h.why = true, "no routine is called "+name
				return
			}
			h.flags["known"] = true
		}
		if err != nil {
			h.flags["unsound"], h.why = true, err.Error()
			return
		}
		_ = d
		h.flags["sound"] = true
	case "KEEP":
		if (name == "" && h.draft != nil) || h.find(name) != nil || (h.draft != nil && same(h.draft.Name, name)) {
			h.flags["known"] = true
		} else {
			h.flags["unknown"], h.why = true, "nothing was read back, and no routine is called "+name
		}
	case "OFF", "FORGET", "RUN", "SHOW":
		if d := h.find(name); d != nil && !(in == "FORGET" && d.Hers) {
			h.flags["known"] = true
		} else {
			h.flags["unknown"], h.why = true, "no routine is called "+name
		}
	}
}

// Why is why the last request's words did not come to a routine ("" when they did).
func (h *Host) Why() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.why
}

func same(a, b string) bool { return slug(a) == slug(b) && slug(a) != "" }

// find is the routine a name means (its name or its id, whatever the case and the spacing).
func (h *Host) find(name string) *Def {
	if d := h.defs[slug(name)]; d != nil {
		return d
	}
	if name == "" && len(h.defs) == 1 {
		for _, d := range h.defs {
			return d
		}
	}
	return nil
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

// OnEvent is a fired rule: the definitions change with the card's rules, a run with its lifecycle's.
func (h *Host) OnEvent(name string, args []string, payload map[string]any) {
	name, _, _ = strings.Cut(name, "[")
	slot := ""
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, a := range args {
		for _, s := range h.names {
			if a == s {
				slot = a
			}
		}
	}
	switch name {
	case "propose", "revise":
		if d, err := h.parse(payload); err == nil {
			if name == "revise" {
				if old := h.find(str(payload["name"])); old != nil {
					d.ID, d.Name, d.Hers = old.ID, old.Name, old.Hers
				}
			}
			h.record(Event{Kind: "proposed", ID: d.ID, Def: d})
		}
	case "arm":
		by, turn := str(payload["by"]), str(payload["turn"])
		n := str(payload["name"])
		if h.draft != nil && (n == "" || same(h.draft.Name, n) || h.draft.ID == slug(n)) {
			d := *h.draft
			h.record(Event{Kind: "armed", ID: d.ID, Def: &d, By: by, Turn: turn})
		} else if d := h.find(n); d != nil {
			h.record(Event{Kind: "armed", ID: d.ID, By: by, Turn: turn})
		} else {
			return
		}
		if d := h.find(n); d != nil {
			go h.setMoment(d)
		} else if len(h.defs) > 0 {
			for _, d := range h.defs {
				if d.Armed {
					go h.setMoment(d)
				}
			}
		}
	case "disarm", "retire":
		d := h.find(str(payload["name"]))
		if d == nil {
			return
		}
		id := d.ID
		if name == "disarm" {
			h.record(Event{Kind: "disarmed", ID: id})
		} else {
			h.record(Event{Kind: "retired", ID: id})
		}
		go h.dropMoment(id)
		for _, s := range h.names {
			if r := h.runs[s]; r != nil && r.id == id {
				h.lines = append(h.lines, "+reported(stop,"+s+")")
			}
		}
	case "run_now":
		if d := h.find(str(payload["name"])); d != nil && slot != "" {
			h.record(Event{Kind: "started", Run: slot, ID: d.ID, Moment: "it was asked for"})
			go h.advance(slot)
		}
	case "start":
		if h.inflight != nil && slot != "" {
			m := *h.inflight
			h.inflight = nil
			h.record(Event{Kind: "started", Run: slot, ID: m.id, Moment: m.words})
			go h.advance(slot)
		}
	case "resume":
		if r := h.runs[slot]; r != nil {
			h.record(Event{Kind: "resumed", Run: slot})
			go h.advance(slot)
		}
	case "restore":
		if r := h.runs[slot]; r != nil && r.going { // it was between steps: on with the next
			r.going = false
			h.lines = append(h.lines, "+reported(wake,"+slot+")")
		}
	case "finish":
		if h.runs[slot] != nil {
			h.record(Event{Kind: "ended", Run: slot, Status: "finished"})
		}
	case "stop_running", "stop_waiting":
		if h.runs[slot] != nil {
			h.unwaitLater(slot)
			h.record(Event{Kind: "ended", Run: slot, Status: "stopped"})
		}
	}
}

func (h *Host) unwaitLater(slot string) { go h.unwait(slot) }

// advance goes on with a run: its test, when it has just started, then its steps up to a wait or its end. A step's
// call is made with no lock held: its card's rules run, and may take their time.
func (h *Host) advance(slot string) {
	for {
		h.mu.Lock()
		r := h.runs[slot]
		if r == nil {
			h.mu.Unlock()
			return
		}
		d := h.defs[r.id]
		if d == nil { // forgotten while it ran
			h.lines = append(h.lines, "+reported(stop,"+slot+")")
			h.mu.Unlock()
			return
		}
		if r.state == "starting" {
			if why := h.unmet(d); why != "" {
				h.mu.Unlock()
				h.push(slot, "+reported(unmet,"+slot+")", Event{Kind: "unmet", Run: slot, ID: d.ID, Why: why})
				return
			}
			r.state = "running"
		}
		if r.n >= len(d.Steps) {
			h.lines = append(h.lines, "+reported(finish,"+slot+")")
			h.mu.Unlock()
			return
		}
		n, st := r.n, d.Steps[r.n]
		o := Origin{Routine: d.ID, Name: d.Name, Run: slot, Step: n, By: d.By, Turn: d.Turn}
		if st.Card != "" && h.Deed != nil { // a lasting step goes on the yes the routine was kept with, if it covered it
			if deed, lasting := h.Deed(st.Card, st.Args); lasting && slices.Contains(d.Lasting, deed) {
				o.Consent = deed
			}
		}
		if st.Card == "" { // a wait: the world wakes it
			h.record(Event{Kind: "wait", Run: slot, N: n, Text: waitWords(st)})
			h.lines = append(h.lines, "+reported(pause,"+slot+")")
			sched, watches, now := h.sched, h.watches, h.Now()
			h.mu.Unlock()
			if st.WaitOn != "" && watches != nil {
				watches.Set(sw.Watch{Slot: "w:" + slot, Key: st.WaitOn, To: st.To, Once: true})
			}
			if after := st.Wait + st.Within; after > 0 && sched != nil {
				sched.Set(sw.Sched{Slot: "w:" + slot, Subject: d.Name, At: now + after})
			}
			return
		}
		hand := h.hand(st)
		if hand == "" {
			h.record(Event{Kind: "begin", Run: slot, N: n, Card: st.Card})
		}
		h.mu.Unlock()
		if hand != "" {
			h.push(slot, "+reported(step_hand,"+slot+")", Event{Kind: "step", Run: slot, N: n, Card: st.Card, Status: "yielded", Why: hand})
			continue
		}
		status, text := "refused", "she has no way to ask a card"
		if h.Call != nil {
			status, text = h.Call(o, st.Card, st.Args)
		}
		line := "+reported(step_no," + slot + ")"
		if status == "done" {
			line = "+reported(step_ok," + slot + ")"
		}
		h.push(slot, line, Event{Kind: "step", Run: slot, N: n, Card: st.Card, Status: status, Text: text})
		if status == "refused" { // a refused step ends its run: what comes after it may build on it (a wait, then its
			// undo), and it did not happen (the user's decision, 2026-12-18). Its rules free the slot (step_refused).
			h.mu.Lock()
			if h.runs[slot] != nil {
				h.record(Event{Kind: "ended", Run: slot, Status: "stopped", Why: "its step was refused: " + text})
			}
			h.mu.Unlock()
			return
		}
	}
}

// push records a run's event and gives the rules its line, if the run is still there.
func (h *Host) push(slot, line string, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.runs[slot] == nil {
		return
	}
	h.lines = append(h.lines, line)
	h.record(e)
}

// unmet is why the routine's test does not hold now ("" when it does): under the lock.
func (h *Host) unmet(d *Def) string {
	for _, t := range d.If {
		if h.Read == nil {
			return "she cannot read the world"
		}
		v, ok := h.Read(t.Key)
		if !ok {
			return t.Key + " is not in the world"
		}
		got := sw.Watch{Thresh: t.Thresh, Level: t.Level}.Reading(&v)
		want := t.Is
		if t.Thresh != "" {
			want = "in"
		}
		switch {
		case got == "":
			return t.Key + " is not sure now"
		case got != want:
			if t.Thresh != "" {
				return fmt.Sprintf("%s is not %s %v", t.Key, t.Thresh, t.Level)
			}
			return fmt.Sprintf("%s is %s, not %s", t.Key, got, want)
		}
	}
	return ""
}

// hand is why a step is left alone ("" when it is not): a person set what it would set, a short while ago.
func (h *Host) hand(st Step) string {
	if h.Touches == nil || h.Read == nil {
		return ""
	}
	for _, k := range h.Touches(st.Card, st.Args) {
		if v, ok := h.Read(k); ok && v.Src.Kind == "person" && h.Now()-v.At < HandGrace {
			return fmt.Sprintf("%s was set by %s %s ago", k, orSomeone(v.Src.Who), ago(h.Now()-v.At))
		}
	}
	return ""
}

func orSomeone(s string) string {
	if s == "" {
		return "someone"
	}
	return s
}

func ago(sec float64) string {
	if sec < 90 {
		return "a minute"
	}
	return strconv.Itoa(int(sec/60+0.5)) + " minutes"
}

func waitWords(st Step) string {
	switch {
	case st.WaitOn != "" && st.Within > 0:
		return fmt.Sprintf("for %s to be %s, at most %s", st.WaitOn, st.To, ago(st.Within))
	case st.WaitOn != "":
		return fmt.Sprintf("for %s to be %s", st.WaitOn, st.To)
	}
	return "for " + ago(st.Wait)
}

// Install keeps one of her own routines (her character's day: what she does at its times with no word from a
// person), as given: armed when it is new, set again when it differs from the one kept. One the person turned off
// stays off (the user, 2026-12-12: "I tried a few times to put this card off, but somehow it's on back again": she
// installs her day at every start, and armed it again each time): only they turn it on again, on her screen or by
// asking her. When her character's day changed meanwhile, the one kept is the new one, still off.
func (h *Host) Install(d Def) error {
	h.mu.Lock()
	d.Hers = true
	if d.ID == "" {
		d.ID = slug(d.Name)
	}
	old := h.defs[d.ID]
	if old != nil && sameDef(*old, d) { // as kept: on, or off by the person's hand
		h.mu.Unlock()
		return nil
	}
	if d.When.Sun != "" && h.Sun == nil { // before it is kept: a routine with no moment would never run
		h.mu.Unlock()
		return fmt.Errorf("no place is known for the %s", d.When.Sun)
	}
	off := old != nil && !old.Armed
	h.record(Event{Kind: "armed", ID: d.ID, Def: &d, By: "nina"})
	if off { // the new day's routine, kept as the person left the old one: with no moment in the world
		h.record(Event{Kind: "disarmed", ID: d.ID})
		h.mu.Unlock()
		h.dropMoment(d.ID)
		return nil
	}
	kept := h.defs[d.ID]
	h.mu.Unlock()
	return h.setMoment(kept)
}

// Owe keeps what a deed done for a while owes: one stored call at a time, once (a routine for one time, kept on the
// yes of the turn that asked for the deed). → its id.
func (h *Host) Owe(name string, at float64, by, turn string, step Step, lasting []string) (string, error) {
	h.mu.Lock()
	d := Def{ID: fmt.Sprintf("owed-%s-%d", slug(name), int64(at)), Name: name, When: When{Once: at}, Steps: []Step{step}, Lasting: lasting}
	h.record(Event{Kind: "armed", ID: d.ID, Def: &d, By: by, Turn: turn})
	kept := h.defs[d.ID]
	h.mu.Unlock()
	return d.ID, h.setMoment(kept)
}

func sameDef(a, b Def) bool {
	x, _ := json.Marshal([]any{a.Name, a.When, a.If, a.Steps})
	y, _ := json.Marshal([]any{b.Name, b.When, b.If, b.Steps})
	return string(x) == string(y)
}

// Defs are the routines she keeps, by name.
func (h *Host) Defs() []Def {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Def
	for _, d := range h.defs {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Item is one routine as her screens list it (her Routines card).
type Item struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	When string    `json:"when"` // its moment and its test, in words
	Text string    `json:"text"` // what it does
	On   bool      `json:"on"`
	Hers bool      `json:"hers,omitempty"` // her character's own: turned off, never forgotten
	Last time.Time `json:"last,omitempty"` // when it last started
	// Next: when it starts next by its time, if it is on (its schedule's entry); zero: it is off, or it starts on a
	// change, not at a time (her Agenda's "what's coming": today's runs of the ones that are on)
	Next time.Time `json:"next,omitempty"`
}

// Items are the routines kept, hers after the person's, each by its name.
func (h *Host) Items() []Item {
	var out []Item
	next := h.nexts()
	for _, d := range h.Defs() {
		it := Item{ID: d.ID, Name: d.Name, On: d.Armed, Hers: d.Hers}
		it.When, it.Text = Moment(d), Plain(d)
		if d.Last > 0 {
			it.Last = time.Unix(int64(d.Last), 0)
		}
		if at, ok := next["m:"+d.ID]; ok && d.Armed {
			it.Next = at
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool { return !out[i].Hers && out[j].Hers })
	return out
}

// nexts: when each of the host's schedule entries is due next, by its slot: its At, or a periodic one's next after now.
func (h *Host) nexts() map[string]time.Time {
	h.mu.Lock()
	sched, now := h.sched, h.Now
	h.mu.Unlock()
	out := map[string]time.Time{}
	if sched == nil || now == nil {
		return out
	}
	t := now()
	for _, e := range sched.Entries() {
		switch at := e.At; {
		case at > 0:
			out[e.Slot] = time.Unix(int64(at), int64((at-float64(int64(at)))*1e9))
		case e.Every > 0:
			out[e.Slot] = time.Unix(int64(t+e.Every), 0)
		case e.Cron != "":
			if c, err := sw.ParseCron(e.Cron); err == nil {
				if n := c.Next(time.Unix(int64(t), 0)); !n.IsZero() {
					out[e.Slot] = n
				}
			}
		}
	}
	return out
}

// Draft is the routine read back and not kept yet.
func (h *Host) Draft() (Def, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.draft == nil {
		return Def{}, false
	}
	return *h.draft, true
}

// Told is what a request that went well adds to the rules' sentence: the routine as it was understood (read back),
// the ones she keeps (a list), or one of them (shown). "" for the rest.
func (h *Host) Told(args map[string]any) string {
	switch strings.ToUpper(str(args["intent"])) {
	case "PROPOSE", "CHANGE":
		if d, ok := h.Draft(); ok {
			return Describe(d)
		}
	case "LIST":
		return h.Summary()
	case "SHOW":
		h.mu.Lock()
		defer h.mu.Unlock()
		if d := h.find(str(args["name"])); d != nil {
			return Describe(*d)
		}
	}
	return ""
}

// Name is a run's routine, for the rules' lines ({R}).
func (h *Host) Name(handle string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.runs[handle]; r != nil {
		if d := h.defs[r.id]; d != nil {
			return "“" + d.Name + "”", true
		}
	}
	return "", false
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}
