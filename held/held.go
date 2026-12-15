// Package held: a thing the person settled on, held for them and read again from its provider on the world's schedule
// (nina-narratives ontology/fields/travel.yaml watch:; nina-controller, 2026-12-09: one mechanism, for a journey as
// for a parcel's delivery or an order's status). A provider's adapter (its ontology.yaml) says in a watch: section,
// for each class it lets her hold, which of its read tools answers about one, which argument is its time, when it is
// read again (minutes before that time, and the times its answer names), how its answer reads as yes or no and in
// whose words, the variable of her world it is written to, and the edge its change is for her rules.
//
// Its answer is the service's own statement in her world (semworld State: a binary, with whose it is and its words),
// one variable for each thing held (<class>_<id>.<variable>); a watch on it, no to yes, is the moment: her rules are
// told the edge with what the thing is now (coming(class) before its time, going(class) while it goes), and when they
// conclude threatened(..) she says it once, naming whose statement it is. She reserves and releases nothing by
// herself. When its time is over (its answer's end) or the person lets it go, its schedule, its watch and its
// variable are dropped.
//
// What is held is a projection of the log (stream "held": hold, read, release, over), so a restart rebuilds it; the
// schedule, the watches and the statements are the world's own, and Attach makes them agree.
package held

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

// Owner is the mechanism's name in the world's schedule and watches.
const Owner = "held"

// Spec is one class a provider lets her hold (its adapter's watch: section, one entry).
type Spec struct {
	Provider string    `yaml:"-" json:"provider"`
	Class    string    `yaml:"-" json:"class"`
	Hold     string    `yaml:"hold" json:"hold"`         // what to pass to hold one, in words (her tool's description)
	Read     string    `yaml:"read" json:"read"`         // its read tool, asked with the thing as it was held
	Time     string    `yaml:"time" json:"time"`         // the argument that is its time (RFC 3339)
	Before   []float64 `yaml:"before" json:"before"`     // minutes before its time it is read again
	Again    string    `yaml:"again" json:"again"`       // its answer's times it is read again at as well (a list)
	Until    string    `yaml:"until" json:"until"`       // its answer's end: after it, the thing is over
	Yes      string    `yaml:"yes_when" json:"yes_when"` // its answer reads yes when this is true, no when false
	Words    string    `yaml:"words" json:"words"`       // the provider's words for it
	Who      string    `yaml:"who" json:"who"`           // whose statement it is (a path of its answer; none: the provider)
	Variable string    `yaml:"variable" json:"variable"` // her world's variable (<class>_<id>.<variable>)
	Edge     string    `yaml:"edge" json:"edge"`         // its change, no to yes, for her rules: ahead(disruption,outside)
	Going    string    `yaml:"going" json:"going"`       // while it goes, the class going (none: its own)
}

// Check: a spec she can use.
func (s Spec) Check() error {
	var miss []string
	for k, v := range map[string]string{"read": s.Read, "time": s.Time, "yes_when": s.Yes, "variable": s.Variable, "edge": s.Edge} {
		if strings.TrimSpace(v) == "" {
			miss = append(miss, k)
		}
	}
	if len(miss) > 0 {
		sort.Strings(miss)
		return fmt.Errorf("watch %s: no %s", s.Class, strings.Join(miss, ", "))
	}
	if !name(s.Class) || !name(s.Variable) {
		return fmt.Errorf("watch %s: a class and a variable are plain names", s.Class)
	}
	if _, err := Edge(s.Edge); err != nil {
		return fmt.Errorf("watch %s: %v", s.Class, err)
	}
	for _, m := range s.Before {
		if m <= 0 {
			return fmt.Errorf("watch %s: before: minutes before its time", s.Class)
		}
	}
	return nil
}

