// Package timers is the timers package's host (catalog/domains/timers): what the rules cannot
// hold, each slot's subject and time and the mode a reminder waits for. The rules take a slot and
// keep its lifecycle; the host learns the slot from the event that took it (started, armed), with
// the call's payload, and names a slot by what it is for.
//
// The time is the semantic world's (the redesign's W5): a countdown, an alarm and one that comes
// back are entries of the world's schedule (owner "timers", the slot its handle), which the world
// fires on its own clock; the host asserts due(T) once for each firing (Due), and has one
// free for each request that comes (Members): the rules' type is open, so there is no most of them.
//
// Its slots are a projection of the log (stream "timers": set, every, armed, rang, cancelled), and
// the schedule the world's own, so a restart rebuilds both: the slots still taken are re-asserted
// as held(T) / held_for(T, S) / held_every(T), and a countdown whose entry the world no longer has
// (it fired while Nina was down, or was set before the schedule) is set again at its time, so it
// rings at once when that has passed.
package timers

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

// Listed is how many timers' numbers the card has words for ("the third one", intent.yaml): these are always there, so
// a number none of them is set under is refused by the rules. Their type is open (timers.llp), and more come as they
// are asked for: a number past these is found by Find.
const Listed = 6

// Outcomes are the package's outcome atoms.
var Outcomes = []string{"done", "refused", "said"}

// Owner is the timers' name in the world's schedule.
const Owner = "timers"

// Schedule is the world's schedule as the host writes it (its own entries: Owner's).
type Schedule interface {
	Set(e sw.Sched) error
	Cancel(slot string) error
	Entries() []sw.Sched
}

// Event is one of the host's log events (stream "timers", its kind and data).
type Event struct {
	Kind string `json:"kind"` // set | every | armed | rang | rang_every | cancelled
	Slot string `json:"slot"`
	// set: the countdown; every: what comes back (a cron spec or a period, from Deadline); armed: the mode it waits for
	Subject  string  `json:"subject,omitempty"`
	Minutes  float64 `json:"minutes,omitempty"`
	Deadline float64 `json:"deadline,omitempty"`
	Cron     string  `json:"cron,omitempty"`
	Period   float64 `json:"period,omitempty"`
	Scene    string  `json:"scene,omitempty"`
}

type slot struct {
	state    string // "" free | counting | repeating | waiting
	subject  string
	minutes  float64
	deadline float64 // counting: when; repeating with a period: its first time
	cron     string
	period   float64
	scene    string
	held     bool // to re-assert after a restart
}

// Host is the timers' host.
type Host struct {
	Now  func() float64
	Save func(Event) // each change, to the log (nil: kept in memory only)

	mu       sync.Mutex
	sched    Schedule
	slots    map[string]*slot
	names    []string        // the slots' names, k1 on
	due      map[string]bool // the world's firings, for the next beat
	clearing bool            // a cancel's marker to retract
	count    string          // what the rules were told is set: "" none_set, a slot (one_set), "several"
	signals  map[string]bool // a scene's wish seen at the last beat: retracted at this one
}

// New is the host, its slots rebuilt from the log's events (in order); Attach gives it the world's schedule.
func New(now func() float64, save func(Event), past []Event) *Host {
	h := &Host{Now: now, Save: save, slots: map[string]*slot{}, due: map[string]bool{}, signals: map[string]bool{}}
	for _, e := range past {
		h.apply(e)
	}
	h.spare(0)
	for _, s := range h.slots {
		s.held = s.state != ""
	}
	return h
}

