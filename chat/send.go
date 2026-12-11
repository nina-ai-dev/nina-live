package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Her own messages, not answers (the maintainer, 2026-12-11): "to everybody" is one of her chosen groups, "to a
// person" a known person: somebody who wrote to her number in their own chat, or somebody of a group of hers (a
// phone book later). Nobody else: she never writes to a stranger, nor to a group that is not hers. Sending is a deed
// (tell a person, tell a group) that her trust model judges and confirms before it goes (app/channels.go).

// Target is whom a message of hers goes to.
type Target struct {
	Channel, Chat, Name string
	Kind                string // Group or Direct
}

// ErrUnknown: not one of her groups and not a known person.
var ErrUnknown = errors.New("not one of her groups and not a person she knows")

// To finds whom "to" names on a channel ("" any of hers): one of her chosen groups by its title, a person by the
// name of their own chat with her number, or a person of a group of hers by the name they write under there.
func (h *Hub) To(channel, to string) (Target, error) {
	want := strings.TrimSpace(to)
	if want == "" {
		return Target{}, fmt.Errorf("whom to: a group of hers or a person she knows")
	}
	if channel != "" && h.channel(channel) == nil {
		return Target{}, fmt.Errorf("no channel %q", channel)
	}
	all := h.st.chats(channel)
	same := func(name, id string) bool { return strings.EqualFold(strings.TrimSpace(name), want) || id == want }
	for _, c := range all { // her groups, then the people's own chats with her
		if c.Kind == Group && same(c.Name, c.Chat.Chat) && has(h.st.settings(c.channel).Show, c.Chat.Chat) {
			return Target{c.channel, c.Chat.Chat, firstOf(c.Name, c.Chat.Chat), Group}, nil
		}
	}
	for _, c := range all {
		if c.Kind == Direct && same(c.Name, c.Chat.Chat) {
			return Target{c.channel, c.Chat.Chat, firstOf(c.Name, c.Chat.Chat), Direct}, nil
		}
	}
	for _, c := range all { // somebody of a group of hers: their own chat is their id on the channel
		if c.Kind != Group || !has(h.st.settings(c.channel).Show, c.Chat.Chat) {
			continue
		}
		for _, m := range h.st.recent(c.channel, c.Chat.Chat, KeepPerChat) {
			if !m.FromHer && !m.Bot && m.Sender != "" && same(m.SenderName, m.Sender) {
				return Target{c.channel, m.Sender, firstOf(m.SenderName, m.Sender), Direct}, nil
			}
		}
	}
	return Target{}, fmt.Errorf("%q: %w", want, ErrUnknown)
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
