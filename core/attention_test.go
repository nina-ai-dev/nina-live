package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A touch on her cards (core/attention.go): the item is read again by its id, and what its reader says is what is before
// them: her voice's silent context (the entry and its id), her log; nothing is said and nothing is done. A newer touch
// replaces it; its end clears the voice's context. CONTROLS: an item with no id, or one its reader does not know, puts
// nothing before them and leaves what was; the card's own words never reach her (only the reader's); a touch with no
// reader is refused; an older touch's end does not clear a newer one.
func TestATouchPutsTheEntryBeforeThemInSilence(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1000.0
	v := &voice{}
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return now }}}
	k.SetVoice(v)
	if len(v.context) != 1 || !strings.Contains(v.context[0], "ask them whom") { // a bare deed with nothing touched: case 11
		t.Fatalf("nothing before them yet: %v", v.context)
	}
	erin := Item{Skill: "contacts", Class: "person", ID: "wa-1a2b", Part: "whatsapp"}
	if _, err := k.Point(context.Background(), erin, ViaRoom); err == nil {
		t.Fatal("CONTROL: a touch with nothing to read it")
	}
	var read []Item
	k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		read = append(read, it)
		switch it.ID {
		case "wa-1a2b":
			return Entry{Item: Item{ID: "forged"}, Name: "Erin Cooper", Words: "Erin Cooper on whatsapp (…1234, in Choir); a message to them is chat_send with to: wa-1a2b"}, nil
		case "wa-9z":
			return Entry{Name: "Tomas Brand", Words: "Tomas Brand on whatsapp; to: wa-9z"}, nil
		}
		return Entry{}, errors.New("no one of her groups has that id now")
	}
	e, err := k.Point(context.Background(), erin, ViaRoom)
	if err != nil || e.ID != "wa-1a2b" || e.Name != "Erin Cooper" || len(read) != 1 || read[0] != erin {
		t.Fatalf("touched: %+v %v %v", e, err, read)
	}
	if got, ok := k.Pointing(); !ok || got.ID != "wa-1a2b" {
		t.Fatalf("before them: %+v %v", got, ok)
	}
	last := v.context[len(v.context)-1]
	if !strings.Contains(last, "to: wa-1a2b") || !strings.Contains(last, "Say nothing about it on your own") || len(v.notes) != 0 {
		t.Fatalf("her voice: %q, notes %v", last, v.notes)
	}
	for _, bad := range []Item{{Skill: "contacts", Class: "person"}, {Skill: "contacts", Class: "person", ID: "wa-gone"}} {
		if _, err := k.Point(context.Background(), bad, ViaRoom); err == nil {
			t.Errorf("CONTROL: %+v put before them", bad)
		}
	}
	if got, _ := k.Pointing(); got.ID != "wa-1a2b" || len(v.context) != 2 { // nothing before them, then the touch
		t.Errorf("CONTROL: a failed touch changed what is before them: %+v, %d context lines", got, len(v.context))
	}
	k.Point(context.Background(), Item{Skill: "contacts", Class: "person", ID: "wa-9z"}, ViaRoom)
	k.endPointing(1) // the first touch's end: the second stands
	if got, ok := k.Pointing(); !ok || got.ID != "wa-9z" || v.context[len(v.context)-1] == nothingBeforeLine {
		t.Errorf("CONTROL: an older touch's end cleared the newer: %+v %v", got, ok)
	}
	k.endPointing(2)
	if _, ok := k.Pointing(); ok || v.context[len(v.context)-1] != nothingBeforeLine {
		t.Errorf("its end: still before them, or the voice still told: %q", v.context[len(v.context)-1])
	}
	k.Point(context.Background(), erin, ViaRoom)
	now += pointingFor + 1
	if _, ok := k.Pointing(); ok {
		t.Error("after its time: still before them")
	}
}