// Attach gives the host the world's schedule and makes it agree with the slots: a countdown or one
// that comes back the world does not hold is set again (a countdown at its time: past, it fires at
// the world's next settle); an entry of the timers' for a free slot goes.
func (h *Host) Attach(s Schedule) error {
	h.mu.Lock()
	h.sched = s
	have := map[string]bool{}
	for _, e := range s.Entries() {
		have[e.Slot] = true
	}
	var set []sw.Sched
	var drop []string
	for _, name := range h.names {
		x := h.slots[name]
		switch {
		case (x.state == "counting" || x.state == "repeating") && !have[name]:
			set = append(set, x.entry(name))
		case x.state != "counting" && x.state != "repeating" && have[name]:
			drop = append(drop, name)
		}
	}
	h.mu.Unlock()
	for _, e := range set {
		if err := s.Set(e); err != nil {
			return err
		}
	}
	for _, name := range drop {
		if err := s.Cancel(name); err != nil {
			return err
		}
	}
	return nil
}

// entry is the slot's schedule entry.
func (x *slot) entry(name string) sw.Sched {
	e := sw.Sched{Owner: Owner, Slot: name, Subject: x.subject}
	switch {
	case x.cron != "":
		e.Cron = x.cron
	case x.period > 0:
		e.Every, e.At = x.period, x.deadline
	default:
		e.At = x.deadline
	}
	return e
}

// Due is the world's firing of the slot's entry: due(T) at the next beat.
func (h *Host) Due(slotName string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.slots[slotName]; ok {
		h.due[slotName] = true
	}
}

// Pending: the host has lines for the next beat (a firing, a slot to re-assert).
func (h *Host) Pending() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.due) > 0 || h.clearing || h.counted() != h.count {
		return true
	}
	for _, s := range h.slots {
		if s.held {
			return true
		}
	}
	return false
}

// grow adds the next timer.
func (h *Host) grow() {
	name := "k" + strconv.Itoa(len(h.names)+1)
	h.names, h.slots[name] = append(h.names, name), &slot{}
}

// spare has the listed ones there, and n of all free.
func (h *Host) spare(n int) {
	for len(h.names) < Listed {
		h.grow()
	}
	free := 0
	for _, s := range h.slots {
		if s.state == "" {
			free++
		}
	}
	for ; free < n; free++ {
		h.grow()
	}
}

// Members: the timers there are, set and free, one for each request of the coming beat (dagent.Peopled).
func (h *Host) Members(coming int) [][2]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.spare(coming)
	out := make([][2]string, len(h.names))
	for i, name := range h.names {
		out[i] = [2]string{"timer", name}
	}
	return out
}

