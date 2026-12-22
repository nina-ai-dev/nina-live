package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nina-ai-dev/nina-core/core"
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
	_, err := a.K.Point(context.Background(), g.Item, core.ViaRoom) // her ear opens there (core.Config.Heed)
	return err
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
	c, ok, answered := a.procs.contactNow(ctx, it.ID)
	if !ok && !answered { // a book could not be asked now: it cannot say the contact is gone
		return core.Entry{}, fmt.Errorf("a book of contacts could not be asked now")
	}
	if !ok || c.ID != it.ID {
		return core.Entry{}, fmt.Errorf("%w: no book has that contact now", core.ErrGone)
	}
	addr, reach := contactAddress(c, it.Part)
	return core.Entry{Name: c.Name, Words: contactWords(c, it.Part), Address: addr, Reach: reach}, nil
}

// contactAddress: what a deed to the contact names, by the part touched: a mail address in full (mail, or a book with
// no WhatsApp entry), else its WhatsApp entry's id (a person or a group of her book); and which part it is (Reach).
func contactAddress(c Contact, part string) (string, string) {
	if part != "whatsapp" && len(c.Addresses) > 0 {
		return c.Addresses[0], "mail"
	}
	if strings.HasPrefix(c.ID, "wa-") {
		return c.ID, "whatsapp"
	}
	if len(c.Addresses) > 0 {
		return c.Addresses[0], "mail"
	}
	return "", ""
}

// contactWords: a contact as her voice is to know it while it is before them: its name and where it is, never what a
// deed to it names (its address, its WhatsApp id, its number in full): her host fills "it" with that (Entry.Address),
// and asks first when it was a while ago (Pascal, 2026-12-13, the controller's case 10: the voice, given the address
// in full, wrote it into the task's goal, and the mail went with no "do you mean …?"; nor is an address said aloud).
func contactWords(c Contact, part string) string {
	name := firstOf(c.Name, "someone with no name")
	if c.Class == "group" {
		return "the group " + name + " on WhatsApp; a message to it is to \"it\""
	}
	var ws []string
	if (part == "" || part == "mail") && len(c.Addresses) > 0 {
		ws = append(ws, "their mail (an invitation, a share or a mail to them is to \"it\")")
	}
	if (part == "" || part == "whatsapp") && strings.HasPrefix(c.ID, "wa-") {
		w := "WhatsApp"
		var in []string
		if d := digitsOnly(c.Number); len(d) >= 4 {
			in = append(in, "…"+d[len(d)-4:])
		}
		if len(c.Groups) > 0 {
			in = append(in, "in "+strings.Join(c.Groups, ", "))
		}
		if len(in) > 0 {
			w += " (" + strings.Join(in, ", ") + ")"
		}
		ws = append(ws, w+"; a message to them is to \"it\"")
	}
	if len(ws) == 0 {
		return name
	}
	return name + ": " + strings.Join(ws, "; ")
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// fillIt: a task's call whose arguments hold "it" (core.It: the person's words named no one and nothing): each such
// argument filled with what is before them, as her rules say for the deed (core.ItFor), or what the task is to ask
// the person first. A call without "it" is as it was.
func fillIt(it func(deed string) (core.Entry, string), deed string, args map[string]any) (map[string]any, string) {
	out, ask, _, _ := fillItMeant(it, deed, args)
	return out, ask
}

// fillItMeant is fillIt, and when what was before them is to be asked of first (ask_meant: a while ago), the entry
// asked of and the call's arguments filled with it: her host holds the call for the person's yes (holdMeant).
func fillItMeant(it func(deed string) (core.Entry, string), deed string, args map[string]any) (out map[string]any, ask string, meant core.Entry, onYes map[string]any) {
	isIt := func(v any) bool { s, ok := v.(string); return ok && strings.EqualFold(strings.TrimSpace(s), core.It) }
	has := false
	for _, v := range args {
		has = has || isIt(v)
	}
	if !has {
		return args, "", core.Entry{}, nil
	}
	if it == nil || deed == "" {
		return nil, "Not done: nothing here can tell what \"it\" is. Ask the person whom or what they mean, then call again with that.", core.Entry{}, nil
	}
	fill := func(addr string) map[string]any {
		o := make(map[string]any, len(args))
		for k, v := range args {
			if isIt(v) {
				v = addr
			}
			o[k] = v
		}
		return o
	}
	e, ask := it(deed)
	if ask != "" {
		if e.Address != "" {
			return nil, ask, e, fill(e.Address)
		}
		return nil, ask, core.Entry{}, nil
	}
	if e.Address == "" {
		return nil, "Not done: what is before them (" + e.Name + ") has nothing this can name. Ask the person whom or what they mean.", core.Entry{}, nil
	}
	return fill(e.Address), "", e, nil
}

type heldYesKey struct{}

// withHeldYes: the call a held question named, made again on the person's yes to that question (her host's, never her
// model's): that yes is its consent, and it is not asked a second time (one question: step 6 slice 2, A6). Her rules
// still judge the deed.
func withHeldYes(ctx context.Context) context.Context {
	return context.WithValue(ctx, heldYesKey{}, true)
}

// heldYes: the call is one a person's yes to her held question released (withHeldYes).
func heldYes(ctx context.Context) bool { y, _ := ctx.Value(heldYesKey{}).(bool); return y }

// holdMeant: a call whose "it" was before them a while ago is held for the person's yes (her registry of held calls,
// core/confirm.go): she asks whether they mean it, the person's answer is read by her host (their turn, the card),
// never by her model, and on yes the call goes with it filled (Pascal, 2026-12-13, the controller's case 10: a
// question her voice was to follow up by calling again was never answered: each turn of the person's is a new one).
// what: the deed in words, naming it ("draft a mail to Mara L."). No confirm: refused with the question, as before.
func holdMeant(confirm func(core.Held) string, plugin, tool, deed, class, what, ask string, onYes map[string]any,
	call func(args map[string]any) (string, string)) (string, string) {
	if confirm == nil || deed == "" || class == "" {
		return "refused", ask
	}
	return holdAsk(confirm, plugin, tool, deed, class, personAsk{What: what}, func(string) (string, error) {
		st, text := call(onYes)
		if st == "error" || st == "refused" {
			return "", fmt.Errorf("%s", text)
		}
		return text, nil
	})
}
