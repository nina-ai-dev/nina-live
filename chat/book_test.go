package chat

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// listing is a channel that lists a group's members (the WhatsApp module's /chat/members).
type listing struct {
	*fakeSender
	members map[string][]Member
	fail    error
}

func (l *listing) Members(_ context.Context, group string) ([]Member, error) {
	if l.fail != nil {
		return nil, l.fail
	}
	return l.members[group], nil
}

func bookRig(t *testing.T) (*rig, *listing) {
	t.Helper()
	r := newRig(t)
	r.h.Detach("telegram")
	l := &listing{fakeSender: r.s, members: map[string][]Member{
		"-100": { // Office, chosen
			{ID: "491510001111@s.whatsapp.net", Name: "Vera Lindqvist"},
			{ID: "491510002222@s.whatsapp.net", Name: "Tomas Brand"},
			{ID: "491510003333@s.whatsapp.net", Name: "Tomas Okafor"},
			{ID: "77700001@lid", Name: ""},                          // a member with no name seen, no number known
			{ID: "491510007777@s.whatsapp.net", Name: "Jonas Reed"}, // "Jon" is the start of his name, Jonathan's own
		},
		"-300": { // Choir, chosen
			{ID: "491510001111@s.whatsapp.net", Name: "Vera"},
			{ID: "491510004444@s.whatsapp.net", Name: "Jonathan Pierce"},
		},
		"-200": {{ID: "491510005555@s.whatsapp.net", Name: "Greta Holm"}}, // Neighbours: not chosen
	}}
	if err := r.h.Attach("telegram", "", "telegram", l); err != nil {
		t.Fatal(err)
	}
	r.choose(t, "-100", "-300")
	r.in(t, `{"chat":"-100","chat_name":"Office","kind":"group","id":"0","sender":"491510002222@s.whatsapp.net","from":"Tomas B","text":"morning"}`)
	r.in(t, `{"chat":"-300","chat_name":"Choir","kind":"group","id":"1","sender":"491510004444@s.whatsapp.net","from":"Jon","text":"hi"}`)
	// somebody of the phone's contacts who wrote to her number, in none of her groups
	r.in(t, `{"chat":"491510006666@s.whatsapp.net","chat_name":"Ivo Marsh","kind":"direct","id":"2","sender":"491510006666@s.whatsapp.net","from":"Ivo Marsh","text":"hello"}`)
	r.wait()
	return r, l
}

// Her book (the user, 2026-12-13): the members of the groups the person chose, each once, with the name they write
// under, their number masked but for its last four, the groups they are in. CONTROLS: a group not chosen adds no one;
// somebody who only wrote to her number is not in it; no full number appears.
func TestHerBookIsTheMembersOfHerGroups(t *testing.T) {
	r, _ := bookRig(t)
	book := r.h.Book(context.Background(), "")
	var words []string
	for _, p := range book {
		words = append(words, p.Words())
	}
	all := strings.Join(words, "; ")
	if len(book) != 6 {
		t.Fatalf("her book: %s", all)
	}
	for _, w := range []string{"Vera Lindqvist (…1111, in Office, Choir)", "Tomas Brand (…2222, in Office)",
		"Jonathan Pierce (…4444, in Choir)", "someone with no name (in Office)"} {
		if !strings.Contains(all, w) {
			t.Errorf("not in her book: %q: %s", w, all)
		}
	}
	if strings.Contains(all, "Greta") || strings.Contains(all, "Ivo") {
		t.Errorf("CONTROL: someone of no group of hers is in her book: %s", all)
	}
	if strings.Contains(all, "491510") {
		t.Errorf("CONTROL: a number is said whole: %s", all)
	}
}

// A name is found loosely; one answering is that person, several are asked about (named, each with an id a send can
// use), none is "isn't in any of my groups". CONTROLS: an exact name beats the loose ones; a contact who wrote to her
// number but is in no group of hers is not found by their full name; a member of a group not chosen is not either.
func TestHerBookFindsAPersonByName(t *testing.T) {
	r, _ := bookRig(t)
	ctx := context.Background()
	for _, c := range []struct{ to, chat string }{
		{"Vera", "491510001111@s.whatsapp.net"},           // a first name
		{"vera lindqvist", "491510001111@s.whatsapp.net"}, // the whole name
		{"Lindquist", "491510001111@s.whatsapp.net"},      // a letter off, as heard
		{"Jon", "491510004444@s.whatsapp.net"},            // the name he writes under, not the start of Jonas's
		{"Jona", ""},                                      // the start of both: asked
		{"Jonathan", "491510004444@s.whatsapp.net"},
		{"Tomas Okafor", "491510003333@s.whatsapp.net"},
		{"4444", "491510004444@s.whatsapp.net"}, // the last digits of the number
	} {
		tg, err := r.h.To(ctx, "", c.to)
		if c.chat == "" {
			if !errors.Is(err, ErrSeveral) {
				t.Errorf("to %q: %+v %v", c.to, tg, err)
			}
			continue
		}
		if err != nil || tg.Chat != c.chat || tg.Kind != Direct {
			t.Errorf("to %q: %+v %v", c.to, tg, err)
		}
	}
	_, err := r.h.To(ctx, "", "Tomas")
	if !errors.Is(err, ErrSeveral) || !strings.Contains(err.Error(), "Tomas Brand (…2222, in Office) [wa-") ||
		!strings.Contains(err.Error(), "Tomas Okafor (…3333, in Office) [wa-") {
		t.Fatalf("two of one name: %v", err)
	}
	id := err.Error()[strings.Index(err.Error(), "Tomas Okafor"):]
	id = id[strings.Index(id, "[")+1 : strings.Index(id, "]")]
	if tg, err := r.h.To(ctx, "", id); err != nil || tg.Chat != "491510003333@s.whatsapp.net" {
		t.Errorf("the one chosen, by the id she gave: %+v %v", tg, err)
	}
	for _, to := range []string{"Ivo Marsh", "Greta Holm", "Zoltan", "Tom Brandt Okafor"} {
		_, err := r.h.To(ctx, "", to)
		if !errors.Is(err, ErrUnknown) || !strings.Contains(err.Error(), to+" isn't in any of my groups") {
			t.Errorf("CONTROL: to %q: %v", to, err)
		}
	}
}

// A channel that cannot list a group's members: her book is who wrote in her groups. CONTROL: who wrote in a group
// not chosen is not.
func TestHerBookWithoutAMemberList(t *testing.T) {
	r, l := bookRig(t)
	l.fail = errors.New("404 no such route")
	r.in(t, `{"chat":"-200","chat_name":"Neighbours","kind":"group","id":"3","sender":"491510005555@s.whatsapp.net","from":"Greta Holm","text":"hi"}`)
	r.wait()
	book := r.h.Book(context.Background(), "")
	if len(book) != 2 || book[0].Name != "Tomas B" || book[1].Name != "Jon" || book[1].Number != "…4444" {
		t.Errorf("her book from who wrote: %+v", book)
	}
}