func name(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// Edge: an edge as her rules take it, ahead(disruption,outside) (spaces dropped; one predicate, plain arguments).
func Edge(s string) (string, error) {
	s = strings.ReplaceAll(s, " ", "")
	p, rest, ok := strings.Cut(s, "(")
	if !ok || !strings.HasSuffix(rest, ")") || !name(p) {
		return "", fmt.Errorf("edge %q: pred(arg,arg)", s)
	}
	for _, a := range strings.Split(strings.TrimSuffix(rest, ")"), ",") {
		if !name(a) {
			return "", fmt.Errorf("edge %q: pred(arg,arg)", s)
		}
	}
	return s, nil
}

// Thing is one thing held.
type Thing struct {
	ID    string         `json:"id"` // its world entry: <class>_<hash>
	Spec  Spec           `json:"spec"`
	Name  string         `json:"name,omitempty"` // in the person's words
	Args  map[string]any `json:"args"`
	At    float64        `json:"at"`              // its time (s)
	Held  float64        `json:"held,omitempty"`  // when it was held (s); 0: held before this was kept
	Again []float64      `json:"again,omitempty"` // its answer's later times (s)
	Until float64        `json:"until,omitempty"` // its end (s); 0: not known yet
	Is    string         `json:"is,omitempty"`    // its last reading: yes | no
	Words string         `json:"words,omitempty"`
	Who   string         `json:"who,omitempty"`
}

// Event is one of the log's (stream "held").
type Event struct {
	Kind  string    `json:"kind"` // hold | read | release | over | fired
	ID    string    `json:"id"`
	Thing *Thing    `json:"thing,omitempty"` // hold
	Again []float64 `json:"again,omitempty"` // read
	Until float64   `json:"until,omitempty"`
	Is    string    `json:"is,omitempty"`
	Words string    `json:"words,omitempty"`
	Who   string    `json:"who,omitempty"`
	Said  bool      `json:"said,omitempty"` // fired: she said it
	Error string    `json:"error,omitempty"`
}

// Schedule and Watches are the world's, as the host writes them (its own entries: Owner's).
type Schedule interface {
	Set(e sw.Sched) error
	Cancel(slot string) error
	Entries() []sw.Sched
}

type Watches interface {
	Set(e sw.Watch) error
	Cancel(slot string) error
	Entries() []sw.Watch
}

// Host holds things for the person.
type Host struct {
	Now   func() float64
	Save  func(Event)
	Specs map[string]Spec // provider/class → its spec
	// Read asks a provider's read tool (its JSON answer).
	Read func(ctx context.Context, provider, tool string, args map[string]any) (json.RawMessage, error)
	// Apply writes her world (a service's statement, its entry forgotten).
	Apply func(semhome.Event) error
	// Tell gives her rules an edge with what the thing is now (nil: no rules, nothing said).
	Tell func(atoms ...string) ([]string, error)
	// Say: what she says by herself (its level, the words).
	Say func(level, text string)
	// Replan: what her rules know to do about a thing threatened (class, and what threatens it), added to what she
	// is told to say ("" or nil: nothing); her planner's (core Replan). It does nothing.
	Replan func(class, by string) string
	// Timeout of one read (default 30 s).
	Timeout time.Duration

	mu      sync.Mutex
	things  map[string]*Thing
	sched   Schedule
	watches Watches
}

// New: the things held, rebuilt from the log's events (in order).
func New(now func() float64, save func(Event), past []Event) *Host {
	h := &Host{Now: now, Save: save, Specs: map[string]Spec{}, things: map[string]*Thing{}}
	for _, e := range past {
		h.apply(e)
	}
	return h
}

func (h *Host) apply(e Event) {
	switch e.Kind {
	case "hold":
		if e.Thing != nil {
			t := *e.Thing
			h.things[e.ID] = &t
		}
	case "read":
		if t := h.things[e.ID]; t != nil && e.Error == "" {
			t.Again, t.Is, t.Words, t.Who = e.Again, e.Is, e.Words, e.Who
			if e.Until > 0 {
				t.Until = e.Until
			}
		}
	case "release", "over":
		delete(h.things, e.ID)
	}
}

func (h *Host) record(e Event) {
	h.apply(e)
	if h.Save != nil {
		h.Save(e)
	}
}

// Attach gives the host the world's schedule and watches and makes them agree with what is held: a thing with no
// entry or no watch has them again; an entry or a watch of the mechanism's for nothing held goes.
func (h *Host) Attach(s Schedule, w Watches) error {
	h.mu.Lock()
	h.sched, h.watches = s, w
	ids := slices.Sorted(maps.Keys(h.things))
	h.mu.Unlock()
	have := map[string]bool{}
	for _, e := range s.Entries() {
		have[e.Slot] = true
	}
	watched := map[string]bool{}
	for _, e := range w.Entries() {
		watched[e.Slot] = true
	}
	for _, id := range ids {
		if !have[id] {
			if err := h.schedule(id); err != nil {
				return err
			}
		}
		if !watched[id] {
			if err := h.watch(id); err != nil {
				return err
			}
		}
		delete(have, id)
		delete(watched, id)
	}
	for _, id := range slices.Sorted(maps.Keys(have)) {
		if err := s.Cancel(id); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(watched)) {
		if err := w.Cancel(id); err != nil {
			return err
		}
	}
	return nil
}

// Things are what is held now, by its id.
func (h *Host) Things() []Thing {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Thing, 0, len(h.things))
	for _, id := range slices.Sorted(maps.Keys(h.things)) {
		out = append(out, *h.things[id])
	}
	return out
}