// Find: a timer by its number, as a person says it ("12", "#12"), where the card names the first few in words
// (dagent.Finder). A number no timer has had is none.
func (h *Host) Find(kind, said string) (string, bool) {
	if kind != "timer" {
		return "", false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	name := "k" + strings.TrimPrefix(strings.TrimSpace(said), "#")
	_, ok := h.slots[name]
	return name, ok
}

func (h *Host) apply(e Event) {
	if x, err := strconv.Atoi(num(e.Slot)); err == nil && "k"+strconv.Itoa(x) == e.Slot { // the log's, however many it had
		for len(h.names) < x {
			h.grow()
		}
	}
	s := h.slots[e.Slot]
	if s == nil {
		return
	}
	switch e.Kind {
	case "set":
		*s = slot{state: "counting", subject: e.Subject, minutes: e.Minutes, deadline: e.Deadline}
	case "every":
		*s = slot{state: "repeating", subject: e.Subject, cron: e.Cron, period: e.Period, deadline: e.Deadline}
	case "armed":
		*s = slot{state: "waiting", subject: e.Subject, scene: e.Scene}
	case "rang", "cancelled":
		subject := s.subject // the name stays for the line being said
		*s = slot{subject: subject}
	}
}

func (h *Host) record(e Event) {
	h.apply(e)
	if h.Save != nil {
		h.Save(e)
	}
}

// Tick is one beat's world lines.
func (h *Host) Tick(counts map[string]int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	// what lasts a beat: a cancel's marker, a scene's wish (the reminders waiting for it have rung)
	if h.clearing {
		h.clearing = false
		out = append(out, "-clearing")
	}
	for _, sc := range []string{"home", "night", "away"} {
		a := "scene_timers(" + sc + ")"
		if counts[a] > 0 {
			if h.signals[a] {
				out = append(out, "-"+a)
				delete(h.signals, a)
			} else {
				h.signals[a] = true
			}
		} else {
			delete(h.signals, a)
		}
	}
	for _, name := range h.names {
		s := h.slots[name]
		if s.held {
			s.held = false
			switch s.state {
			case "counting":
				out = append(out, "+held("+name+")")
			case "repeating":
				out = append(out, "+held_every("+name+")")
			case "waiting":
				out = append(out, fmt.Sprintf("+held_for(%s,%s)", name, s.scene))
			}
		}
		if h.due[name] {
			delete(h.due, name)
			if s.state == "counting" || s.state == "repeating" {
				out = append(out, "+due("+name+")")
			}
		}
	}
	// how many are set, for a CANCEL with no number (the only one, or which one?): what should hold, against
	// what the rules hold (their counts), so a restart or a missed beat cannot leave two of them
	h.count = h.counted()
	want := map[string]bool{countFact(h.count): true}
	facts := []string{"none_set", "several_set"}
	for _, name := range h.names {
		facts = append(facts, "one_set("+name+")")
	}
	for _, f := range facts {
		switch {
		case want[f] && counts[f] == 0:
			out = append(out, "+"+f)
		case !want[f] && counts[f] > 0:
			out = append(out, "-"+f)
		}
	}
	return out
}

// counted: how many are set now ("" none, the slot of the only one, "several"); under the lock.
func (h *Host) counted() string {
	only := ""
	for _, name := range h.names {
		if h.slots[name].state != "" {
			if only != "" {
				return "several"
			}
			only = name
		}
	}
	return only
}

// countFact: the rules' fact for a count ("" none_set, a slot one_set(slot), "several" several_set).
func countFact(count string) string {
	switch count {
	case "":
		return "none_set"
	case "several":
		return "several_set"
	}
	return "one_set(" + count + ")"
}

// OnEvent takes the rules' fired rules (an event is named after its rule; its args are the rule's
// bindings): a slot taken (with the call's payload), rung, cancelled; its schedule entry set or
// cancelled in the world (after the host's lock: the world's settle hands firings to Due under its own).
func (h *Host) OnEvent(name string, args []string, payload map[string]any) {
	name, _, _ = strings.Cut(name, "[") // set[T=k4]: the rule and its bindings
	if name == "cancel_all" {
		h.cancelAll()
		return
	}
	slotName, scene := "", ""
	h.mu.Lock()
	for _, a := range args {
		if _, ok := h.slots[a]; ok {
			slotName = a
		} else if a == "home" || a == "night" || a == "away" {
			scene = a
		}
	}
	if slotName == "" {
		h.mu.Unlock()
		return
	}
	var set *sw.Sched
	cancel := false
	switch name {
	case "set":
		m := number(payload["minutes"])
		if at, ok := payload["at"].(string); ok && strings.TrimSpace(at) != "" { // an alarm at a clock time
			if t, err := clockTime(at, time.Unix(int64(h.Now()), 0)); err == nil {
				m = t.Sub(time.Unix(int64(h.Now()), 0)).Minutes()
			}
			if s, _ := payload["subject"].(string); strings.TrimSpace(s) == "" {
				payload["subject"] = "the alarm"
			}
		}
		if m <= 0 {
			m = 1
		}
		h.record(Event{Kind: "set", Slot: slotName, Subject: subject(payload), Minutes: m, Deadline: h.Now() + m*60})
		e := h.slots[slotName].entry(slotName)
		set = &e
	case "every_set":
		e := Event{Kind: "every", Slot: slotName, Subject: subject(payload)}
		at, _ := payload["at"].(string)
		every, _ := payload["every"].(string)
		if m := number(payload["minutes"]); strings.TrimSpace(at) == "" && m > 0 {
			e.Period, e.Deadline = m*60, h.Now()+m*60
		} else if c, err := CronOf(at, every); err == nil {
			e.Cron = c
		} else {
			e.Cron = "0 8 * * *" // the rules took the slot: it rings daily at eight until said otherwise
		}
		h.record(e)
		x := h.slots[slotName].entry(slotName)
		set = &x
	case "remind_set":
		h.record(Event{Kind: "armed", Slot: slotName, Subject: subject(payload), Scene: scene})
	case "ring", "remind": // with what it was for (and the occasion a reminder waited for): what she says
		x := h.slots[slotName]
		h.record(Event{Kind: "rang", Slot: slotName, Subject: x.subject, Scene: x.scene})
	case "ring_every":
		h.record(Event{Kind: "rang_every", Slot: slotName, Subject: h.slots[slotName].subject})
	case "cancel", "cancel_every", "cancel_one", "cancel_one_every", "cancel_only", "cancel_only_every":
		h.record(Event{Kind: "cancelled", Slot: slotName})
		cancel = true
	case "cancel_reminder", "cancel_ready", "cancel_one_reminder", "cancel_one_ready", "cancel_only_reminder", "cancel_only_ready":
		h.record(Event{Kind: "cancelled", Slot: slotName})
	}
	s := h.sched
	h.mu.Unlock()
	if s == nil {
		return
	}
	if set != nil {
		s.Set(*set)
	} else if cancel {
		s.Cancel(slotName)
	}
}

func (h *Host) cancelAll() {
	h.mu.Lock()
	h.clearing = true
	h.mu.Unlock()
}

// Name is a slot's name in the rules' lines: what it is for, and a countdown's time left.
func (h *Host) Name(handle string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.slots[handle]
	if s == nil || s.subject == "" {
		return "", false
	}
	switch s.state {
	case "counting":
		if left := s.deadline - h.Now(); left > 30 {
			return fmt.Sprintf("%s (in %s)", s.subject, minutes(left)), true
		}
	case "repeating":
		return fmt.Sprintf("%s (%s)", s.subject, s.when()), true
	}
	return s.subject, true
}

// Said is what she tells the person when a timer, an alarm or a reminder rings ("": the event is
// not a ring): the voice's NOTE, said whatever she is doing, the person having asked for it.
func (e Event) Said() string {
	subject := e.Subject
	if subject == "" {
		subject = "the timer"
	}
	switch {
	case e.Kind == "rang" && e.Scene != "":
		return fmt.Sprintf("A reminder the person asked for, for when %s, has come: %q. Tell them now, in a few words.", occasion[e.Scene], subject)
	case e.Kind == "rang", e.Kind == "rang_every":
		return fmt.Sprintf("A timer or an alarm the person set has rung: %q. Tell them now, in a few words.", subject)
	}
	return ""
}

var occasion = map[string]string{"away": "you leave", "night": "you go to bed", "home": "you are back"}

// Summary is what is set, as one line for the voice's context.
func (h *Host) Summary() string {
	set := h.Set()
	if len(set) == 0 {
		return "timers: none set"
	}
	return "timers set: " + strings.Join(set, "; ")
}

// Set are the slots taken now, for a status line.
func (h *Host) Set() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, name := range h.names {
		s := h.slots[name]
		switch s.state {
		case "counting":
			// the time left with it: she reckoned it wrong from the clock time alone (2026-11-26: "about
			// two minutes" for 1.5), and read the line out as it was
			out = append(out, fmt.Sprintf("#%s %s at %s, %s from now", num(name), s.subject, time.Unix(int64(s.deadline), 0).Format("15:04"), left(s.deadline-h.Now())))
		case "repeating":
			next := ""
			if n := s.next(h.Now()); n > 0 {
				next = fmt.Sprintf(", next %s, %s from now", time.Unix(int64(n), 0).Format("Mon 15:04"), left(n-h.Now()))
			}
			out = append(out, fmt.Sprintf("#%s %s %s%s", num(name), s.subject, s.when(), next))
		case "waiting":
			out = append(out, fmt.Sprintf("#%s %s when %s", num(name), s.subject, occasion[s.scene]))
		}
	}
	return out
}