// With her rules (ontology/attention composed in her director): a touched thing with levels (a place) is told of
// once: her voice is given how it is and asked to ask whether that is comfortable; a touched contact is before them in
// silence. Touched again a moment later, the place is not told of twice. CONTROLS: a person's touch says nothing; a
// class her rules do not know is still before them (no rules on it), silent.
func TestATouchedPlaceIsToldOfAndAContactIsNot(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if !r.k.knows("drawn(") {
		t.Skip("the director has no attention member")
	}
	r.k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		switch it.ID {
		case "office":
			return Entry{Name: "the office", Words: "the office: temperature 27 °C (high), humidity 41 % (fair)"}, nil
		case "g-00000000e1":
			return Entry{Name: "Erin Cooper", Words: "Erin Cooper: mail erin.cooper@example.net"}, nil
		case "zz":
			return Entry{Name: "a gizmo", Words: "a gizmo"}, nil
		}
		return Entry{}, errors.New("unknown")
	}
	// the place is weighed over the contact: which of two is taken is a weighted draw, and this is not its test
	r.k.Cfg.AttendWeights = func() map[string]float64 { return map[string]float64{"place touched": 1, "person touched": 0} }
	toldOf := func() (n int) {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		for _, x := range r.v.notes {
			if strings.Contains(x, "ask whether that is comfortable") {
				n++
			}
		}
		return n
	}
	ctx := context.Background()
	if _, err := r.k.Point(ctx, Item{Skill: "contacts", Class: "person", ID: "g-00000000e1"}, ViaRoom); err != nil {
		t.Fatal(err)
	}
	if e, ok := r.k.Pointing(); !ok || e.ID != "g-00000000e1" || toldOf() != 0 {
		t.Fatalf("CONTROL: a contact touched: %+v %v, told of %d", e, ok, toldOf())
	}
	if _, err := r.k.Point(ctx, Item{Skill: "home", Class: "place", ID: "office"}, ViaRoom); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && toldOf() == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if toldOf() != 1 {
		t.Fatalf("the touched office told of %d times: %v", toldOf(), r.v.notes)
	}
	if e, _ := r.k.Pointing(); e.ID != "office" {
		t.Fatalf("a later touch did not take it: %+v", e)
	}
	r.k.Point(ctx, Item{Skill: "home", Class: "place", ID: "office"}, ViaRoom)
	if toldOf() != 1 {
		t.Errorf("told of twice in a moment: %d", toldOf())
	}
	if _, err := r.k.Point(ctx, Item{Skill: "home", Class: "gizmo", ID: "zz"}, ViaRoom); err != nil {
		t.Fatal(err)
	}
	if e, _ := r.k.Pointing(); e.ID != "zz" || toldOf() != 1 {
		t.Errorf("CONTROL: an unknown class: %+v, told of %d", e, toldOf())
	}
}

// A touch opens her ear before what her rules tell of it reaches her voice (Pascal, 2026-12-14, the controller's case
// 7: the room's note came while she slept, her voice dropped it as said to her asleep, and she woke only after, with
// nothing to say), and at a level her narration does not keep back (the touch is the person asking). CONTROL: a
// touch nothing reads opens nothing.
func TestATouchWakesHerBeforeItIsToldOf(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if !r.k.knows("drawn(") {
		t.Skip("the director has no attention member")
	}
	r.k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		if it.ID == "office" {
			return Entry{Name: "the office", Words: "the office: temperature 27 °C (high), humidity 41 % (fair)"}, nil
		}
		return Entry{}, errors.New("unknown")
	}
	const woke = "(her ear opened)"
	r.k.Cfg.Heed = func() {
		r.v.mu.Lock()
		r.v.notes = append(r.v.notes, woke)
		r.v.mu.Unlock()
	}
	order := func() (wake, told int) {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		wake, told = -1, -1
		for i, x := range r.v.notes {
			if x == woke && wake < 0 {
				wake = i
			}
			if strings.Contains(x, "ask whether that is comfortable") && told < 0 {
				told = i
			}
		}
		return wake, told
	}
	ctx := context.Background()
	if _, err := r.k.Point(ctx, Item{Skill: "home", Class: "place", ID: "nowhere"}, ViaRoom); err == nil {
		t.Fatal("CONTROL: a room nothing reads was touched")
	}
	if w, _ := order(); w >= 0 {
		t.Fatal("CONTROL: a touch nothing reads opened her ear")
	}
	if _, err := r.k.Point(ctx, Item{Skill: "home", Class: "place", ID: "office"}, ViaRoom); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if _, told := order(); told >= 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	w, told := order()
	if w < 0 || told < 0 || w > told {
		t.Fatalf("her ear opened at %d, the room told of at %d: %q", w, told, r.v.notes)
	}
	// the touch is the person asking: told above what her narration level keeps back as hers to bring up (at
	// "important", Pascal's, an info note was dropped too); quiet is her rules' (say_later: nothing told)
	r.v.mu.Lock()
	note := r.v.notes[told]
	r.v.mu.Unlock()
	if !strings.HasPrefix(note, "important: ") {
		t.Errorf("the room told of below her narration level: %q", note)
	}
}

