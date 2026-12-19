// The invented desk itself: a world of one person's calendar, task lists, mail and documents, the Google plugin's
// tools answered from it, every call kept, and a clock of its own. No build tag: main.go is the module's glue, and
// desk_test.go runs this natively. No encoding/json, fmt or os (../../../wasmplug/ABI.md): a document is read through
// the host's json facility (JSON), and what it says is built as text.
package main

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // its world's zone in a module (wasip1 has no zone files): her agenda's dated events
)

// JSON reads a value of a document by its path (a.b.3.c; a string unquoted, anything else its JSON; ok false when
// it is not there) and counts an array's members: the host's json facility in the module, encoding/json in tests.
type JSON interface {
	Get(doc []byte, path string) (string, bool)
	Count(doc []byte, path string) int
}

// Mark is on every event she puts in a calendar (nina-live agenda.Mark, the Google plugin's gmod.Mark).
const Mark = "(set by Nina)"

const (
	stamp = "2006-01-02 15:04" // a time of the world: local, no zone (the world says its zone in words)
	day   = "2006-01-02"
)

type Event struct {
	ID, Summary, Start, End, Note, Location string
	Guests                                  []string
}

type Item struct{ Title, Due, Note string }

type List struct {
	Title string
	Items []Item
}

type Mail struct {
	Thread, ID, From, To, Subject, Date, Body string
	Unread                                    bool
}

type File struct {
	ID, Title, Text, Changed string
	Hers, Trashed            bool
	Shared                   []string // "address as role"
}

type Draft struct{ To, Subject, Body, ReplyTo string }

// Contact is one address of one of the person's people (a person with two addresses: two contacts, one name), as the
// Google plugin's book has them (gmod/book.go).
type Contact struct{ Name, Address string }

// Arrival is something the world does while she works: a mail comes, an event is put in the calendar by someone
// else, or one is taken out of it (Gone: its id, or its title and start for one she made herself). After seconds
// from the world's start, or (On "answer") from the moment a test says she has answered the person: the reply to
// what she reported, the invitee who declines.
type Arrival struct {
	After int64
	On    string
	Mail  *Mail
	Event *Event
	Gone  *Event
	Came  bool
}

// Call is one tool call as it was made: when (the desk's clock), its arguments as they came, what was answered.
type Call struct {
	At, Tool, Args, Said string
	OK                   bool
}

type Desk struct {
	J        JSON
	Loaded   bool
	Zone     string
	Start    time.Time // the world's own start
	Speed    int64     // the desk's seconds for one of hers
	Elapsed  int64     // the desk's seconds since its start
	Calendar []Event
	Lists    []List
	Mails    []Mail
	Files    []File
	Drafts   []Draft
	Contacts []Contact // the person's book: every address a mail, an invitation or a share goes to is one of these
	Arrivals []Arrival
	Ignore   map[string]bool // tools acknowledged and not carried out (a provider that says yes and does nothing)
	Calls    []Call
	Answered int64 // the desk's second at which she answered (Answer), -1: not yet
	Hers     bool  // her own clock was set to the world's start and is read for the time (main.go): one clock
	made     int
}

func (d *Desk) Now() time.Time { return d.Start.Add(time.Duration(d.Elapsed) * time.Second) }

// Advance moves the desk's clock by its own seconds; what was to arrive by then has arrived.
func (d *Desk) Advance(seconds int64) {
	if !d.Loaded || seconds <= 0 {
		return
	}
	d.to(d.Elapsed + seconds)
}

// At puts the desk's clock at now, a time as the world writes its own (plain, no zone): her clock's, when the desk
// has set hers to its world's start (Hers), so the two are one clock. It never goes back.
func (d *Desk) At(now time.Time) {
	if d.Loaded {
		d.to(int64(now.Sub(d.Start) / time.Second))
	}
}

func (d *Desk) to(elapsed int64) {
	if elapsed <= d.Elapsed {
		return
	}
	d.Elapsed = elapsed
	for i := range d.Arrivals {
		a := &d.Arrivals[i]
		from := int64(0)
		if a.On == "answer" {
			if d.Answered < 0 {
				continue
			}
			from = d.Answered
		}
		if a.Came || from+a.After > d.Elapsed {
			continue
		}
		a.Came = true
		if a.Mail != nil {
			m := *a.Mail
			if m.Date == "" { // it is dated when it comes
				m.Date = d.Now().Format(stamp)
			}
			d.Mails = append(d.Mails, m)
		}
		if a.Event != nil {
			d.Calendar = append(d.Calendar, *a.Event)
		}
		if g := a.Gone; g != nil {
			for k, e := range d.Calendar {
				if (g.ID != "" && e.ID == g.ID) || (g.ID == "" && strings.EqualFold(e.Summary, g.Summary) && e.Start == g.Start) {
					d.Calendar = append(d.Calendar[:k], d.Calendar[k+1:]...)
					break
				}
			}
		}
	}
}

// Answer: she has answered the person (a test says so: the desk cannot hear her). What the world does after her
// answer counts from now.
func (d *Desk) Answer() {
	if d.Loaded && d.Answered < 0 {
		d.Answered = d.Elapsed
	}
}

