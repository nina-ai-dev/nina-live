package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/chat"
)

// Her contacts facility (docs/design/card-gestures.md step 2, the user's design accepted 2026-12-13): the books of
// every plugin that provides contacts, joined for the People card and for a touch that names an entry by its id.
//
// - A plugin whose book is her channel layer's (a channel plugin: nina-communication-plugin, her WhatsApp book,
//   chat/book.go) is read there: the members of the groups the person chose, and those groups.
// - Any other is asked through its own tools: nina_contacts_find {words}, nina_contacts_read {id} (nina-google-plugin
//   0.17.0: the person's Google contacts, other contacts, the people they mailed).
//
// Every entry keeps its provider and its provider's id (g-…, wa-…). Nothing is merged: two entries of one name from
// two books stay two entries, shown together under that name; a deed names one entry's id. A number is masked but
// for its last four, as the book does; a mail address is masked on her screens to what comes before its @ (jane.doe),
// its whole kept for her host only (Addresses), never in an event or her log; an entry with no name is named by it
// (the user, 2026-12-14: the tablet's card showed only domains, no names, "we show only end of the phone number, but
// only mail part before at sign"; the first letter and the domain had told nameless entries apart by nothing).
// Google's book with no words gives only the person's favourites (starred), each marked (Favourite) on the card.

// Contact is one entry of her contacts facility.
type Contact struct {
	ID       string   `json:"id"`       // the provider's id: g-… (Google), wa-… (her WhatsApp book)
	Provider string   `json:"provider"` // the plugin whose book it is
	Class    string   `json:"class"`    // person or group
	Name     string   `json:"name"`
	Number   string   `json:"number,omitempty"` // masked: …1234
	Mail     []string `json:"mail,omitempty"`   // masked: jane.doe (what comes before the @)
	Groups   []string `json:"groups,omitempty"` // her groups they are in (a person), by title
	Members  int      `json:"members,omitempty"`
	Parts    []string `json:"parts"` // what can be touched: mail, whatsapp
	Source   string   `json:"source,omitempty"`
	// Favourite: one of the person's favourites in its book (starred in their Google contacts), marked on the card
	Favourite bool `json:"favourite,omitempty"`
	// Addresses: the whole mail addresses, for her host (a deed resolves the id; never sent to her screens)
	Addresses []string `json:"-"`
}

// contacts is the facility: the plugins providing contacts found at each call (one installed or stopped counts at
// once), her channel layer's hub.
type contacts struct {
	procs func() *procs
}

// providers: her running plugins that provide contacts, by name; with whether each is a channel (its book is her
// channel layer's).
func (c *contacts) providers() (names []string, channel map[string]bool) {
	p := c.procs()
	if p == nil {
		return nil, nil
	}
	p.mu.Lock()
	sups := make([]*plugSup, 0, len(p.sups))
	for _, s := range p.sups {
		sups = append(sups, s)
	}
	channel = map[string]bool{}
	for name, ch := range p.channels {
		channel[name] = ch != ""
	}
	p.mu.Unlock()
	for _, s := range sups {
		if len(s.proc.Provides.Contacts) > 0 && s.status().State != "stopped" {
			names = append(names, s.name)
		}
	}
	sort.Strings(names)
	return names, channel
}

func (c *contacts) hub() *chat.Hub {
	p := c.procs()
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.chat
}

// Provided: some running plugin provides contacts (her People card is shown).
func (c *contacts) Provided() bool { n, _ := c.providers(); return len(n) > 0 }