// A touched room reads as her home's model has it now (home_read's own lines, narrowed to the room), and a room it
// has nothing of is not read (CONTROL).
func TestATouchedRoomReadsAsHerHomeModelHasIt(t *testing.T) {
	d := keptCalls{calls: make(chan string, 16)}
	rigDevice = d
	defer func() { rigDevice = nil }()
	p := newPushRig(t)
	p.reads(23.5)
	e, err := p.k.ReadPlace("bedroom")
	if err != nil || !strings.HasPrefix(e.Words, "the bedroom, now: ") || !strings.Contains(e.Words, "bedroom ventilation: stopped") ||
		strings.Contains(e.Words, "living room") {
		t.Fatalf("the bedroom: %+v %v", e, err)
	}
	if _, err := p.k.ReadPlace("garage"); err == nil {
		t.Error("CONTROL: a room the model has nothing of was read")
	}
}

// Words that name a deed and no thing (core.ItFor, with her rules): nothing before them, she is to ask whom or what;
// a contact touched a moment ago is meant, filled with its address; touched more than two minutes ago she asks first
// whether they mean it; after ten the line is dropped. Her task's world says what is before them. CONTROL: a deed that
// cannot be about a person ("end") is not filled with one.
func TestABareDeedIsWhatIsBeforeThem(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if !r.k.knows("bare(") {
		t.Skip("the director has no attention member")
	}
	var now atomic.Int64
	now.Store(1_000_000)
	r.k.Cfg.Now = func() float64 { return float64(now.Load()) }
	r.k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		return Entry{Name: "Erin Cooper", Words: "Erin Cooper: mail erin.cooper@example.net", Address: "erin.cooper@example.net"}, nil
	}
	if _, ask := r.k.ItFor("tell"); !strings.Contains(ask, "nothing is before them") {
		t.Fatalf("nothing touched: %q", ask)
	}
	r.k.Point(context.Background(), Item{Skill: "contacts", Class: "person", ID: "g-00000000e1", Part: "mail"}, ViaRoom)
	if e, ask := r.k.ItFor("tell"); ask != "" || e.Address != "erin.cooper@example.net" {
		t.Fatalf("a moment after the touch: %+v %q", e, ask)
	}
	if !slices.ContainsFunc(r.k.WorldLines(), func(l string) bool { return strings.HasPrefix(l, "before them: a person, touched") }) ||
		slices.ContainsFunc(r.k.WorldLines(), func(l string) bool {
			return strings.Contains(l, "Erin") || strings.Contains(l, "@") || strings.Contains(l, "g-00000000e1")
		}) {
		t.Errorf("her task's world names what is before them (it is to write it): %v", r.k.WorldLines())
	}
	if _, ask := r.k.ItFor("end"); ask == "" {
		t.Error("CONTROL: a deed that cannot be about a person was filled with one")
	}
	now.Add(130)
	// asked of first, with the entry asked of: her host holds the call for the person's yes (app/gesture.go holdMeant)
	if e, ask := r.k.ItFor("tell"); e.Address != "erin.cooper@example.net" || !strings.Contains(ask, "whether they mean Erin Cooper") {
		t.Fatalf("two minutes on: %+v %q", e, ask)
	}
	now.Add(600)
	if _, ask := r.k.ItFor("tell"); !strings.Contains(ask, "nothing is before them") {
		t.Errorf("ten minutes on: %q", ask)
	}
}