// IsSet: the slot holds a timer, an alarm or a reminder still to come (counting, repeating or waiting).
func (h *Host) IsSet(slot string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.slots[slot]
	return s != nil && s.state != ""
}

// num is a timer's number: its slot's (k2: 2). It stays while the timer is set, so the voice can cancel that one
// by it (CANCEL number).
func num(slot string) string { return strings.TrimPrefix(slot, "k") }

func n(slot string) int { x, _ := strconv.Atoi(num(slot)); return x }

// Item is one timer as her screens list it (the Timers card): what it is for, when it rings (a countdown's end, or
// when one that comes back comes next; zero: it waits for an occasion), and when, in words, for one that comes back or waits.
type Item struct {
	Number int       `json:"number"` // the timer's number, as the voice cancels it (its slot's)
	Text   string    `json:"text"`
	At     time.Time `json:"at,omitempty"`
	When   string    `json:"when,omitempty"`
}

// Items are the timers set now, in the slots' order, for her screens (the user, 2026-12-02: two or three timers a list).
func (h *Host) Items() []Item {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Item
	for _, name := range h.names {
		s := h.slots[name]
		switch s.state {
		case "counting":
			out = append(out, Item{Number: n(name), Text: s.subject, At: time.Unix(int64(s.deadline), 0)})
		case "repeating":
			it := Item{Number: n(name), Text: s.subject, When: s.when()}
			if n := s.next(h.Now()); n > 0 {
				it.At = time.Unix(int64(n), 0)
			}
			out = append(out, it)
		case "waiting":
			out = append(out, Item{Number: n(name), Text: s.subject, When: "when " + occasion[s.scene]})
		}
	}
	return out
}