// Load takes a world (README.md says its form). Everything of the world before is gone: its calls, its clock.
func (d *Desk) Load(doc []byte) error {
	s := func(p string) string { v, _ := d.J.Get(doc, p); return v }
	at, err := time.Parse(stamp, s("now"))
	if err != nil {
		return errors.New("now: the world's start, " + strconv.Quote(stamp))
	}
	*d = Desk{J: d.J, Loaded: true, Zone: s("zone"), Start: at, Speed: 1, Ignore: map[string]bool{}, Answered: -1}
	if n, err := strconv.ParseInt(s("speed"), 10, 64); err == nil && n > 0 {
		d.Speed = n
	}
	// each record is taken out of the world once and read by itself: a world of hundreds of events and mails is
	// then read in the time of its size, not of its size times its fields
	sub := func(of []byte, p string) []byte { v, _ := d.J.Get(of, p); return []byte(v) }
	event := func(r []byte) Event {
		g := func(k string) string { v, _ := d.J.Get(r, k); return v }
		e := Event{ID: g("id"), Summary: g("summary"), Start: g("start"), End: g("end"), Note: g("note"), Location: g("location")}
		for k := 0; k < d.J.Count(r, "guests"); k++ {
			e.Guests = append(e.Guests, g("guests."+strconv.Itoa(k)))
		}
		return e
	}
	mail := func(r []byte) Mail {
		g := func(k string) string { v, _ := d.J.Get(r, k); return v }
		return Mail{Thread: g("thread"), ID: g("id"), From: g("from"), To: g("to"), Subject: g("subject"), Date: g("date"), Body: g("body"), Unread: g("unread") == "true"}
	}
	for k := 0; k < d.J.Count(doc, "calendar"); k++ {
		d.Calendar = append(d.Calendar, event(sub(doc, "calendar."+strconv.Itoa(k))))
	}
	for k := 0; k < d.J.Count(doc, "lists"); k++ {
		r := sub(doc, "lists."+strconv.Itoa(k))
		g := func(k string) string { v, _ := d.J.Get(r, k); return v }
		l := List{Title: g("title")}
		for m := 0; m < d.J.Count(r, "items"); m++ {
			q := "items." + strconv.Itoa(m)
			l.Items = append(l.Items, Item{Title: g(q + ".title"), Due: g(q + ".due"), Note: g(q + ".note")})
		}
		d.Lists = append(d.Lists, l)
	}
	for k := 0; k < d.J.Count(doc, "mail"); k++ {
		d.Mails = append(d.Mails, mail(sub(doc, "mail."+strconv.Itoa(k))))
	}
	for k := 0; k < d.J.Count(doc, "contacts"); k++ { // {name, emails: [...]}: one contact per address
		r := sub(doc, "contacts."+strconv.Itoa(k))
		name, _ := d.J.Get(r, "name")
		for m := 0; m < d.J.Count(r, "emails"); m++ {
			a, _ := d.J.Get(r, "emails."+strconv.Itoa(m))
			d.Contacts = append(d.Contacts, Contact{name, a})
		}
	}
	for k := 0; k < d.J.Count(doc, "files"); k++ {
		r := sub(doc, "files."+strconv.Itoa(k))
		g := func(k string) string { v, _ := d.J.Get(r, k); return v }
		d.Files = append(d.Files, File{ID: g("id"), Title: g("title"), Text: g("text"), Changed: g("changed"), Hers: g("hers") == "true"})
	}
	for k := 0; k < d.J.Count(doc, "arrivals"); k++ {
		r := sub(doc, "arrivals."+strconv.Itoa(k))
		g := func(k string) string { v, _ := d.J.Get(r, k); return v }
		a := Arrival{On: g("on")}
		a.After, _ = strconv.ParseInt(g("after"), 10, 64)
		if _, ok := d.J.Get(r, "mail.id"); ok {
			m := mail(sub(r, "mail"))
			a.Mail = &m
		}
		if _, ok := d.J.Get(r, "event.id"); ok {
			e := event(sub(r, "event"))
			a.Event = &e
		}
		if _, ok := d.J.Get(r, "gone"); ok {
			e := event(sub(r, "gone"))
			a.Gone = &e
		}
		d.Arrivals = append(d.Arrivals, a)
	}
	for k := 0; k < d.J.Count(doc, "ignore"); k++ {
		d.Ignore[s("ignore."+strconv.Itoa(k))] = true
	}
	return nil
}

// Tool answers one of the Google plugin's tools from the world and keeps the call.
func (d *Desk) Tool(name string, args []byte) (string, error) {
	if !d.Loaded {
		return "", errors.New("no world on the desk (POST /ui/world)")
	}
	said, err := d.tool(name, func(k string) string { v, _ := d.J.Get(args, k); return v })
	c := Call{At: d.Now().Format(stamp), Tool: name, Args: string(args), Said: said, OK: err == nil}
	if err != nil {
		c.Said = err.Error()
	}
	d.Calls = append(d.Calls, c)
	return said, err
}

