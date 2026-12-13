package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Her own messages, not answers (the maintainer, 2026-12-11): "to everybody" is one of her chosen groups, "to a
// person" one of her book (book.go): a member of one of her groups. Nobody else: she never writes to a stranger, nor to
// a group that is not hers, nor to someone who only wrote to her number or is only in the phone's contacts (the user,
// 2026-12-13). Sending is a deed (tell a person, tell a group) that her trust model judges and confirms before it goes
// (app/channels.go).

// Target is whom a message of hers goes to.
type Target struct {
	Channel, Chat, Name string
	Kind                string // Group or Direct
}

// ErrUnknown: not one of her groups and not a person of her book.
var ErrUnknown = errors.New("not one of her groups and not a person of her groups")

// To finds whom "to" names on a channel ("" any of hers): one of her chosen groups by its title; else the one person
// of her book the words name (a name only one answers to, or a book id: book.go). Several answering: ErrSeveral, with
// them named; none: ErrUnknown ("… isn't in any of my groups").
func (h *Hub) To(ctx context.Context, channel, to string) (Target, error) {
	want := strings.TrimSpace(to)
	if want == "" {
		return Target{}, fmt.Errorf("whom to: a group of hers or a person of her groups")
	}
	if channel != "" && h.channel(channel) == nil {
		return Target{}, fmt.Errorf("no channel %q", channel)
	}
	title := groupWords(want)               // "the Pero Theia group": Pero Theia
	for _, c := range h.st.chats(channel) { // her groups, by title (or the id she gave for one: a choice card's)
		if c.Kind == Group && (strings.EqualFold(strings.TrimSpace(c.Name), want) || strings.EqualFold(strings.TrimSpace(c.Name), title) ||
			c.Chat.Chat == want || bookID(c.channel, c.Chat.Chat) == want) && has(h.st.settings(c.channel).Show, c.Chat.Chat) {
			return Target{c.channel, c.Chat.Chat, firstOf(c.Name, c.Chat.Chat), Group}, nil
		}
	}
	p, err := h.person(ctx, channel, want)
	if errors.Is(err, ErrUnknown) { // no name of her book: one close to it (misheard), for the person to say whether they mean it
		if near := h.Near(ctx, channel, want); len(near) > 0 {
			return Target{}, &Near{Words: want, Options: near}
		}
	}
	if err != nil {
		return Target{}, err
	}
	return Target{p.Channel, p.Chat, firstOf(p.Name, p.Number), Direct}, nil
}

// Post sends her own message to t (found by To), kept as hers and shown where the chat is on her screens.
func (h *Hub) Post(ctx context.Context, t Target, text string) error {
	c := h.channel(t.Channel)
	if c == nil {
		return fmt.Errorf("no channel %q", t.Channel)
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("nothing to send")
	}
	if len(text) > MaxText {
		return fmt.Errorf("too long to send (%d bytes, at most %d)", len(text), MaxText)
	}
	return h.sent(ctx, c, Msg{Chat: t.Chat, ChatName: t.Name, Kind: t.Kind}, text, "")
}