// left: a countdown's time left, to the 10 s under three minutes.
func left(sec float64) string {
	if sec >= 180 {
		return minutes(sec)
	}
	t := int(math.Round(math.Max(sec, 0)/10) * 10)
	switch m, s := t/60, t%60; {
	case m == 0:
		return fmt.Sprintf("%d s", s)
	case s == 0:
		return fmt.Sprintf("%d min", m)
	default:
		return fmt.Sprintf("%d min %d s", m, s)
	}
}

func minutes(sec float64) string {
	m := math.Round(sec / 60)
	switch {
	case m < 1:
		return "under a minute"
	case m == 1:
		return "1 min"
	case m < 120:
		return fmt.Sprintf("%.0f min", m)
	}
	return fmt.Sprintf("%.1f h", m/60)
}

// clockTime: an alarm's time, HH:MM (today, or tomorrow when it has passed) or YYYY-MM-DDTHH:MM, local. The
// words she may pass along are read too: "07:30 tomorrow", "tomorrow at seven thirty", "half past six in the
// evening", "7 am": tomorrow (or today) names the day, morning / afternoon / evening / tonight the half.
func clockTime(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, f := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, nil
		}
	}
	hm, day, half, ok := spokenTime(s)
	if !ok {
		return time.Time{}, errors.New("a time I can't read")
	}
	h, m := hm/60, hm%60
	switch {
	case half == "pm" && h < 12:
		h += 12
	case half == "am" && h == 12:
		h = 0
	}
	d := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, time.Local)
	switch day {
	case "tomorrow":
		d = d.AddDate(0, 0, 1)
	case "":
		if !d.After(now) {
			d = d.AddDate(0, 0, 1)
		}
	}
	return d, nil
}