// Hold: the person settled on a thing of a provider's class (ARGS: its read tool's arguments for it). It is read at
// once (what its provider says now is the answer), then on the world's schedule. → what she may tell the person.
func (h *Host) Hold(ctx context.Context, provider, class, called string, args map[string]any) (string, error) {
	h.mu.Lock()
	spec, ok := h.Specs[provider+"/"+class]
	if !ok { // its read tool named for its provider (she did: travel_journeys for travel): the same thing
		for _, sp := range h.Specs {
			if sp.Read == provider && sp.Class == class {
				spec, ok = sp, true
			}
		}
	}
	h.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("provider %q, thing %q: nothing to hold. The provider is the plugin's name, not its tool's; "+
			"what can be held: %s", provider, class, h.holdable())
	}
	ts, given := args[spec.Time].(string)
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(ts))
	if !given || strings.TrimSpace(ts) == "" {
		return "", fmt.Errorf("args.%s is missing: its time, from %s's answer, with its offset (2026-12-10T08:00:00+01:00). "+
			"args for a %s: %s", spec.Time, spec.Read, class, spec.Hold)
	}
	if err != nil {
		return "", fmt.Errorf("args.%s %q is not a time: write it with its date and offset, as 2026-12-10T08:00:00+01:00 "+
			"(or ...Z), as %s's answer gives it", spec.Time, ts, spec.Read)
	}
	if float64(at.Unix()) < h.Now()-12*3600 {
		return "", errors.New("its time is long past: nothing to hold")
	}
	b, _ := json.Marshal(args)
	sum := sha256.Sum256(append([]byte(provider+"/"+class+"\n"), b...))
	id := class + "_" + hex.EncodeToString(sum[:4])
	h.mu.Lock()
	if _, ok := h.things[id]; ok {
		h.mu.Unlock()
		return "already held: " + id, nil
	}
	t := &Thing{ID: id, Spec: spec, Name: strings.TrimSpace(called), Args: maps.Clone(args), At: float64(at.Unix()), Held: h.Now()}
	h.record(Event{Kind: "hold", ID: id, Thing: t})
	h.mu.Unlock()
	h.read(ctx, id)
	if err := h.watch(id); err != nil {
		return "", err
	}
	if err := h.schedule(id); err != nil {
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	t = h.things[id]
	if t == nil {
		return "", errors.New("it is over already")
	}
	now := "its provider did not answer just now; it is asked again before its time"
	switch t.Is {
	case "yes":
		now = who(t) + " says now: " + t.Words
	case "no":
		now = who(t) + " reports nothing against it now"
	}
	return fmt.Sprintf("Held (%s): it is read again %s before its time, at its time and as it goes; you are told if it is "+
		"disrupted. %s.", id, minutesList(spec.Before), now), nil
}

// Release: the person lets it go.
func (h *Host) Release(id string) error {
	h.mu.Lock()
	_, ok := h.things[id]
	h.mu.Unlock()
	if !ok {
		return fmt.Errorf("nothing held as %s", id)
	}
	return h.end(id, "release")
}

