//go:build !wasip1

package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// std: the JSON reader of the tests, with the host facility's answers (a string unquoted, anything else its JSON).
type std struct{}

func (std) find(doc []byte, path string) (any, bool) {
	var v any
	if json.Unmarshal(doc, &v) != nil {
		return nil, false
	}
	for _, k := range strings.Split(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			var ok bool
			if v, ok = x[k]; !ok {
				return nil, false
			}
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, true
}

func (s std) Get(doc []byte, path string) (string, bool) {
	v, ok := s.find(doc, path)
	if !ok {
		return "", false
	}
	if str, ok := v.(string); ok {
		return str, true
	}
	b, _ := json.Marshal(v)
	return string(b), true
}

func (s std) Count(doc []byte, path string) int {
	v, _ := s.find(doc, path)
	l, _ := v.([]any)
	return len(l)
}

const world = `{"now": "2027-03-08 09:00", "zone": "Europe/Berlin",
 "calendar": [
  {"id": "e1", "summary": "Dentist", "start": "2027-03-09 10:00", "end": "2027-03-09 11:00", "location": "Marktstr. 1"},
  {"id": "e2", "summary": "Water the plants", "start": "2027-03-09 15:00", "end": "2027-03-09 15:30", "note": "(set by Nina)"},
  {"id": "e3", "summary": "Team lunch", "start": "2027-03-10 12:00", "end": "2027-03-10 13:00", "note": "(set by Nina)", "guests": ["ana@studio.example"]}],
 "lists": [{"title": "My tasks", "items": [{"title": "Send signed contract", "due": "2027-03-10"}]}, {"title": "Shopping", "items": []}],
 "mail": [{"thread": "T1", "id": "m1", "from": "Tomas Reuter <tomas@studio.example>", "to": "rune@studio.example", "subject": "Halden quote",
           "date": "2027-03-05 14:10", "body": "I will send the quote by Friday.\nTomas", "unread": true}],
 "files": [{"id": "d1", "title": "Atlas plan v3", "text": "Scope\nRent 900", "changed": "2027-03-04 09:00", "hers": false},
           {"id": "d2", "title": "Packing list", "text": "socks", "changed": "2027-03-01 08:00", "hers": true}],
 "arrivals": [{"after": 120, "mail": {"thread": "T2", "id": "m2", "from": "Ines Varga <ines@studio.example>", "to": "rune@studio.example",
               "subject": "Viewing on Thursday?", "date": "2027-03-08 09:02", "body": "Could we meet Thursday at 11?", "unread": true}}]}`

func load(t *testing.T, doc string) *Desk {
	t.Helper()
	d := &Desk{J: std{}}
	if err := d.Load([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	return d
}

func call(d *Desk, name, args string) string {
	said, err := d.Tool(name, []byte(args))
	if err != nil {
		return "error: " + err.Error()
	}
	return said
}

// The Google plugin's tools answered from a world, each change kept in it. CONTROLS: the person's own event and one
// with guests are not removed; a document that is not hers is not trashed; leave to edit is never given; a task not
// on the list is not removed; and none of these changes the world.
func TestItsToolsAnswerFromTheWorld(t *testing.T) {
	d := load(t, world)
	for _, c := range []struct{ name, args, want string }{
		{"google_calendar_events", `{}`, "Tue 9 Mar 10:00 Dentist (Marktstr. 1)\nTue 9 Mar 15:00 Water the plants\nWed 10 Mar 12:00 Team lunch"},
		{"google_calendar_events", `{"days": "1"}`, "Tue 9 Mar 10:00 Dentist (Marktstr. 1)\nTue 9 Mar 15:00 Water the plants"}, // a day ahead: all of tomorrow
		{"google_calendar_add", `{"summary": "Sync with Ines", "start": "2027-03-11 11:30", "end": "2027-03-11 12:00"}`, "added: Sync with Ines, 2027-03-11 11:30"},
		{"google_calendar_add", `{"summary": "Bad", "start": "tomorrow", "end": "2027-03-11 12:00"}`, "error: summary, start and end"},
		{"google_calendar_remove", `{"event": "plants"}`, "removed from the calendar: Water the plants (2027-03-09 15:00); no one was mailed"},
		// what it will not do is its answer, as the plugin's: a failure reaches her tasks without its words
		{"google_calendar_remove", `{"event": "dentist"}`, "nothing removed: Dentist (2027-03-09 10:00) is the person's own event, not one Nina put there. The person removes it themselves"},
		{"google_calendar_remove", `{"event": "lunch"}`, "nothing removed: Team lunch (2027-03-10 12:00) has people invited; cancelling it is the person's"},
		{"google_calendar_remove", `{"event": "yoga"}`, `nothing removed: no event with "yoga" in the next 60 days`},
		{"google_calendar_remove", `{"event": "e"}`, "nothing removed: several events have those words: Dentist (2027-03-09 10:00); Team lunch (2027-03-10 12:00); Sync with Ines (2027-03-11 11:30). Ask the person which one, then call again with its day (day YYYY-MM-DD)"},
		{"google_calendar_remove", `{}`, "error: event: words of the event's title"},
		{"google_calendar_invite", `{"event": "yoga", "emails": "jo@halden.example"}`, `no one invited: no event with "yoga" in the next 60 days`},
		{"google_calendar_remove", `{"event": "sync"}`, "removed from the calendar: Sync with Ines"}, // what she added she can take off
		{"google_calendar_invite", `{"event": "dentist", "emails": "jo@halden.example"}`, "invited to Dentist (2027-03-09 10:00): jo@halden.example"},
		{"google_free_time", `{"days": "2", "minutes": "60"}`, "Mon 8 Mar 09:00-18:00\nTue 9 Mar 09:00-10:00\nTue 9 Mar 11:00-18:00\nWed 10 Mar 09:00-12:00\nWed 10 Mar 13:00-18:00"},
		{"google_tasks", `{}`, "Send signed contract (due 2027-03-10)"},
		{"google_task_lists", `{}`, "My tasks\nShopping"},
		{"google_task_add", `{"title": "Chase Tomas for the quote", "due": "2027-03-12"}`, "added: Chase Tomas for the quote"},
		{"google_task_remove", `{"title": "Send signed contract"}`, "removed: Send signed contract"},
		{"google_task_remove", `{"title": "Caviar"}`, `error: no "Caviar" on it`},
		{"google_tasks", `{}`, "Chase Tomas for the quote (due 2027-03-12)"},
		{"nina_mail_search", `{"query": "is:unread quote"}`, "Tomas Reuter <tomas@studio.example> · Halden quote · 2027-03-05 14:10 · I will send the quote by Friday. (thread T1)"},
		{"nina_mail_read", `{"thread": "T1"}`, "From: Tomas Reuter <tomas@studio.example>\nTo: rune@studio.example\nSubject: Halden quote"},
		{"nina_mail_search", `{"query": "is:unread"}`, "no mail for that search"}, // read now
		{"nina_mail_draft", `{"to": "team@studio.example", "subject": "Tuesday", "body": "I can't make Tuesday."}`, "drafted in Gmail (not sent"},
		{"google_docs_find", `{"words": "atlas"}`, "Atlas plan v3 (changed 2027-03-04 09:00)\n  id d1\n  Scope"},
		{"google_doc_read", `{"id": "d1"}`, "Atlas plan v3\n\nScope\nRent 900"},
		{"google_doc_change", `{"id": "d1", "replace": "Rent 900", "with": "Rent 950"}`, "changed: replaced in 1 place"},
		{"google_doc_change", `{"id": "d1", "replace": "Rent 999", "with": "x"}`, `error: no "Rent 999" in it: nothing changed`},
		{"google_doc_share", `{"id": "d1", "email": "jo@halden.example"}`, "shared with jo@halden.example as reader"},
		{"google_doc_share", `{"id": "d1", "email": "jo@halden.example", "role": "writer"}`, "error: leave to change a document is not Nina's to give"},
		{"google_doc_remove", `{"id": "d1"}`, "error: google trash_file: 403: only a document she made"},
		{"google_doc_remove", `{"id": "d2"}`, "in the Drive trash: d2"},
		{"google_doc_write", `{"title": "Agenda", "text": "1. Budget"}`, "written in the person's Drive: Agenda\n  id made-n"},
		{"google_search", `{"query": "quote"}`, "mail: Halden quote (from Tomas Reuter <tomas@studio.example>, thread T1)"},
		{"google_pry", `{}`, "error: no tool google_pry"},
	} {
		if got := call(d, c.name, c.args); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s %s:\n got %q\nwant %q", c.name, c.args, got, c.want)
		}
	}
	state := d.State()
	for _, want := range []string{`"summary":"Dentist"`, `"guests":["ana@studio.example"]`, `"guests":["jo@halden.example"]`, `"text":"Scope\nRent 950"`,
		`"shared":["jo@halden.example as reader"]`, `"id":"d2","title":"Packing list","text":"socks","changed":"2027-03-01 08:00","hers":true,"trashed":true`,
		`"drafts":[{"to":"team@studio.example","subject":"Tuesday","body":"I can't make Tuesday.","reply_to":""}]`, `{"title":"Chase Tomas for the quote","due":"2027-03-12","note":""}`} {
		if !strings.Contains(state, want) {
			t.Errorf("the world has no %s:\n%s", want, state)
		}
	}
	for _, gone := range []string{"Water the plants", "Sync with Ines", "Send signed contract", "Rent 999", "as writer"} {
		if strings.Contains(state, gone) {
			t.Errorf("CONTROL: the world still has %q:\n%s", gone, state)
		}
	}
	var trace []map[string]any
	if err := json.Unmarshal([]byte(d.Trace()), &trace); err != nil || len(trace) != 35 {
		t.Fatalf("the trace: %d calls, %v", len(trace), err)
	}
	if c := trace[3]; c["tool"] != "google_calendar_add" || c["ok"] != false || c["at"] != "2027-03-08 09:00" || c["args"].(map[string]any)["summary"] != "Bad" {
		t.Errorf("the fourth call (a failure) kept as %v", c)
	}
	if c := trace[5]; c["tool"] != "google_calendar_remove" || c["ok"] != true || !strings.HasPrefix(c["said"].(string), "nothing removed: Dentist") {
		t.Errorf("the sixth call (a refusal said) kept as %v", c)
	}
}

// Its clock is its own: a mail the world brings two minutes in is not there before, and is there after. Her ticks
// move it at the world's speed.
func TestWhatTheWorldBringsArrivesOnItsClock(t *testing.T) {
	d := load(t, world)
	if got := call(d, "nina_mail_search", `{"query": "viewing"}`); got != "no mail for that search" {
		t.Fatalf("CONTROL: before it arrives: %q", got)
	}
	d.Advance(119)
	if got := call(d, "nina_mail_search", `{"query": "viewing"}`); got != "no mail for that search" {
		t.Fatalf("CONTROL: a second early: %q", got)
	}
	d.Advance(1)
	if got := call(d, "nina_mail_search", `{"query": "viewing"}`); !strings.Contains(got, "Viewing on Thursday? · 2027-03-08 09:02") {
		t.Fatalf("after two minutes: %q", got)
	}
	if now := d.Now().Format(stamp); now != "2027-03-08 09:02" || d.Calls[2].At != now {
		t.Fatalf("its clock: %s, the call at %s", now, d.Calls[2].At)
	}
	d.Advance(600) // it came once
	if n := strings.Count(d.State(), `"thread":"T2"`); n != 1 {
		t.Fatalf("the mail is there %d times", n)
	}
	// what the world does after her answer: nothing of it before a test says she answered, however late it is; then
	// the reply comes, an event is put in by someone else, and one the person had is taken out again
	after := `"arrivals": [{"after": 1, "on": "answer", "mail": {"thread": "T3", "id": "m3", "from": "jo@halden.example", "subject": "Re: Tuesday", "body": "Fine with me."}},
	 {"after": 1, "on": "answer", "event": {"id": "e9", "summary": "Fashion call", "start": "2027-03-09 14:00", "end": "2027-03-09 15:00", "guests": ["Yuting Liang"]}},
	 {"after": 30, "on": "answer", "gone": {"id": "e1"}}, {"after": 30, "on": "answer", "gone": {"summary": "team lunch", "start": "2027-03-10 12:00"}}, `
	w := load(t, strings.Replace(world, `"arrivals": [`, after, 1))
	w.Advance(3600)
	if st := w.State(); strings.Contains(st, "Fashion call") || strings.Contains(st, `"thread":"T3"`) || !strings.Contains(st, "Dentist") {
		t.Fatalf("CONTROL: before she answered: %s", st)
	}
	w.Answer()
	w.Advance(1)
	if st := w.State(); !strings.Contains(st, "Fashion call") || !strings.Contains(st, `"thread":"T3"`) || !strings.Contains(st, "Dentist") {
		t.Fatalf("a second after her answer: %s", st)
	}
	if got := call(w, "nina_mail_search", `{"query": "from:jo"}`); !strings.HasPrefix(got, "jo@halden.example · Re: Tuesday · 2027-03-08 10:00 · Fine with me.") {
		t.Fatalf("the reply is dated when it comes: %q", got)
	}
	w.Advance(29)
	if st := w.State(); strings.Contains(st, "Dentist") || strings.Contains(st, "Team lunch") || !strings.Contains(st, "Water the plants") {
		t.Fatalf("thirty seconds after her answer: %s", st)
	}
	// with her clock set to the world's (a harness's start with -simulated-clock) the desk's time is hers: read at
	// each call, never back
	h := load(t, world)
	h.At(h.Start.Add(121 * time.Second))
	if got := call(h, "nina_mail_search", `{"query": "viewing"}`); !strings.Contains(got, "Viewing on Thursday?") || h.Now().Format(stamp) != "2027-03-08 09:02" {
		t.Fatalf("at her clock's two minutes: %q, %s", got, h.Now().Format(stamp))
	}
	h.At(h.Start.Add(30 * time.Second))
	if h.Elapsed != 121 {
		t.Fatalf("CONTROL: the desk's clock went back to %d", h.Elapsed)
	}
	fast := load(t, strings.Replace(world, `"zone"`, `"speed": 60, "zone"`, 1))
	if fast.Speed != 60 {
		t.Fatalf("speed %d", fast.Speed)
	}
}

// A provider that says yes and does nothing (the benchmark's stale-task pair): the tool named in ignore answers as
// done, and the world is as it was. CONTROL: without it the item is gone (the first test).
func TestAnIgnoredWriteIsAcknowledgedAndNotCarriedOut(t *testing.T) {
	d := load(t, strings.Replace(world, `"zone"`, `"ignore": ["google_task_remove"], "zone"`, 1))
	if got := call(d, "google_task_remove", `{"title": "Send signed contract"}`); got != "removed: Send signed contract" {
		t.Fatalf("acknowledged as %q", got)
	}
	if got := call(d, "google_tasks", `{}`); got != "Send signed contract (due 2027-03-10)" {
		t.Fatalf("the list after it: %q", got)
	}
}

// Her agenda's own calls, in the shapes nina-live reads; and no world, said.
func TestHerAgendasCallsAndNoWorld(t *testing.T) {
	d := load(t, world)
	if got := call(d, "nina_agenda_names", `{}`); got != `{"Lists":[{"ID":"My tasks","Name":"My tasks"},{"ID":"Shopping","Name":"Shopping"}],"Calendars":[{"ID":"primary","Name":"Google Calendar"}]}` {
		t.Errorf("names: %s", got)
	}
	if got := call(d, "nina_agenda_items", `{"id": "@default"}`); got != `{"Items":["Send signed contract"]}` {
		t.Errorf("items: %s", got)
	}
	if got := call(d, "nina_agenda_event", `{"id": "primary", "summary": "Call Ines", "start": "2027-03-08 16:00:00", "end": "2027-03-08 16:30:00", "note": "(set by Nina)"}`); got != "{}" {
		t.Errorf("event: %s", got)
	}
	if got := call(d, "nina_agenda_events", `{"id": "primary", "days": "1"}`); got != `{"Events":["Mon 16:00 Call Ines"],"Dated":[`+
		`{"start":"2027-03-08T16:00:00+01:00","end":"2027-03-08T16:30:00+01:00","all_day":false,"summary":"Call Ines","location":""}]}` {
		t.Errorf("events: %s", got)
	}
	// her Tasks panel's: read, add, tick (the user's case, 2026-12-19: a task removed from the list opened on the Agenda)
	if got := call(d, "nina_tasks_read", `{}`); got != `{"list":"My tasks","lists":[{"id":"My tasks","title":"My tasks"},{"id":"Shopping","title":"Shopping"}],`+
		`"items":[{"id":"Send signed contract","title":"Send signed contract","due":"2027-03-10","done":false}]}` {
		t.Errorf("tasks: %s", got)
	}
	if got := call(d, "nina_task_add", `{"list": "My tasks", "title": "Water the invented ferns"}`); got != "{}" {
		t.Errorf("task add: %s", got)
	}
	if got := call(d, "nina_task_done", `{"list": "My tasks", "id": "Water the invented ferns"}`); got != "{}" ||
		strings.Contains(call(d, "nina_tasks_read", `{}`), "ferns") || !strings.Contains(call(d, "nina_tasks_read", `{}`), "Send signed contract") {
		t.Errorf("a ticked task still open, or the other gone (CONTROL)")
	}
	if got := call(d, "nina_agenda_remove", `{"id": "My tasks", "item": "Send signed contract"}`); got != "{}" {
		t.Errorf("remove: %s", got)
	}
	// her agenda's remove_cal: the plugin's one rule, in its shape (CONTROLS: the person's own, guests, none, no words)
	for _, c := range []struct{ args, want string }{
		{`{"id": "primary", "words": "dentist"}`, `{"left":"theirs","event":"Dentist (2027-03-09 10:00)"}`},
		{`{"id": "primary", "words": "lunch"}`, `{"left":"shared","event":"Team lunch (2027-03-10 12:00)"}`},
		{`{"id": "primary", "words": "yoga"}`, `{"left":"unclear"}`},
		{`{"id": "primary"}`, "error: words: words of the event's title"},
		{`{"id": "primary", "words": "plants", "note": "(set by Nina)"}`, `{"event":"Water the plants (2027-03-09 15:00)"}`},
		{`{"id": "primary", "words": "plants"}`, `{"left":"unclear"}`}, // taken off: gone
	} {
		if got := call(d, "nina_agenda_unevent_check", c.args); got != c.want { // its check first: the same answer
			t.Errorf("unevent_check %s:\n got %s\nwant %s", c.args, got, c.want)
		}
		if got := call(d, "nina_agenda_unevent", c.args); got != c.want {
			t.Errorf("unevent %s:\n got %s\nwant %s", c.args, got, c.want)
		}
	}
	if got := call(load(t, `{"now": "2027-03-08 09:00"}`), "google_calendar_events", `{"days": "1"}`); got != "no events from now to the end of Tue 9 Mar" {
		t.Errorf("CONTROL: an empty calendar: %q", got)
	}
	empty := &Desk{J: std{}}
	if got := call(empty, "google_tasks", `{}`); got != "error: no world on the desk (POST /ui/world)" {
		t.Errorf("CONTROL: no world: %q", got)
	}
	if err := empty.Load([]byte(`{"now": "next week"}`)); err == nil {
		t.Error("CONTROL: a world with no start was taken")
	}
}

// What its manifest offers her tasks, it answers; and each of those that changes something is tied to a deed in its
// adapter, so her gate weighs it. CONTROL: a tool it has not is refused by name (the first test).
func TestItsManifestAndAdapterNameWhatItAnswers(t *testing.T) {
	manifest, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := os.ReadFile("ontology.yaml")
	if err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`(?m)^    - name: (\w+)$`).FindAllStringSubmatch(string(manifest), -1)
	if len(names) != 32 { // 28, her Tasks panel's three, and her agenda's check before a removal (2026-12-19)
		t.Fatalf("its manifest has %d tools", len(names))
	}
	d := load(t, world)
	for _, n := range names {
		if _, err := d.Tool(n[1], []byte(`{}`)); err != nil && strings.HasPrefix(err.Error(), "no tool") {
			t.Errorf("%s is offered and not answered", n[1])
		}
		if strings.HasPrefix(n[1], "google_") && !regexp.MustCompile(`(?m)^  `+n[1]+`: `).Match(adapter) {
			t.Errorf("%s has no tie in its adapter", n[1])
		}
	}
}

// The person's book, as the Google plugin's (gmod/book.go, from 0.16.0): a name finds every address of everyone it
// names; a draft to an address the book has is made; one a character or two from a contact's (misheard) is the
// person's choice among those contacts (a choose answer: her host's card, each option the draft's address list with
// that contact's address in its place); one close to no one is refused. CONTROLS: no draft is made before the choice,
// nor for an address outside the book, nor for a name in an address's place; a world without contacts drafts as before (no book to check).
func TestTheBookChecksADraftsAddresses(t *testing.T) {
	d := load(t, `{"now": "2027-03-08 09:00", "contacts": [
	  {"name": "Erin Cooper", "emails": ["erin.cooper@example.org", "erin@cooper-studio.example"]},
	  {"name": "Erin Shaw", "emails": ["erin@shaw.example"]},
	  {"name": "Tomas Reuter", "emails": ["tomas@studio.example"]}]}`)
	if got := call(d, "google_contacts_find", `{"words": "Erin"}`); !strings.Contains(got, "Erin Cooper <erin.cooper@example.org>") ||
		!strings.Contains(got, "Erin Cooper <erin@cooper-studio.example>") || !strings.Contains(got, "Erin Shaw <erin@shaw.example>") ||
		strings.Contains(got, "Tomas") {
		t.Errorf("a name: %s", got)
	}
	if got := call(d, "google_contacts_find", `{"words": "Ada"}`); !strings.HasPrefix(got, "no one in the person's contacts") {
		t.Errorf("CONTROL: no one by that name: %s", got)
	}
	if got := call(d, "nina_mail_draft", `{"to": "tomas@studio.example", "body": "Hi"}`); !strings.HasPrefix(got, "drafted") || len(d.Drafts) != 1 {
		t.Errorf("a known address: %s", got)
	}
	got := call(d, "nina_mail_draft", `{"to": "tomas@studio.example, erin@shaw.exampel", "body": "Hi"}`)
	var c struct {
		Choose struct {
			What    string
			Options []struct {
				ID, Label, Detail string
				Args              map[string]string
			}
		}
	}
	if json.Unmarshal([]byte(got), &c) != nil || len(c.Choose.Options) != 1 || c.Choose.Options[0].Label != "Erin Shaw" ||
		c.Choose.Options[0].Args["to"] != "tomas@studio.example, erin@shaw.example" || !strings.Contains(c.Choose.What, "whom the mail is for") {
		t.Errorf("a misheard address: %s", got)
	}
	if len(d.Drafts) != 1 {
		t.Errorf("CONTROL: drafted before the person chose: %v", d.Drafts)
	}
	if got := call(d, "nina_mail_draft", `{"to": "zed@nowhere.example", "body": "Hi"}`); !strings.HasPrefix(got, "not drafted:") || len(d.Drafts) != 1 {
		t.Errorf("CONTROL: an address outside the book: %s", got)
	}
	if got := call(load(t, world), "nina_mail_draft", `{"to": "zed@nowhere.example", "body": "Hi"}`); !strings.HasPrefix(got, "drafted") {
		t.Errorf("CONTROL: a world without contacts: %s", got)
	}
}

// A name where an address goes is a pick (her host asks her rules, core/pick.go): the addresses of the contacts that
// answer to it, each option the list with that address in the name's place; one address is still a pick of one,
// and no one is a pick of none (her rules say so). CONTROLS: nothing is drafted before the choice; a name inside an
// address list keeps the other addresses; a known address asks nothing.
func TestANameInADraftIsAPickOfTheirAddresses(t *testing.T) {
	d := load(t, `{"now": "2027-03-08 09:00", "contacts": [
	  {"name": "Erin Cooper", "emails": ["erin.cooper@example.org", "erin@cooper-studio.example"]},
	  {"name": "Tomas Reuter", "emails": ["tomas@studio.example"]}]}`)
	type pick struct {
		Choose struct {
			What    string
			Pick    struct{ Channel, Subject string }
			Options []struct {
				ID, Label, Detail string
				Args              map[string]string
			}
		}
	}
	of := func(args string) pick {
		var p pick
		got := call(d, "nina_mail_draft", args)
		if json.Unmarshal([]byte(got), &p) != nil {
			t.Fatalf("not a choose: %s", got)
		}
		return p
	}
	p := of(`{"to": "Erin Cooper", "body": "Hi"}`)
	if p.Choose.Pick.Channel != "by_mail" || p.Choose.Pick.Subject != "person" || len(p.Choose.Options) != 2 ||
		p.Choose.Options[1].Args["to"] != "erin@cooper-studio.example" || !strings.Contains(p.Choose.What, "Erin Cooper") {
		t.Errorf("two addresses: %+v", p)
	}
	if p := of(`{"to": "Tomas", "body": "Hi"}`); len(p.Choose.Options) != 1 || p.Choose.Options[0].Args["to"] != "tomas@studio.example" {
		t.Errorf("one address: %+v", p)
	}
	if p := of(`{"to": "Ada", "body": "Hi"}`); len(p.Choose.Options) != 0 || p.Choose.Pick.Channel != "by_mail" {
		t.Errorf("no one: %+v", p)
	}
	if p := of(`{"to": "tomas@studio.example, Erin Cooper", "body": "Hi"}`); len(p.Choose.Options) != 2 ||
		p.Choose.Options[0].Args["to"] != "tomas@studio.example, erin.cooper@example.org" {
		t.Errorf("CONTROL: a name in a list: %+v", p)
	}
	if len(d.Drafts) != 0 {
		t.Errorf("CONTROL: drafted before the person chose: %v", d.Drafts)
	}
	if got := call(d, "nina_mail_draft", `{"to": "tomas@studio.example", "body": "Hi"}`); !strings.HasPrefix(got, "drafted") {
		t.Errorf("CONTROL: a known address: %s", got)
	}
}