var (
	numberWords = map[string]int{"zero": 0, "oh": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5,
		"six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13,
		"fourteen": 14, "fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19,
		"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "noon": 12, "midnight": 0}
	dayWords  = map[string]string{"tomorrow": "tomorrow", "today": "today", "tonight": "today"}
	halfWords = map[string]string{"am": "am", "a.m.": "am", "morning": "am", "pm": "pm", "p.m.": "pm",
		"afternoon": "pm", "evening": "pm", "tonight": "pm", "night": "pm"}
	fillWords = map[string]bool{"at": true, "in": true, "the": true, "of": true, "o'clock": true, "oclock": true,
		"sharp": true, "on": true, "this": true, "for": true, "and": true}
)

// spokenTime reads a clock time out of words: minutes after midnight (12-hour unless the half or a
// 24-hour reading says otherwise), the day word and the half word it named.
func spokenTime(s string) (hm int, day, half string, ok bool) {
	s = strings.ToLower(s)
	for _, r := range []string{"a.m.", "p.m."} { // before the dots become separators
		s = strings.ReplaceAll(s, r, " "+strings.ReplaceAll(r, ".", "")+" ")
	}
	s = strings.NewReplacer("-", " ", ",", " ").Replace(s)
	var nums []int
	past, to := -1, -1 // "half past six", "quarter to seven": the minutes, before the hour
	for _, w := range strings.Fields(s) {
		for _, sfx := range []string{"am", "pm"} { // 7am, 7:30pm
			if len(w) > 2 && strings.HasSuffix(w, sfx) && w[len(w)-3] >= '0' && w[len(w)-3] <= '9' {
				half, w = sfx, w[:len(w)-2]
			}
		}
		if d, isDay := dayWords[w]; isDay {
			day = d
		}
		if hw, isHalf := halfWords[w]; isHalf {
			half = hw
			continue
		}
		switch {
		case dayWords[w] != "" || fillWords[w]:
		case w == "half":
			past = 30
		case w == "quarter":
			past = 15
		case w == "past" || w == "after":
			if past < 0 && len(nums) > 0 { // "twenty past seven"
				past, nums = nums[len(nums)-1], nums[:len(nums)-1]
			}
		case w == "to" || w == "before":
			if past >= 0 {
				to, past = past, -1
			} else if len(nums) > 0 {
				to, nums = nums[len(nums)-1], nums[:len(nums)-1]
			}
		case strings.ContainsAny(w, ":."):
			if t, err := time.Parse("15:04", strings.ReplaceAll(w, ".", ":")); err == nil {
				nums = append(nums, t.Hour(), t.Minute())
			} else {
				return 0, "", "", false
			}
		default:
			if n, err := strconv.Atoi(w); err == nil {
				nums = append(nums, n)
			} else if n, isNum := numberWords[w]; isNum {
				if w == "noon" && half == "" {
					half = "pm"
				}
				nums = append(nums, n)
			} else {
				return 0, "", "", false
			}
		}
	}
	// "seven thirty five": hour then minutes, the tens and units of the minutes summed
	if len(nums) == 0 {
		return 0, "", "", false
	}
	h, m := nums[0], 0
	switch r := nums[1:]; {
	case len(r) == 1:
		m = r[0]
	case len(r) == 2 && r[0]%10 == 0 && r[0] < 60 && r[1] > 0 && r[1] < 10: // forty five, oh five
		m = r[0] + r[1]
	case len(r) > 1:
		return 0, "", "", false
	}
	switch {
	case past >= 0:
		m = past
	case to >= 0:
		m = 60 - to
		h--
		if h < 0 {
			h = 23
		}
	}
	if h > 23 || m > 59 || (half != "" && h > 12) {
		return 0, "", "", false
	}
	return h*60 + m, day, half, true
}

func number(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	}
	return 0
}