// holdable: what can be held, in her tool's words.
func (h *Host) holdable() string {
	var out []string
	for _, s := range h.Specs {
		out = append(out, fmt.Sprintf("thing %q, provider %q (its read: %s)", s.Class, s.Provider, s.Read))
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

func (h *Host) kinds() []string {
	var out []string
	for k := range h.Specs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Due: the world's schedule fired for a thing held (under the world's lock: the read goes on by itself).
func (h *Host) Due(id string) {
	go h.due(id)
}

func (h *Host) due(id string) {
	h.mu.Lock()
	t := h.things[id]
	var over bool
	if t != nil {
		over = t.Until > 0 && h.Now() >= t.Until || t.Until == 0 && h.Now() >= t.At+12*3600
	}
	h.mu.Unlock()
	if t == nil {
		return
	}
	if over {
		h.end(id, "over")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), h.timeout())
	defer cancel()
	was, is := h.read(ctx, id)
	h.schedule(id)
	if was == "" && is == "yes" { // its first reading (none at its hold) is already yes: the watch began there
		h.changed(sw.Changed{Watch: sw.Watch{Owner: Owner, Slot: id}, Is: "yes", At: h.Now()})
	}
}

func (h *Host) timeout() time.Duration {
	if h.Timeout > 0 {
		return h.Timeout
	}
	return 30 * time.Second
}

// read: its provider asked again; its statement written to her world. → its reading before and now ("": none).
func (h *Host) read(ctx context.Context, id string) (was, is string) {
	h.mu.Lock()
	t := h.things[id]
	if t != nil {
		was = t.Is
	}
	h.mu.Unlock()
	if t == nil {
		return "", ""
	}
	ev := Event{Kind: "read", ID: id}
	if h.Read == nil {
		ev.Error = "no provider to read"
	} else if b, err := h.Read(ctx, t.Spec.Provider, t.Spec.Read, t.Args); err != nil {
		ev.Error = err.Error()
	} else if ev.Is, ev.Words, ev.Who, ev.Again, ev.Until, err = reading(t.Spec, b); err != nil {
		ev.Error = err.Error()
	}
	if ev.Error == "" && h.Apply != nil {
		if err := h.Apply(semhome.Event{At: h.Now(), Kind: "state", Member: ev.Who, ID: id, Var: t.Spec.Variable,
			Value: ev.Is, Ref: ev.Words}); err != nil {
			ev.Error = "her world: " + err.Error()
		}
	}
	h.mu.Lock()
	h.record(ev)
	if t := h.things[id]; t != nil {
		is = t.Is
	}
	h.mu.Unlock()
	return was, is
}

// reading: a provider's answer, as the spec reads it.
func reading(s Spec, b []byte) (is, words, who string, again []float64, until float64, err error) {
	var doc any
	if err = json.Unmarshal(b, &doc); err != nil {
		return "", "", "", nil, 0, fmt.Errorf("its answer is not JSON")
	}
	switch v, _ := path(doc, s.Yes); v {
	case true:
		is = "yes"
	case false:
		is = "no"
	default:
		return "", "", "", nil, 0, fmt.Errorf("its answer has no %s", s.Yes)
	}
	if v, ok := path(doc, s.Words); ok {
		words, _ = v.(string)
	}
	if is == "yes" && words == "" {
		words = "disrupted (no reason given)"
	}
	who = s.Provider
	if v, ok := path(doc, s.Who); ok {
		if w, _ := v.(string); strings.TrimSpace(w) != "" {
			who = w
		}
	}
	if v, ok := path(doc, s.Again); ok {
		if xs, ok := v.([]any); ok {
			for _, x := range xs {
				if t, ok := when(x); ok {
					again = append(again, t)
				}
			}
		}
	}
	if v, ok := path(doc, s.Until); ok {
		until, _ = when(v)
	}
	return is, words, who, again, until, nil
}

func when(v any) (float64, bool) {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0, false
	}
	return float64(t.Unix()), true
}

// path: a dotted path into a JSON document (a number: an array's member).
func path(doc any, p string) (any, bool) {
	if p == "" {
		return nil, false
	}
	for _, k := range strings.Split(p, ".") {
		switch d := doc.(type) {
		case map[string]any:
			v, ok := d[k]
			if !ok {
				return nil, false
			}
			doc = v
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(d) {
				return nil, false
			}
			doc = d[i]
		default:
			return nil, false
		}
	}
	return doc, true
}

// next: when it is read again: the first of its times still to come, or its end. Its times: its time less each
// before, its time itself, its answer's later times; and, when it was held after the last of its befores (none falls
// between its hold and its time), once halfway between the two. Held ten minutes before a direct train, it is read
// five minutes later and as it leaves (nina-controller, 2026-12-10: held inside its last window, with no later change,
// it was never read again).
func (t *Thing) next(now float64) float64 {
	var ts []float64
	inside := t.Held > 0 && t.Held < t.At
	for _, m := range t.Spec.Before {
		x := t.At - m*60
		ts = append(ts, x)
		if x > t.Held {
			inside = false
		}
	}
	if inside {
		ts = append(ts, t.Held+(t.At-t.Held)/2)
	}
	ts = append(ts, t.At)
	ts = append(ts, t.Again...)
	end := t.Until
	if end == 0 {
		end = t.At + 12*3600
	}
	sort.Float64s(ts)
	for _, x := range ts {
		if x > now && x < end {
			return x
		}
	}
	return end
}