// What holds attention is weighed (w_attend): the person's preferences over each plugin's weight over the base. A
// place weighed 0 by the person never takes a contact's place before them: it waits beside it, nothing is said of it;
// weighed back (no preference), a touch on it takes it.
func TestThePersonsWeightDecidesWhatIsBeforeThem(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if !r.k.knows("drawn(") || !r.k.knows("contender(") {
		t.Skip("the director weighs no attention")
	}
	r.k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		if it.Class == "place" {
			return Entry{Name: "the office", Words: "the office: temperature 27 °C (high)", Address: "office"}, nil
		}
		return Entry{Name: "Erin Cooper", Words: "Erin Cooper", Address: "wa-1"}, nil
	}
	r.k.Cfg.AttendWeights = func() map[string]float64 { return map[string]float64{"place touched": 0.9} }
	if _, err := r.k.Action("attention", `{"place touched": 0}`); err != nil {
		t.Fatal(err)
	}
	if w, ok := r.k.attendWeight("place", "touched"); !ok || w != 0 {
		t.Fatalf("the person's weight over the plugin's: %v %v", w, ok)
	}
	if _, err := r.k.Action("attention", `{"place": 2}`); err == nil {
		t.Error("CONTROL: a malformed weight was taken")
	}
	ctx := context.Background()
	r.k.Point(ctx, Item{Skill: "contacts", Class: "person", ID: "wa-1"}, ViaRoom)
	for i := 0; i < 5; i++ {
		r.k.Point(ctx, Item{Skill: "home", Class: "place", ID: "office"}, ViaRoom)
		if e, _ := r.k.Pointing(); e.ID != "wa-1" {
			t.Fatalf("a place the person weighed 0 took attention: %+v", e)
		}
	}
	if _, err := r.k.Action("attention", ""); err != nil {
		t.Fatal(err)
	}
	if w, _ := r.k.attendWeight("place", "touched"); w != 0.9 {
		t.Fatalf("no preference: the plugin's weight: %v", w)
	}
	r.k.Cfg.AttendWeights = func() map[string]float64 { return map[string]float64{"place touched": 1, "person touched": 0} }
	r.k.Point(ctx, Item{Skill: "home", Class: "place", ID: "office"}, ViaRoom)
	if e, _ := r.k.Pointing(); e.ID != "office" {
		t.Errorf("weighed over the contact, the place was not taken: %+v", e)
	}
}

// A timer that rang draws their attention by itself (drawn(timer, rang)): "cancel it" is that one. Her task calls the
// timers' card with it, and her host fills the number of the alarm that rang; once it is cancelled, it again is said
// to be over, and the other timer set stays. CONTROLS: with nothing before them she asks what; a verb done on no thing (QUERY) takes no it.
func TestCancelItIsTheAlarmThatRang(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	if !r.k.knows("bare(") || r.k.Timers == nil {
		t.Skip("the director has no attention member, or no timers")
	}
	var tool tasks.Tool
	for _, x := range r.k.HomeToolsFrom(FromTask) {
		if x.Name == "home_timers" {
			tool = x
		}
	}
	if props, _ := tool.Parameters["properties"].(map[string]any); props["it"] == nil {
		t.Fatalf("the timers' card takes no it: %v", tool.Parameters)
	}
	ctx := context.Background()
	if st, text := tool.Call(ctx, map[string]any{"intent": "CANCEL", "it": true}); st != "refused" || !strings.Contains(text, "nothing is before them") {
		t.Fatalf("nothing rang yet: %s %q", st, text)
	}
	if st, text := tool.Call(ctx, map[string]any{"intent": "QUERY", "it": true}); st != "refused" || !strings.Contains(text, "done on no thing") {
		t.Errorf("CONTROL: a read with it: %s %q", st, text)
	}
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "SET", "minutes": 30, "subject": "the oven"}) // another, set
	homeCall(t, r.k, "home_timers", map[string]any{"intent": "REPEAT", "minutes": 0.01, "subject": "stretch"})
	waitHeard(t, r.v, "stretch")
	for i := 0; ; i++ {
		if e, ok := r.k.Pointing(); ok && e.Class == "timer" && e.Name == "stretch" {
			break
		}
		if i > 50 {
			t.Fatal("the ring drew no attention")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !slices.ContainsFunc(r.k.WorldLines(), func(l string) bool { return strings.HasPrefix(l, "before them: a timer, rang") }) { // unnamed: the task writes it (d29a711)
		t.Errorf("her task's world: %v", r.k.WorldLines())
	}
	if st, text := tool.Call(ctx, map[string]any{"intent": "CANCEL", "it": true}); st != "done" {
		t.Fatalf("cancel it: %s %q", st, text)
	}
	if set := r.k.Timers.Set(); len(set) != 1 || !strings.Contains(set[0], "the oven") {
		t.Fatalf("cancel it left: %v (the oven alone)", set)
	}
	if st, text := tool.Call(ctx, map[string]any{"intent": "CANCEL", "it": true}); st != "refused" || !strings.Contains(text, "is over") {
		t.Errorf("cancelled, it again: %s %q", st, text)
	}
	// cancelled, nothing of it is set: a room touched next is before them, not beside it (Pascal, 2026-12-13)
	r.k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		return Entry{Name: it.ID, Words: "the " + it.ID, Address: it.ID}, nil
	}
	r.k.Point(ctx, Item{Skill: "home", Class: "place", ID: "office"}, ViaRoom)
	if e, _ := r.k.Pointing(); e.ID != "office" {
		t.Errorf("a cancelled alarm kept a touched room beside it: %+v", e)
	}
}