func subject(p map[string]any) string {
	if s, ok := p["subject"].(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return "the timer"
}

// when: what comes back, in words ("every weekday at 07:00", "every 30 min").
func (s *slot) when() string {
	if s.period > 0 {
		return "every " + minutes(s.period)
	}
	f := strings.Fields(s.cron)
	if len(f) != 5 {
		return "again"
	}
	days := map[string]string{"*": "every day", "1-5": "every weekday", "0,6": "at weekends"}[f[4]]
	if days == "" {
		var names []string
		for _, d := range strings.Split(f[4], ",") {
			if n, err := strconv.Atoi(d); err == nil && n >= 0 && n <= 7 {
				names = append(names, time.Weekday(n%7).String())
			}
		}
		days = "on " + strings.Join(names, ", ")
	}
	hh, _ := strconv.Atoi(f[1])
	mm, _ := strconv.Atoi(f[0])
	return fmt.Sprintf("%s at %02d:%02d", days, hh, mm)
}

// next: when it comes back next, after NOW (0: not known).
func (s *slot) next(now float64) float64 {
	if s.period > 0 {
		n := s.deadline
		for n <= now {
			n += s.period
		}
		return n
	}
	c, err := sw.ParseCron(s.cron)
	if err != nil {
		return 0
	}
	t := c.Next(time.Unix(int64(now), 0))
	if t.IsZero() {
		return 0
	}
	return float64(t.Unix())
}

var dayNames = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

// CronOf is a clock time (HH:MM, as an alarm's) on some days (daily, weekdays, weekends, or the days
// named: "mon,thu", "monday and thursday") as a cron spec, local time.
func CronOf(at, every string) (string, error) {
	t, err := clockTime(at, time.Now())
	if err != nil {
		return "", err
	}
	if strings.Contains(at, "-") {
		return "", errors.New("a repeating alarm needs a clock time without a date")
	}
	e := strings.ToLower(strings.TrimSpace(every))
	var dow string
	switch e {
	case "", "daily", "every day", "day", "days", "each day":
		dow = "*"
	case "weekdays", "weekday", "workdays", "work days", "monday to friday":
		dow = "1-5"
	case "weekends", "weekend", "saturday and sunday":
		dow = "0,6"
	default:
		seen := map[int]bool{}
		for _, w := range strings.FieldsFunc(e, func(r rune) bool { return r == ',' || r == ' ' || r == '/' || r == ';' }) {
			if w == "and" || w == "on" || w == "every" {
				continue
			}
			d := strings.TrimSuffix(w, "s")
			if len(d) > 3 {
				d = d[:3]
			}
			n, ok := dayNames[d]
			if !ok {
				return "", errors.New("days I can't read")
			}
			seen[n] = true
		}
		if len(seen) == 0 {
			return "", errors.New("days I can't read")
		}
		var ds []int
		for d := range seen {
			ds = append(ds, d)
		}
		sort.Ints(ds)
		var parts []string
		for _, d := range ds {
			parts = append(parts, strconv.Itoa(d))
		}
		dow = strings.Join(parts, ",")
	}
	return fmt.Sprintf("%d %d * * %s", t.Minute(), t.Hour(), dow), nil
}

// Check is what a call needs before the rules take a slot for it ("": it may go). A REPEAT with neither a
// clock time nor a period is not given one: it was given eight every day, and she then cancelled and set
// again past her turn (v0.3.0's acceptance, "wake me up every weekday at seven", 2026-11-28).
// The same for a SET and an ALARM whose when is missing, cannot be read, or has gone: each was given one minute.
func Check(tool string, args map[string]any) string { return checkAt(tool, args, time.Now()) }

// Tool is her timers' tool, as her voice and her tasks call it.
const Tool = "home_timers"

// Told is what a call of her timers' tool that went well adds to the rules' sentence: what is set now, each with its
// time left ("" for another tool). The rules say "Here is what is set." to a question and name nothing (F3, the
// screen-tools exploration, 2026-12-18: she answered "two minutes left" from the conversation, not from the result).
func (h *Host) Told(tool string) string {
	if tool != Tool {
		return ""
	}
	return h.Summary()
}

// Length: a countdown whose length came only as for_minutes (the while the gate offers every card) is that length: a
// SET or ALARM with no when of its own takes it as its minutes (claudia, Pocket 191 on the phone layout: "Set a timer
// for two minutes for the tea." came as {intent: SET, for_minutes: 2, subject: tea} and was refused "SET needs its
// when"). A REPEAT keeps its own question: a period is not a while. Any other call is as it came.
func Length(tool string, args map[string]any) map[string]any {
	m := number(args["for_minutes"])
	in, _ := args["intent"].(string)
	if m <= 0 || strings.EqualFold(strings.TrimSpace(in), repeat) || Check(tool, args) == "" {
		return args
	}
	own := maps.Clone(args)
	own["minutes"] = m
	if Check(tool, own) != "" {
		return args
	}
	return own
}

// repeat: the intent of what rings again and again.
const repeat = "REPEAT"

func checkAt(tool string, args map[string]any, now time.Time) string {
	if tool != Tool {
		return ""
	}
	in, _ := args["intent"].(string)
	switch in = strings.ToUpper(in); in {
	case "REPEAT":
	case "SET", "ALARM":
		return checkOnce(in, args, now)
	default:
		return ""
	}
	at, _ := args["at"].(string)
	every, _ := args["every"].(string)
	if strings.TrimSpace(at) == "" {
		if number(args["minutes"]) > 0 {
			return ""
		}
		return "REPEAT needs its when, nothing was set: at (HH:MM, 24 hours) with every (daily, weekdays, weekends, or the days: mon,thu), or minutes alone for a period. Call it again with them."
	}
	if _, err := CronOf(at, every); err != nil {
		return "REPEAT: " + err.Error() + "; nothing was set. Call it again with at as HH:MM and every as daily, weekdays, weekends or the days (mon,thu)."
	}
	return ""
}

// checkOnce: a when for something that rings once: a clock time (at) or minutes, as the host reads them.
func checkOnce(intent string, args map[string]any, now time.Time) string {
	again := " Nothing was set. Call it again with at as HH:MM (24 hours), or YYYY-MM-DDTHH:MM for another day; or with minutes alone for a countdown. If the person did not say when, ask them."
	at, _ := args["at"].(string)
	if strings.TrimSpace(at) == "" {
		if number(args["minutes"]) > 0 {
			return ""
		}
		return intent + " needs its when." + again
	}
	t, err := clockTime(at, now)
	switch {
	case err != nil:
		return intent + ": " + err.Error() + "." + again
	case !t.After(now):
		return fmt.Sprintf("%s: %s has gone (it is %s now).%s", intent, t.Format("2006-01-02 15:04"), now.Format("2006-01-02 15:04"), again)
	}
	return ""
}

// Suggest reads a REPEAT's when from the person's own words ("wake me up every weekday at seven": 07:00,
// weekdays), for the refusal to say what to call again with: the model, stuck without them, had called
// the same empty REPEAT again and again past her turn (2026-11-28). "": not found in the words.
func Suggest(words string) (at, every string) {
	w := " " + strings.ToLower(strings.Trim(words, " .!?")) + " "
	for _, d := range []struct{ said, every string }{
		{"weekday", "weekdays"}, {"workday", "weekdays"}, {"monday to friday", "weekdays"},
		{"weekend", "weekends"}, {"every day", "daily"}, {"each day", "daily"}, {"daily", "daily"},
		{"every morning", "daily"}, {"every night", "daily"}, {"every evening", "daily"},
	} {
		if strings.Contains(w, d.said) {
			every = d.every
			break
		}
	}
	for rest := w; at == ""; { // each "at …" in turn ("at ten at night": the first)
		i := strings.Index(rest, " at ")
		if i < 0 {
			break
		}
		rest = rest[i+3:]
		f := strings.Fields(rest)
		for n := min(len(f), 5); n > 0 && at == ""; n-- {
			if t, err := clockTime(strings.Join(f[:n], " "), time.Now()); err == nil {
				at = t.Format("15:04")
			}
		}
	}
	return at, every
}