func (h *Host) schedule(id string) error {
	h.mu.Lock()
	t, s := h.things[id], h.sched
	h.mu.Unlock()
	if t == nil || s == nil {
		return nil
	}
	return s.Set(sw.Sched{Slot: id, Subject: subject(t), At: t.next(h.Now())})
}

func (h *Host) watch(id string) error {
	h.mu.Lock()
	t, w := h.things[id], h.watches
	h.mu.Unlock()
	if t == nil || w == nil {
		return nil
	}
	return w.Set(sw.Watch{Slot: id, Subject: subject(t), Key: sw.Key(id, t.Spec.Variable), From: "no", To: "yes"})
}

func subject(t *Thing) string {
	if t.Name != "" {
		return t.Name
	}
	return "the " + t.Spec.Class + " held"
}

// end: its schedule, its watch and its statements dropped.
func (h *Host) end(id, kind string) error {
	h.mu.Lock()
	s, w := h.sched, h.watches
	h.mu.Unlock()
	var errs []error
	if s != nil {
		errs = append(errs, s.Cancel(id))
	}
	if w != nil {
		errs = append(errs, w.Cancel(id))
	}
	if h.Apply != nil {
		errs = append(errs, h.Apply(semhome.Event{At: h.Now(), Kind: "forget", ID: id}))
	}
	h.mu.Lock()
	h.record(Event{Kind: kind, ID: id})
	h.mu.Unlock()
	return errors.Join(errs...)
}

// Changed: a watch of the mechanism's fired (under the world's lock: told and said by itself).
func (h *Host) Changed(c sw.Changed) {
	go h.changed(c)
}

func (h *Host) changed(c sw.Changed) {
	h.mu.Lock()
	t := h.things[c.Watch.Slot]
	var cp Thing
	if t != nil {
		cp = *t
	}
	h.mu.Unlock()
	if t == nil || c.Is != "yes" {
		return
	}
	ev := Event{Kind: "fired", ID: cp.ID, Words: cp.Words, Who: cp.Who}
	if h.Tell != nil {
		edge, _ := Edge(cp.Spec.Edge)
		class := cp.Spec.Class
		now := "coming(" + class + ")"
		if h.Now() >= cp.At {
			if g := cp.Spec.Going; g != "" {
				class = g
			}
			now = "going(" + class + ")"
		}
		out, err := h.Tell(edge, now)
		if err != nil {
			ev.Error = err.Error()
		}
		// whether the person is told now is her agency's (adhoc-to-rules A13): a threat is warned(C), told as harm
		// is, telling(urgent, C) and so say_now(C), quiet or not; no prefix of a conclusion is read here
		ev.Said = slices.Contains(out, "say_now("+class+")")
	}
	h.mu.Lock()
	h.record(ev)
	h.mu.Unlock()
	if ev.Said && h.Say != nil {
		var way string
		if h.Replan != nil {
			if edge, err := Edge(cp.Spec.Edge); err == nil { // ahead(disruption,outside): what threatens it is its first argument
				_, rest, _ := strings.Cut(edge, "(")
				by, _, _ := strings.Cut(rest, ",")
				way = h.Replan(cp.Spec.Class, by)
			}
		}
		h.Say("important", fmt.Sprintf("%s says of %s: %s. Tell the person now, in a sentence or two, and say whose word it "+
			"is (%s's). You may look up what else there is (%s); reserve, buy or let go of nothing yourself.",
			who(&cp), subject(&cp), cp.Words, who(&cp), cp.Spec.Read)+way)
	}
}

// who: whose statement, as she says it (its name, before any address).
func who(t *Thing) string {
	w := t.Who
	if w == "" {
		w = t.Spec.Provider
	}
	if i := strings.IndexAny(w, ",("); i > 0 {
		w = w[:i]
	}
	return strings.TrimSpace(w)
}

func minutesList(ms []float64) string {
	if len(ms) == 0 {
		return "at its answer's times"
	}
	var s []string
	for _, m := range ms {
		s = append(s, strconv.FormatFloat(m, 'f', -1, 64))
	}
	return strings.Join(s, ", ") + " minutes"
}