// Find: every book's entries the words answer (each book's own fuzzy find), or with no words all of them: people by
// name, then groups. unread: the books that could not be read, and why.
func (c *contacts) Find(ctx context.Context, words string) (out []Contact, unread []string) {
	names, channel := c.providers()
	var groups []Contact
	for _, n := range names {
		if channel[n] {
			ps, gs := c.fromHub(ctx, n, words)
			out, groups = append(out, ps...), append(groups, gs...)
			continue
		}
		cs, err := c.fromPlugin(ctx, n, words)
		if err != nil {
			unread = append(unread, n+": "+err.Error())
			continue
		}
		out = append(out, cs...)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return append(out, groups...), unread
}

// Read: one entry by its id, read again from its book (false: no book has it now).
func (c *contacts) Read(ctx context.Context, id string) (Contact, bool) {
	e, ok, _ := c.read(ctx, id)
	return e, ok
}

// read is Read, and whether every book asked answered: an id none of them has is no longer there only then. A book
// that could not be asked (not running yet, restarting, its call failed: offline) cannot say it is gone (claudia,
// adhoc-to-rules T6's review: a touched contact ended whenever the contacts provider was out of reach).
func (c *contacts) read(ctx context.Context, id string) (Contact, bool, bool) {
	answered := true
	names, channel := c.providers()
	for _, n := range names {
		if channel[n] {
			if !strings.HasPrefix(id, "wa-") {
				continue
			}
			h := c.hub()
			if h == nil {
				answered = false
				continue
			}
			p, g, ok := h.Lookup(ctx, id)
			switch {
			case !ok:
				continue
			case p != nil && h.Plugin(p.Channel) == n:
				return personContact(n, *p), true, true
			case g != nil && h.Plugin(g.Channel) == n:
				return groupContact(n, *g), true, true
			}
			continue
		}
		var out struct {
			Entry googleEntry `json:"entry"`
		}
		err := (&procSkill{name: n, procs: c.procs}).call(ctx, "nina_contacts_read", map[string]any{"id": id}, &out)
		if err == nil && out.Entry.ID == id {
			return out.Entry.contact(n), true, true
		}
		if ts := (*toolSaid)(nil); err != nil && !errors.As(err, &ts) {
			answered = false
		}
	}
	return Contact{}, false, answered
}

// fromHub: her WhatsApp book's people the words answer (all, with none), and her groups (those the words name, all
// with none).
func (c *contacts) fromHub(ctx context.Context, plugin, words string) (people, groups []Contact) {
	h := c.hub()
	if h == nil {
		return nil, nil
	}
	var ps []chat.Person
	if strings.TrimSpace(words) == "" {
		ps = h.Book(ctx, "")
	} else {
		ps = h.Find(ctx, "", words)
	}
	for _, p := range ps {
		if h.Plugin(p.Channel) == plugin {
			people = append(people, personContact(plugin, p))
		}
	}
	q := strings.ToLower(strings.TrimSpace(words))
	for _, g := range h.Groups(ctx, "") {
		if h.Plugin(g.Channel) == plugin && (q == "" || strings.Contains(strings.ToLower(g.Name), q)) {
			groups = append(groups, groupContact(plugin, g))
		}
	}
	return people, groups
}

func personContact(plugin string, p chat.Person) Contact {
	return Contact{ID: p.ID, Provider: plugin, Class: "person", Name: p.Name, Number: p.Number, Groups: p.Groups, Parts: []string{"whatsapp"}}
}

func groupContact(plugin string, g chat.GroupEntry) Contact {
	return Contact{ID: g.ID, Provider: plugin, Class: "group", Name: g.Name, Members: g.Members, Parts: []string{"whatsapp"}}
}

// googleEntry: an entry as a plugin's nina_contacts_* tools give it (favourite: starred, nina-google-plugin 0.18.6).
type googleEntry struct {
	ID, Name, Mail, Source string
	Favourite              bool
}

func (e googleEntry) contact(plugin string) Contact {
	name := strings.TrimSpace(e.Name)
	if name == "" { // no name in the book: what comes before the @ (never "" on her card, never the domain)
		name = maskMail(e.Mail)
	}
	return Contact{ID: e.ID, Provider: plugin, Class: "person", Name: name, Mail: []string{maskMail(e.Mail)},
		Parts: []string{"mail"}, Source: e.Source, Favourite: e.Favourite, Addresses: []string{e.Mail}}
}

// fromPlugin: a plugin's book's entries the words answer (its nina_contacts_find).
func (c *contacts) fromPlugin(ctx context.Context, plugin, words string) ([]Contact, error) {
	var out struct {
		Entries []googleEntry `json:"entries"`
	}
	if err := (&procSkill{name: plugin, procs: c.procs}).call(ctx, "nina_contacts_find", map[string]any{"words": words}, &out); err != nil {
		return nil, err
	}
	cs := make([]Contact, 0, len(out.Entries))
	for _, e := range out.Entries {
		if strings.TrimSpace(e.ID) != "" {
			cs = append(cs, e.contact(plugin))
		}
	}
	return cs, nil
}

// maskMail: a mail address as her screens show it and her voice says it (askperson.go spokenDetail): only what
// comes before its @ (jane.doe), never its domain (the user, 2026-12-14).
func maskMail(a string) string {
	local, _, ok := strings.Cut(strings.TrimSpace(a), "@")
	if !ok || local == "" {
		return "…"
	}
	return local
}

// contactsAction: her People card's contacts_find {words} and contacts_read {id}: the answer as an event (contacts,
// contact) on her screens, not in her log.
func (p *procs) contactsAction(action, arg string) (bool, error) {
	if action != "contacts_find" && action != "contacts_read" {
		return false, nil
	}
	var a struct {
		Words string `json:"words"`
		ID    string `json:"id"`
	}
	if strings.TrimSpace(arg) != "" {
		if err := json.Unmarshal([]byte(arg), &a); err != nil {
			return true, fmt.Errorf("%s: JSON {words} or {id} (%v)", action, err)
		}
	}
	c := &contacts{procs: func() *procs { return p }}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if p.event == nil {
		return true, nil
	}
	if action == "contacts_read" {
		e, ok := c.Read(ctx, a.ID)
		if !ok {
			return true, fmt.Errorf("contacts_read: no book has %q now", a.ID)
		}
		p.event("contact", map[string]any{"entry": e})
		return true, nil
	}
	es, unread := c.Find(ctx, a.Words)
	if es == nil {
		es = []Contact{}
	}
	names, _ := c.providers()
	p.event("contacts", map[string]any{"words": a.Words, "entries": es, "unread": unread, "providers": slices.Clip(names)})
	return true, nil
}

// Contact: one entry by its id, read again from its book, for her host in process (the gesture port re-reads the
// item a card sent: docs/design/card-gestures.md). Addresses holds the whole mail addresses.
func (p *procs) Contact(ctx context.Context, id string) (Contact, bool) {
	return (&contacts{procs: func() *procs { return p }}).Read(ctx, id)
}

// contactNow: Contact, and whether every book asked answered (contacts.read): false, a book could not be asked.
func (p *procs) contactNow(ctx context.Context, id string) (Contact, bool, bool) {
	return (&contacts{procs: func() *procs { return p }}).read(ctx, id)
}

// Contacts: every book's entries the words answer (all with none), for her host in process.
func (p *procs) Contacts(ctx context.Context, words string) ([]Contact, []string) {
	return (&contacts{procs: func() *procs { return p }}).Find(ctx, words)
}