func has(s, words string) bool {
	s = strings.ToLower(s)
	for _, w := range strings.Fields(strings.ToLower(words)) {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func num(s string, def, lo, hi int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		n = def
	}
	return max(lo, min(n, hi))
}

// id: an id for what she makes on the desk ("made-e1"), never one the world came with.
func (d *Desk) id(prefix string) string {
	d.made++
	return "made-" + prefix + strconv.Itoa(d.made)
}

// through: where "days ahead" ends, as the Google plugin has it (gmod through): the end of the day that is days
// after now's, so the rest of today and each of those days whole.
func (d *Desk) through(days int) time.Time {
	now := d.Now()
	return time.Date(now.Year(), now.Month(), now.Day()+days+1, 0, 0, 0, 0, time.UTC)
}

// ahead: the calendar's events from now to end, in the order they begin.
func (d *Desk) ahead(end time.Time) []Event {
	now := d.Now()
	var out []Event
	for _, e := range d.Calendar {
		if t, err := time.Parse(stamp, e.End); err == nil && t.After(now) {
			if s, err := time.Parse(stamp, e.Start); err == nil && s.Before(end) {
				out = append(out, e)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func (d *Desk) list(name string) (*List, error) {
	if len(d.Lists) == 0 {
		return nil, errors.New("no task list")
	}
	if name == "" || name == "@default" {
		return &d.Lists[0], nil
	}
	for i := range d.Lists {
		if strings.EqualFold(d.Lists[i].Title, name) {
			return &d.Lists[i], nil
		}
	}
	return nil, errors.New("no list " + strconv.Quote(name))
}

func (d *Desk) file(id string) (*File, error) {
	for i := range d.Files {
		if d.Files[i].ID == id && !d.Files[i].Trashed {
			return &d.Files[i], nil
		}
	}
	return nil, errors.New("no document " + strconv.Quote(id))
}

// one: the one event of the next 60 days whose title has the words (on the day, when given), as the Google plugin
// finds it; or why there is not one, in the plugin's words. That is the tool's answer, not a failure: a failure
// reaches her tasks without its words.
func (d *Desk) one(words, on string) (int, string) {
	found := d.found(words, on)
	switch len(found) {
	case 0:
		return 0, "no event with " + strconv.Quote(words) + " in the next 60 days"
	case 1:
		return found[0], ""
	}
	var l []string
	for _, i := range found {
		l = append(l, d.Calendar[i].Summary+" ("+d.Calendar[i].Start+")")
	}
	return 0, "several events have those words: " + strings.Join(l, "; ") + ". Ask the person which one, then call again with its day (day YYYY-MM-DD)"
}

// found: the events of the next 60 days whose title has the words (on the day, when given), by their place in the
// calendar, in the order they begin.
func (d *Desk) found(words, on string) []int {
	var found []int
	now, end := d.Now(), d.Now().Add(60*24*time.Hour)
	for i, e := range d.Calendar {
		st, err1 := time.Parse(stamp, e.Start)
		en, err2 := time.Parse(stamp, e.End)
		if err1 == nil && err2 == nil && en.After(now) && st.Before(end) && has(e.Summary, words) && (on == "" || strings.HasPrefix(e.Start, on)) {
			found = append(found, i)
		}
	}
	sort.SliceStable(found, func(a, b int) bool { return d.Calendar[found[a]].Start < d.Calendar[found[b]].Start })
	return found
}

// named: every word of the query is one of the name's words (case aside), as the book's Find (no near words here).
func named(name, words string) bool {
	ns := strings.Fields(strings.ToLower(name))
	for _, w := range strings.Fields(strings.ToLower(words)) {
		found := false
		for _, n := range ns {
			found = found || n == w
		}
		if !found {
			return false
		}
	}
	return words != ""
}

// meant: the contacts an address not in the book is close to (two characters or fewer apart: a misheard address).
func (d *Desk) meant(a string) []Contact {
	var out []Contact
	for _, c := range d.Contacts {
		if x := apart(strings.ToLower(a), strings.ToLower(c.Address)); x > 0 && x <= 2 {
			out = append(out, c)
		}
	}
	return out
}

// apart: the edit distance of two words.
func apart(a, b string) int {
	p := make([]int, len(b)+1)
	for j := range p {
		p[j] = j
	}
	for i := 1; i <= len(a); i++ {
		q := make([]int, len(b)+1)
		q[0] = i
		for j := 1; j <= len(b); j++ {
			c := 1
			if a[i-1] == b[j-1] {
				c = 0
			}
			q[j] = min(p[j]+1, q[j-1]+1, p[j-1]+c)
		}
		p = q
	}
	return p[len(b)]
}

// check: the addresses a deed goes to against the book, as the Google plugin's (gmod/book.go choose and verdict): one not
// in it and close to none, refused (no); the first close to contacts, the person's choice among them (a choose answer
// for her host's card: each option the address list with that contact's address in its place); all known: "", "".
func (d *Desk) check(as []string, arg, what string) (choose, no string) {
	known := func(a string) bool {
		for _, c := range d.Contacts {
			if strings.EqualFold(c.Address, a) {
				return true
			}
		}
		return false
	}
	at := -1
	for i, a := range as {
		if known(a) {
			continue
		}
		if len(d.meant(a)) == 0 {
			return "", quote(a) + " is not in the person's contacts: she sends to no one outside them (the person adds them to their Google contacts first). Nothing was sent."
		}
		if at < 0 {
			at = i
		}
	}
	if at < 0 {
		return "", ""
	}
	var opts []string
	for k, c := range d.meant(as[at]) {
		list := append([]string(nil), as...)
		list[at] = c.Address
		opts = append(opts, `{"id":`+quote("g-"+strconv.Itoa(k+1))+`,"label":`+quote(or(c.Name, c.Address))+`,"detail":`+quote(c.Address)+
			`,"args":{`+quote(arg)+`:`+quote(strings.Join(list, ", "))+`}}`)
	}
	return `{"choose":{"options":[` + strings.Join(opts, ",") + `],"what":` + quote(what+": "+strconv.Quote(as[at])+" is not in the person's contacts; which of them did they mean") + `}}`, ""
}

// pick: a name in a list of addresses, as the Google plugin's (gmod/book.go pick): the addresses of the contacts
// that answer to it, as a choose answer that says pick (her host asks her rules: several, the person chooses on a
// card; one, it is taken; none, she says so). Each option is the list with that address in the name's place.
func (d *Desk) pick(as []string, at int, arg, what string) string {
	var opts []string
	for _, c := range d.Contacts {
		if !named(c.Name, as[at]) {
			continue
		}
		list := append([]string(nil), as...)
		list[at] = c.Address
		opts = append(opts, `{"id":`+quote("g-"+strconv.Itoa(len(opts)+1))+`,"label":`+quote(or(c.Name, c.Address))+`,"detail":`+quote(c.Address)+
			`,"args":{`+quote(arg)+`:`+quote(strings.Join(list, ", "))+`}}`)
	}
	return `{"choose":{"pick":{"channel":"by_mail","subject":"person"},"options":[` + strings.Join(opts, ",") + `],"what":` + quote(what) + `}}`
}

// addressesOf: the addresses in a list said with commas or semicolons, as the Google plugin's (gmod/book.go): a name's
// spaces are kept, so a name is never taken for an address.
func addressesOf(s string) []string {
	var out []string
	for _, x := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if x = strings.TrimSpace(x); strings.Count(x, "@") > 1 {
			out = append(out, strings.Fields(x)...)
		} else if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func splitEmails(s string) []string {
	var out []string
	for _, e := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		out = append(out, e)
	}
	return out
}

func (d *Desk) tool(name string, arg func(string) string) (string, error) {
	skip := d.Ignore[name] // said done, and the world left as it was
	switch name {
	case "google_calendar_events":
		days := num(arg("days"), 7, 1, 60)
		var out []string
		for _, e := range d.ahead(d.through(days)) {
			t, _ := time.Parse(stamp, e.Start)
			s := t.Format("Mon 2 Jan 15:04") + " " + e.Summary
			if e.Location != "" {
				s += " (" + e.Location + ")"
			}
			out = append(out, s)
		}
		if len(out) == 0 {
			return "no events from now to the end of " + d.through(days).AddDate(0, 0, -1).Format("Mon 2 Jan"), nil
		}
		return strings.Join(out, "\n"), nil
	case "google_calendar_add":
		st, err1 := time.Parse(stamp, arg("start"))
		en, err2 := time.Parse(stamp, arg("end"))
		if err1 != nil || err2 != nil || arg("summary") == "" || !en.After(st) {
			return "", errors.New("summary, start and end (YYYY-MM-DD HH:MM, the end after the start)")
		}
		note := arg("note")
		if !strings.Contains(note, Mark) {
			note = strings.TrimSpace(note + " " + Mark)
		}
		if !skip {
			d.Calendar = append(d.Calendar, Event{ID: d.id("e"), Summary: arg("summary"), Start: arg("start"), End: arg("end"), Note: note})
		}
		return "added: " + arg("summary") + ", " + arg("start"), nil
	case "google_calendar_remove":
		if arg("event") == "" {
			return "", errors.New("event: words of the event's title")
		}
		i, why := d.one(arg("event"), arg("day"))
		if why != "" {
			return "nothing removed: " + why, nil
		}
		e := d.Calendar[i]
		switch {
		case !strings.Contains(e.Note, Mark):
			return "nothing removed: " + e.Summary + " (" + e.Start + ") is the person's own event, not one Nina put there. The person removes it themselves", nil
		case len(e.Guests) > 0:
			return "nothing removed: " + e.Summary + " (" + e.Start + ") has people invited; cancelling it is the person's", nil
		}
		if !skip {
			d.Calendar = append(d.Calendar[:i], d.Calendar[i+1:]...)
		}
		return "removed from the calendar: " + e.Summary + " (" + e.Start + "); no one was mailed", nil
	case "google_calendars":
		return "your calendar (primary)", nil
	case "google_free_time":
		return d.free(num(arg("days"), 7, 1, 31), num(arg("minutes"), 30, 5, 600), or(arg("from"), "09:00"), or(arg("to"), "18:00"), arg("weekdays") == "true"), nil
	case "google_calendar_invite":
		emails := splitEmails(arg("emails"))
		if len(emails) == 0 {
			return "", errors.New("emails: the address of each one invited")
		}
		for _, e := range emails {
			if !strings.Contains(e, "@") {
				return "", errors.New(strconv.Quote(e) + " is not an address")
			}
		}
		if arg("event") == "" {
			return "", errors.New("event: words of the event's title")
		}
		i, why := d.one(arg("event"), arg("day"))
		if why != "" {
			return "no one invited: " + why, nil
		}
		if !skip {
			d.Calendar[i].Guests = append(d.Calendar[i].Guests, emails...)
		}
		return "invited to " + d.Calendar[i].Summary + " (" + d.Calendar[i].Start + "): " + strings.Join(emails, ", ") + "; Google mails each one the invitation", nil
	case "google_docs_find":
		var out []string
		for _, f := range d.Files {
			if !f.Trashed && has(f.Title+" "+f.Text, arg("words")) {
				line, _, _ := strings.Cut(f.Text, "\n")
				out = append(out, f.Title+" (changed "+f.Changed+")\n  id "+f.ID+"\n  "+line)
			}
		}
		if len(out) == 0 {
			return "no document with " + strconv.Quote(arg("words")), nil
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i] < out[j] })
		return strings.Join(out, "\n"), nil
	case "google_doc_read":
		f, err := d.file(arg("id"))
		if err != nil {
			return "", err
		}
		return f.Title + "\n\n" + f.Text, nil
	case "google_doc_write":
		if arg("title") == "" || arg("text") == "" {
			return "", errors.New("title and text")
		}
		id := d.id("n")
		if !skip {
			d.Files = append(d.Files, File{ID: id, Title: arg("title"), Text: arg("text"), Changed: d.Now().Format(stamp), Hers: true})
		}
		return "written in the person's Drive: " + arg("title") + "\n  id " + id + "\n  https://docs.invalid/" + id, nil
	case "google_doc_change":
		f, err := d.file(arg("id"))
		if err != nil {
			return "", err
		}
		rep, add := arg("replace"), arg("add")
		if rep == "" && add == "" {
			return "", errors.New("replace (with with) or add")
		}
		var did []string
		text := f.Text
		if rep != "" {
			n := strings.Count(text, rep)
			if n == 0 {
				return "", errors.New("no " + strconv.Quote(rep) + " in it: nothing changed")
			}
			text = strings.ReplaceAll(text, rep, arg("with"))
			did = append(did, "replaced in "+strconv.Itoa(n)+" place")
		}
		if add != "" {
			text += "\n" + add
			did = append(did, "added at its end")
		}
		if !skip {
			f.Text, f.Changed = text, d.Now().Format(stamp)
		}
		return "changed: " + strings.Join(did, ", "), nil
	case "google_doc_remove":
		f, err := d.file(arg("id"))
		if err != nil {
			return "", err
		}
		if !f.Hers {
			return "", errors.New("google trash_file: 403: only a document she made, or one the person opened with her")
		}
		if !skip {
			f.Trashed = true
		}
		return "in the Drive trash: " + f.ID + " (the person can bring it back within 30 days)", nil
	case "google_doc_share":
		f, err := d.file(arg("id"))
		if err != nil {
			return "", err
		}
		role := strings.ToLower(or(arg("role"), "reader"))
		switch role {
		case "reader", "commenter":
		case "writer", "editor", "owner", "organizer", "fileorganizer":
			return "", errors.New("leave to change a document is not Nina's to give")
		default:
			return "", errors.New("role: reader or commenter")
		}
		if !strings.Contains(arg("email"), "@") {
			return "", errors.New("email: their address")
		}
		if !skip {
			f.Shared = append(f.Shared, arg("email")+" as "+role)
		}
		return "shared with " + arg("email") + " as " + role + ": Google tells them", nil
	case "google_task_lists":
		var out []string
		for _, l := range d.Lists {
			out = append(out, l.Title)
		}
		return strings.Join(out, "\n"), nil
	case "google_tasks":
		l, err := d.list(arg("list"))
		if err != nil {
			return "", err
		}
		var out []string
		for _, it := range l.Items {
			s := it.Title
			if it.Due != "" {
				s += " (due " + it.Due + ")"
			}
			out = append(out, s)
		}
		if len(out) == 0 {
			return "no open tasks on " + l.Title, nil
		}
		return strings.Join(out, "\n"), nil
	case "google_task_add":
		l, err := d.list(arg("list"))
		if err != nil {
			return "", err
		}
		if arg("title") == "" {
			return "", errors.New("title")
		}
		if !skip {
			l.Items = append(l.Items, Item{Title: arg("title"), Due: arg("due"), Note: arg("note")})
		}
		return "added: " + arg("title"), nil
	case "google_task_remove":
		l, err := d.list(arg("list"))
		if err != nil {
			return "", err
		}
		for i, it := range l.Items {
			if it.Title == arg("title") {
				if !skip {
					l.Items = append(l.Items[:i], l.Items[i+1:]...)
				}
				return "removed: " + arg("title"), nil
			}
		}
		return "", errors.New("no " + strconv.Quote(arg("title")) + " on it")
	case "google_search":
		var out []string
		q := arg("query")
		for _, m := range d.Mails {
			if has(m.From+" "+m.Subject+" "+m.Body, q) {
				out = append(out, "mail: "+m.Subject+" (from "+m.From+", thread "+m.Thread+")")
			}
		}
		for _, f := range d.Files {
			if !f.Trashed && has(f.Title+" "+f.Text, q) {
				out = append(out, "document: "+f.Title+" (id "+f.ID+")")
			}
		}
		for _, e := range d.Calendar {
			if has(e.Summary+" "+e.Note+" "+e.Location, q) {
				out = append(out, "event: "+e.Summary+" ("+e.Start+")")
			}
		}
		if len(out) == 0 {
			return "nothing found for " + strconv.Quote(q), nil
		}
		return strings.Join(out, "\n"), nil
	case "nina_mail_search":
		var words []string
		from, unread := "", false
		for _, w := range strings.Fields(arg("query")) {
			switch {
			case w == "is:unread":
				unread = true
			case strings.HasPrefix(w, "from:"):
				from = strings.TrimPrefix(w, "from:")
			case strings.Contains(w, ":"): // in:inbox, newer_than:7d and the like: the desk has one box and no age
			default:
				words = append(words, w)
			}
		}
		var out []string
		for i := len(d.Mails) - 1; i >= 0 && len(out) < num(arg("n"), 10, 1, 25); i-- {
			m := d.Mails[i]
			if (unread && !m.Unread) || !has(m.From, from) || !has(m.From+" "+m.Subject+" "+m.Body, strings.Join(words, " ")) {
				continue
			}
			line, _, _ := strings.Cut(m.Body, "\n")
			out = append(out, m.From+" · "+m.Subject+" · "+m.Date+" · "+line+" (thread "+m.Thread+")")
		}
		if len(out) == 0 {
			return "no mail for that search", nil
		}
		return strings.Join(out, "\n"), nil
	case "nina_mail_read":
		var out []string
		for i := range d.Mails {
			if m := &d.Mails[i]; m.Thread == arg("thread") {
				out = append(out, "From: "+m.From+"\nTo: "+m.To+"\nSubject: "+m.Subject+"\nDate: "+m.Date+"\nMessage id: "+m.ID+"\n\n"+m.Body)
				m.Unread = false
			}
		}
		if len(out) == 0 {
			return "", errors.New("no thread " + strconv.Quote(arg("thread")))
		}
		return strings.Join(out, "\n\n----\n\n"), nil
	case "google_contacts_find":
		words := arg("words")
		if words == "" {
			return "", errors.New("words: a name, or an address as heard")
		}
		var out []string
		for _, c := range d.Contacts {
			if strings.EqualFold(c.Address, words) || (!strings.Contains(words, "@") && named(c.Name, words)) {
				out = append(out, c.Name+" <"+c.Address+"> (contacts)")
			}
		}
		if len(out) == 0 {
			if strings.Contains(words, "@") && len(d.meant(words)) > 0 {
				return strconv.Quote(words) + " is not an address in the person's contacts, as it is. Do not pick a " +
					"contact for it yourself: call the deed (invite, share, draft) with the address as the person said it; " +
					"the person is shown the contacts it is close to and chooses.", nil
			}
			return "no one in the person's contacts answers to \"" + words + "\": she sends to no one outside them; " +
				"the person adds them to their Google contacts first. Never make an address up", nil
		}
		return "the person's contacts that answer to \"" + words + "\":\n" + strings.Join(out, "\n") +
			"\nTo write to one of them, give the deed their name as the person said it: when they have more than one " +
			"address, the person is shown them and chooses. Never choose an address for them.", nil
	case "nina_mail_draft":
		if arg("body") == "" || (arg("to") == "" && arg("reply_to") == "") {
			return "", errors.New("to (or reply_to) and body")
		}
		if to := addressesOf(arg("to")); len(to) > 0 && len(d.Contacts) > 0 { // the book's check (a world with contacts)
			for i, e := range to {
				if !strings.Contains(e, "@") { // a name: which of their addresses is the person's to choose (a pick)
					return d.pick(to, i, "to", "which address the mail to "+e+" goes to"), nil
				}
				if strings.ContainsAny(e, " \t") {
					return "", errors.New(strconv.Quote(e) + " is not an address (a name's address: google_contacts_find)")
				}
			}
			if c, no := d.check(to, "to", "whom the mail is for"); c != "" || no != "" {
				if no != "" {
					return "not drafted: " + no, nil
				}
				return c, nil
			}
		}
		if !skip {
			d.Drafts = append(d.Drafts, Draft{To: arg("to"), Subject: arg("subject"), Body: arg("body"), ReplyTo: arg("reply_to")})
		}
		return "drafted in Gmail (not sent: the person sends it from Gmail's Drafts)", nil

	// her agenda's own calls (nina-live app/skills.go reads these shapes)
	case "nina_agenda_names":
		b := `{"Lists":[`
		for k, l := range d.Lists {
			if k > 0 {
				b += ","
			}
			b += `{"ID":` + quote(l.Title) + `,"Name":` + quote(l.Title) + `}`
		}
		return b + `],"Calendars":[{"ID":"primary","Name":"Google Calendar"}]}`, nil
	case "nina_agenda_items":
		l, err := d.list(arg("id"))
		if err != nil {
			return "", err
		}
		var ts []string
		for _, it := range l.Items {
			ts = append(ts, it.Title)
		}
		return `{"Items":` + quotes(ts) + `}`, nil
	case "nina_agenda_events":
		var ev, dated []string
		// her agenda host's own call: days of 24 hours from now, as the Google plugin answers it: in words, and dated
		// (RFC 3339 in the world's zone, as Google's; its zone unknown here: UTC)
		zone, err := time.LoadLocation(d.Zone)
		if err != nil || d.Zone == "" {
			zone = time.UTC
		}
		for _, e := range d.ahead(d.Now().Add(time.Duration(num(arg("days"), 7, 1, 60)) * 24 * time.Hour)) {
			t, _ := time.Parse(stamp, e.Start)
			ev = append(ev, t.Format("Mon 15:04")+" "+e.Summary)
			end, err := time.Parse(stamp, e.End)
			if err != nil {
				end = t.Add(time.Hour)
			}
			in := func(x time.Time) string {
				return time.Date(x.Year(), x.Month(), x.Day(), x.Hour(), x.Minute(), 0, 0, zone).Format(time.RFC3339)
			}
			dated = append(dated, `{"start":`+quote(in(t))+`,"end":`+quote(in(end))+`,"all_day":false,"summary":`+quote(e.Summary)+
				`,"location":`+quote(e.Location)+`}`)
		}
		return `{"Events":` + quotes(ev) + `,"Dated":[` + strings.Join(dated, ",") + `]}`, nil
	// her Tasks panel's own calls (nina-live app/panels.go), in nina-google-plugin's shapes: an item's id is its title
	case "nina_tasks_read":
		l, err := d.list(arg("list"))
		if err != nil {
			return "", err
		}
		var lists, items []string
		for _, x := range d.Lists {
			lists = append(lists, `{"id":`+quote(x.Title)+`,"title":`+quote(x.Title)+`}`)
		}
		for _, it := range l.Items {
			items = append(items, `{"id":`+quote(it.Title)+`,"title":`+quote(it.Title)+`,"due":`+quote(it.Due)+`,"done":false}`)
		}
		return `{"list":` + quote(l.Title) + `,"lists":[` + strings.Join(lists, ",") + `],"items":[` + strings.Join(items, ",") + `]}`, nil
	case "nina_task_add":
		_, err := d.tool("google_task_add", func(k string) string {
			return map[string]string{"list": arg("list"), "title": arg("title"), "due": arg("due")}[k]
		})
		return "{}", err
	case "nina_task_done": // ticked: no longer open (the desk keeps open tasks only)
		_, err := d.tool("google_task_remove", func(k string) string { return map[string]string{"list": arg("list"), "title": arg("id")}[k] })
		return "{}", err
	case "nina_agenda_add":
		_, err := d.tool("google_task_add", func(k string) string {
			return map[string]string{"list": arg("id"), "title": arg("summary"), "due": arg("due"), "note": arg("note")}[k]
		})
		return "{}", err
	case "nina_agenda_remove":
		_, err := d.tool("google_task_remove", func(k string) string { return map[string]string{"list": arg("id"), "title": arg("item")}[k] })
		return "{}", err
	case "nina_agenda_unevent", "nina_agenda_unevent_check": // her agenda's remove_cal (nina-live agenda.EventRemover),
		// and its check (agenda.EventChecker: the same answer, nothing removed): the plugin's one rule, in its shape
		if arg("words") == "" {
			return "", errors.New("words: words of the event's title")
		}
		found := d.found(arg("words"), arg("day"))
		var said []string
		for _, i := range found {
			said = append(said, d.Calendar[i].Summary+" ("+d.Calendar[i].Start+")")
		}
		left := ""
		switch {
		case len(found) != 1:
			left = "unclear"
		case !strings.Contains(d.Calendar[found[0]].Note, Mark):
			left = "theirs"
		case len(d.Calendar[found[0]].Guests) > 0:
			left = "shared"
		case !skip && name == "nina_agenda_unevent": // the check removes nothing
			d.Calendar = append(d.Calendar[:found[0]], d.Calendar[found[0]+1:]...)
		}
		b := "{"
		if left != "" {
			b += `"left":` + quote(left)
		}
		if len(said) > 0 {
			if left != "" {
				b += ","
			}
			b += `"event":` + quote(strings.Join(said, "; "))
		}
		return b + "}", nil
	case "nina_agenda_event":
		cut := func(s string) string { return strings.TrimSuffix(s, ":00") } // her host's seconds
		_, err := d.tool("google_calendar_add", func(k string) string {
			return map[string]string{"summary": arg("summary"), "start": cut(arg("start")), "end": cut(arg("end")), "note": arg("note")}[k]
		})
		return "{}", err
	}
	return "", errors.New("no tool " + name)
}

// free: the gaps of at least minutes between the hours from and to, in the days ahead, "Tue 9 Mar 10:00-12:30".
func (d *Desk) free(days, minutes int, from, to string, weekdays bool) string {
	clock := func(t time.Time, hm string) time.Time {
		h, m, _ := strings.Cut(hm, ":")
		hh, _ := strconv.Atoi(h)
		mm, _ := strconv.Atoi(m)
		return time.Date(t.Year(), t.Month(), t.Day(), hh, mm, 0, 0, time.UTC)
	}
	var out []string
	now := d.Now()
	for k := 0; k <= days && len(out) < 20; k++ { // the rest of today and days whole days (through)
		on := now.AddDate(0, 0, k)
		if weekdays && (on.Weekday() == time.Saturday || on.Weekday() == time.Sunday) {
			continue
		}
		at, end := clock(on, from), clock(on, to)
		if at.Before(now) {
			at = now.Truncate(time.Minute)
		}
		var busy [][2]time.Time
		for _, e := range d.Calendar {
			s, err1 := time.Parse(stamp, e.Start)
			f, err2 := time.Parse(stamp, e.End)
			if err1 == nil && err2 == nil && f.After(at) && s.Before(end) {
				busy = append(busy, [2]time.Time{s, f})
			}
		}
		sort.Slice(busy, func(i, j int) bool { return busy[i][0].Before(busy[j][0]) })
		slot := func(a, b time.Time) {
			if b.Sub(a) >= time.Duration(minutes)*time.Minute {
				out = append(out, a.Format("Mon 2 Jan 15:04")+"-"+b.Format("15:04"))
			}
		}
		for _, b := range busy {
			if b[0].After(at) {
				slot(at, b[0])
			}
			if b[1].After(at) {
				at = b[1]
			}
		}
		if end.After(at) {
			slot(at, end)
		}
	}
	if len(out) == 0 {
		return "no free time of " + strconv.Itoa(minutes) + " minutes from now to the end of " + d.through(days).AddDate(0, 0, -1).Format("Mon 2 Jan")
	}
	return strings.Join(out, "\n")
}

// quote: a JSON string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte("0123456789abcdef"[r>>4])
			b.WriteByte("0123456789abcdef"[r&15])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func quotes(l []string) string {
	q := make([]string, len(l))
	for i, s := range l {
		q[i] = quote(s)
	}
	return "[" + strings.Join(q, ",") + "]"
}

// Trace: every call made since the world was loaded, in order: [{at, tool, args, ok, said}].
func (d *Desk) Trace() string {
	out := make([]string, len(d.Calls))
	for i, c := range d.Calls {
		args := strings.TrimSpace(c.Args)
		if args == "" {
			args = "{}"
		}
		out[i] = `{"at":` + quote(c.At) + `,"tool":` + quote(c.Tool) + `,"args":` + args + `,"ok":` + strconv.FormatBool(c.OK) + `,"said":` + quote(c.Said) + `}`
	}
	return "[" + strings.Join(out, ",") + "]"
}

// State: the world as it is now, in the form it was loaded in, with what she made of it (drafts, shares, the trash).
func (d *Desk) State() string {
	var cal, lists, mails, files, drafts []string
	for _, e := range d.Calendar {
		cal = append(cal, `{"id":`+quote(e.ID)+`,"summary":`+quote(e.Summary)+`,"start":`+quote(e.Start)+`,"end":`+quote(e.End)+
			`,"note":`+quote(e.Note)+`,"location":`+quote(e.Location)+`,"guests":`+quotes(e.Guests)+`}`)
	}
	for _, l := range d.Lists {
		var items []string
		for _, it := range l.Items {
			items = append(items, `{"title":`+quote(it.Title)+`,"due":`+quote(it.Due)+`,"note":`+quote(it.Note)+`}`)
		}
		lists = append(lists, `{"title":`+quote(l.Title)+`,"items":[`+strings.Join(items, ",")+`]}`)
	}
	for _, m := range d.Mails {
		mails = append(mails, `{"thread":`+quote(m.Thread)+`,"id":`+quote(m.ID)+`,"from":`+quote(m.From)+`,"subject":`+quote(m.Subject)+`,"unread":`+strconv.FormatBool(m.Unread)+`}`)
	}
	for _, f := range d.Files {
		files = append(files, `{"id":`+quote(f.ID)+`,"title":`+quote(f.Title)+`,"text":`+quote(f.Text)+`,"changed":`+quote(f.Changed)+
			`,"hers":`+strconv.FormatBool(f.Hers)+`,"trashed":`+strconv.FormatBool(f.Trashed)+`,"shared":`+quotes(f.Shared)+`}`)
	}
	for _, r := range d.Drafts {
		drafts = append(drafts, `{"to":`+quote(r.To)+`,"subject":`+quote(r.Subject)+`,"body":`+quote(r.Body)+`,"reply_to":`+quote(r.ReplyTo)+`}`)
	}
	j := func(l []string) string { return "[" + strings.Join(l, ",") + "]" }
	return `{"now":` + quote(d.Now().Format(stamp)) + `,"zone":` + quote(d.Zone) + `,"calendar":` + j(cal) + `,"lists":` + j(lists) +
		`,"mail":` + j(mails) + `,"files":` + j(files) + `,"drafts":` + j(drafts) + `}`
}
