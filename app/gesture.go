package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nina-ai-dev/nina-live/core"
)

// A touch on her cards (docs/design/card-gestures.md, case C; core/attention.go): the panel's action "gesture"
// {"item": {skill, class, id, part}}, posted by a card for an element it marks as a thing. The item is read again
// here by its id from whoever provides it, never taken from the card's words.

// gesture: the panel's action. A touch opens her ear at that screen as her name does (dialogue wake: she listens and
// says nothing), so the person's next words are heard without the wake word.
func (a *App) gesture(arg string) error {
	var g struct {
		Item core.Item `json:"item"`
	}
	if err := json.Unmarshal([]byte(arg), &g); err != nil {
		return fmt.Errorf("gesture: {item: {skill, class, id, part}}: %v", err)
	}
	if a.K == nil {
		return fmt.Errorf("gesture: she is not running")
	}
	if _, err := a.K.Point(context.Background(), g.Item, core.ViaRoom); err != nil {
		return err
	}
	if a.D != nil {
		_ = a.D.Do("wake", "")
	}
	return nil
}

// readItem: an item as its provider reads it now. A place (skill home): her home's model of it (core.ReadPlace). Contacts: the contacts facility's entry by its id (contacts.go:
// every book of a plugin that provides contacts), read again from its own book.
func (a *App) readItem(ctx context.Context, it core.Item) (core.Entry, error) {
	if it.Skill == "home" && it.Class == "place" && a.K != nil { // a room her screens show: her home's model of it now
		return a.K.ReadPlace(it.ID)
	}
	if it.Skill != "contacts" {
		return core.Entry{}, fmt.Errorf("nothing here reads a %s's %s yet", it.Skill, it.Class)
	}
	if a.procs == nil {
		return core.Entry{}, fmt.Errorf("her plugins are not running")
	}
	c, ok := a.procs.Contact(ctx, it.ID)
	if !ok || c.ID != it.ID {
		return core.Entry{}, fmt.Errorf("no book has that contact now")
	}
	return core.Entry{Name: c.Name, Words: contactWords(c, it.Part), Address: contactAddress(c, it.Part)}, nil
}

// contactAddress: what a deed to the contact names, by the part touched: a mail address in full (mail, or a book with
// no WhatsApp entry), else its WhatsApp entry's id (a person or a group of her book).
func contactAddress(c Contact, part string) string {
	if part != "whatsapp" && len(c.Addresses) > 0 {
		return c.Addresses[0]
	}
	if strings.HasPrefix(c.ID, "wa-") {
		return c.ID
	}
	if len(c.Addresses) > 0 {
		return c.Addresses[0]
	}
	return ""
}

// contactWords: a contact as her voice is to know it while it is before them: its name, where it is, and exactly what
// a deed to it names (an address in full, as the book has it; a WhatsApp entry's id).
func contactWords(c Contact, part string) string {
	name := firstOf(c.Name, "someone with no name")
	if c.Class == "group" {
		return "the group " + name + " on WhatsApp; a message to it is chat_send with to: " + c.ID
	}
	var ws []string
	if (part == "" || part == "mail") && len(c.Addresses) > 0 {
		ws = append(ws, "mail "+strings.Join(c.Addresses, ", ")+" (an invitation, a share or a mail to them names exactly this address)")
	}
	if (part == "" || part == "whatsapp") && strings.HasPrefix(c.ID, "wa-") {
		w := "WhatsApp"
		var in []string
		if c.Number != "" {
			in = append(in, c.Number)
		}
		if len(c.Groups) > 0 {
			in = append(in, "in "+strings.Join(c.Groups, ", "))
		}
		if len(in) > 0 {
			w += " (" + strings.Join(in, ", ") + ")"
		}
		ws = append(ws, w+"; a message to them is chat_send with to: "+c.ID)
	}
	if len(ws) == 0 {
		return name
	}
	return name + ": " + strings.Join(ws, "; ")
}

// fillIt: a task's call whose arguments hold "it" (core.It: the person's words named no one and nothing): each such
// argument filled with what is before them, as her rules say for the deed (core.ItFor), or what the task is to ask
// the person first. A call without "it" is as it was.
func fillIt(it func(deed string) (core.Entry, string), deed string, args map[string]any) (map[string]any, string) {
	isIt := func(v any) bool { s, ok := v.(string); return ok && strings.EqualFold(strings.TrimSpace(s), core.It) }
	has := false
	for _, v := range args {
		has = has || isIt(v)
	}
	if !has {
		return args, ""
	}
	if it == nil || deed == "" {
		return nil, "Not done: nothing here can tell what \"it\" is. Ask the person whom or what they mean, then call again with that."
	}
	e, ask := it(deed)
	if ask != "" {
		return nil, ask
	}
	if e.Address == "" {
		return nil, "Not done: what is before them (" + e.Name + ") has nothing this can name. Ask the person whom or what they mean."
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		if isIt(v) {
			v = e.Address
		}
		out[k] = v
	}
	return out, ""
}