// What is no longer there is not before them any more, whatever skill it is of: its provider says so (an entry's
// There, else its reader again: ErrGone), and her host asks before weighing what is drawn next (adhoc-to-rules T6).
// A cancelled alarm and a deleted contact end; a room still there stays (CONTROL); a reader that cannot tell now
// keeps the touch (CONTROL).
func TestWhatIsNoLongerThereIsNotBeforeThem(t *testing.T) {
	r := newRig(t, tasks.All)
	ctx := context.Background()
	gone := map[string]error{}
	r.k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		if err := gone[it.ID]; err != nil {
			return Entry{}, err
		}
		return Entry{Name: it.ID, Words: "the " + it.ID, Address: it.ID}, nil
	}
	before := func() string {
		r.k.endGone()
		if e, ok := r.k.Pointing(); ok {
			return e.ID
		}
		return ""
	}
	set := true
	r.k.attendTo(Entry{Item: Item{Skill: "timers", Class: "timer", ID: "k7"}, Name: "tea", Address: "7",
		There: func() bool { return set }}, "rang", "the timer itself")
	if got := before(); got != "k7" {
		t.Fatalf("an alarm still set: before them %q", got)
	}
	set = false
	if got := before(); got != "" {
		t.Errorf("a cancelled alarm is still before them (%q)", got)
	}
	for _, c := range []struct {
		name, id string
		err      error
		stays    bool
	}{
		{"a deleted contact", "c1", fmt.Errorf("%w: no book has that contact now", ErrGone), false},
		{"CONTROL: a room still there", "office", nil, true},
		{"CONTROL: a reader that cannot tell", "c2", fmt.Errorf("her plugins are not running"), true},
	} {
		skill, class := "contacts", "person"
		if c.id == "office" {
			skill, class = "home", "place"
		}
		if _, err := r.k.Point(ctx, Item{Skill: skill, Class: class, ID: c.id}, ViaRoom); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		gone[c.id] = c.err
		if got := before(); (got == c.id) != c.stays {
			t.Errorf("%s: before them %q, stays %v", c.name, got, c.stays)
		}
		gone[c.id] = ErrGone // cleared for the next case
		before()
		delete(gone, c.id)
	}
}

// A provider that does not answer in time cannot tell: the touch is kept, and what is drawn next is not held up
// behind it (claudia, step 7's review: a hanging contacts call delayed an alarm's touch). CONTROL: one that answers
// gone in time ends it.
func TestAProviderThatDoesNotAnswerKeepsTheTouch(t *testing.T) {
	old := stillThereFor
	stillThereFor = 50 * time.Millisecond
	defer func() { stillThereFor = old }()
	k := &Core{}
	release := make(chan struct{})
	defer close(release)
	k.Cfg.ReadItem = func(ctx context.Context, it Item) (Entry, error) {
		if it.ID == "slow" {
			<-release // a book that hangs, whatever the context says
		}
		return Entry{}, ErrGone
	}
	start := time.Now()
	if !k.stillThere(Entry{Item: Item{Skill: "contacts", Class: "person", ID: "slow"}}) {
		t.Error("a provider that did not answer ended the touch")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("held up %v", d)
	}
	if k.stillThere(Entry{Item: Item{Skill: "contacts", Class: "person", ID: "c1"}}) {
		t.Error("CONTROL: a contact its book says is gone is still there")
	}
}
