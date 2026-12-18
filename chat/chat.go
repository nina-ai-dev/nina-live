// Package chat is her side of every messaging channel (docs/design/channels.md): the people who write to her on
// Telegram, WhatsApp, Messenger…, whichever plugin carries the channel. A channel plugin carries only its transport:
// it tells her that a message arrived (the chat_in facility, or the chat_in action of a process) and sends what she
// asks it to (its /chat/send route). Everything else is here, once for every channel:
//
//   - the message model (Msg): a channel's chat (direct or a group), who wrote, what, when, what it replies to, and
//     whether it names her or replies to her;
//   - the kept messages, in her own store (wire/kv, one file beside her log): 200 a chat at most, 30 days at most;
//   - the answer policy: a direct message, and in a group a message that names her or replies to hers; never her own,
//     never another bot's; only in the chats the person approved (unless they opened the channel to every chat);
//   - throttling: one answer at a time per chat, MinGap apart, PerHour in all for a channel (past it: kept, said on
//     her screens, not answered);
//   - her answer: her task runner's quiet task (Goal), sent back through the channel's plugin, replying to the
//     message in a group; her busy word when no answer came in time;
//   - chat_read for her tasks (ReadTool): one tool for every channel;
//   - her screens: the chats she shows, each new message in them, and the channel's state for its plugin's card;
//   - each channel's settings (Settings), kept in her store.
package chat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Mark begins each of her answers on a channel (U+2063, invisible): a message that begins with it is another Nina's,
// kept and never answered, so two Ninas in one chat do not answer each other for ever.
const Mark = "\u2063"

// Direct and Group are a chat's kinds.
const (
	Direct = "direct"
	Group  = "group"
)

// Msg is one message as a channel tells it and as she keeps it. At is Unix seconds.
type Msg struct {
	Channel     string `json:"channel,omitempty"` // hers: the channel it came on
	Chat        string `json:"chat"`              // the channel's id of the chat
	ChatName    string `json:"chat_name"`         // a group's title, a person's name
	Kind        string `json:"kind"`              // direct | group
	ID          string `json:"id"`                // the channel's id of the message (in its chat)
	Sender      string `json:"sender"`            // the channel's id of who wrote it
	SenderName  string `json:"from"`              // their name
	Text        string `json:"text"`              // its text, or a caption
	Type        string `json:"type"`              // text | voice | image | video | document | sticker | other
	At          int64  `json:"at"`                // when, Unix seconds
	ReplyTo     string `json:"reply_to,omitempty"`
	ReplyToHer  bool   `json:"reply_to_her,omitempty"` // it replies to one of hers
	MentionsHer bool   `json:"mentions_her,omitempty"` // it names her as the channel does (@her, a mention of her account)
	FromHer     bool   `json:"me,omitempty"`           // hers (sent by her, through this channel)
	// Joined: how many of their messages this turn holds (those that came while she answered, taken up together;
	// Text their words, one a line); 0 or 1: one
	Joined    int  `json:"joined,omitempty"`
	Self      bool `json:"self,omitempty"`   // the number's chat with itself (as the channel tells; answered as any direct chat)
	Bot       bool `json:"bot,omitempty"`    // written by a bot: kept, never answered
	Addressed bool `json:"to_her,omitempty"` // hers to answer, as the policy found
}

// Limits of what a channel tells.
const (
	MaxID   = 128      // a chat's, a message's, a sender's id
	MaxName = 256      // a chat's or a sender's name
	MaxText = 32 << 10 // a message's text
)

// Parse reads a message as a channel tells it (its JSON, Msg's fields) and checks it.
func Parse(b []byte) (Msg, error) {
	var m Msg
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, fmt.Errorf("a message's JSON: %v", err)
	}
	m.Channel, m.Addressed = "", false // hers to say
	if m.Type == "" {
		m.Type = "text"
	}
	switch {
	case !idOK(m.Chat):
		return m, errors.New("a message's chat: an id of 1 to 128 printable bytes")
	case !idOK(m.ID):
		return m, errors.New("a message's id: 1 to 128 printable bytes")
	case m.Sender != "" && !idOK(m.Sender), m.ReplyTo != "" && !idOK(m.ReplyTo):
		return m, errors.New("a message's sender or reply_to: up to 128 printable bytes")
	case m.Kind != Direct && m.Kind != Group:
		return m, errors.New(`a message's kind: "direct" or "group"`)
	case len(m.ChatName) > MaxName || len(m.SenderName) > MaxName:
		return m, errors.New("a message's chat_name or from: 256 bytes at most")
	case len(m.Text) > MaxText:
		return m, errors.New("a message's text: 32 KB at most")
	}
	return m, nil
}

func idOK(s string) bool {
	if s == "" || len(s) > MaxID {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	return true
}

// Settings are one channel's, kept in her store; the person changes them on its plugin's card and her home card
// (chat_set). Whom she answers (the maintainer, 2026-12-09): while her answering switch is on (her home card), direct
// messages, and in the groups the person chose (Show: on her screens) what is meant for her (it names her, or replies
// to hers); off, no one: the switch says whether she communicates (the person does not talk to her through the
// channel). On the person's own number she is their secretary; on a number of her own, active in its chats or not.
// Nothing is approved chat by chat: choosing a group, and the switch, are the choice.
type Settings struct {
	Show   []string `json:"show,omitempty"`   // the groups (ids) that are hers: on her screens, answered when meant for her
	Silent bool     `json:"silent,omitempty"` // her answering switch off (her home card): she answers no one
	Names  []string `json:"names,omitempty"`  // words naming her in a group (default: nina)
	// Owner: the owner's own direct chat on this channel (their number): their messages are their own words; the
	// number's chat with itself always is (on the owner's own number, secretary mode). Anyone else's are not.
	Owner string `json:"owner,omitempty"`
	// Account: the account's own name on the channel, as its people see it ("Vlad" on a person's number, "Nina Pero
	// TM" on hers; its plugin tells it): the name her messages there carry, whoever is here (the user, 2026-12-18:
	// a persona never renames the account).
	Account string `json:"account,omitempty"`
	MinGap  int    `json:"min_gap"`  // seconds between two answers in one chat (default 10)
	PerHour int    `json:"per_hour"` // answers an hour in all on this channel (default 30)
}

// Defaults: no group chosen, answering, 10 s apart, 30 an hour.
func Defaults() Settings {
	return Settings{Names: []string{"nina"}, MinGap: 10, PerHour: 30}
}

func (s *Settings) fill() {
	d := Defaults()
	if len(s.Names) == 0 {
		s.Names = d.Names
	}
	if s.MinGap <= 0 {
		s.MinGap = d.MinGap
	}
	if s.PerHour <= 0 {
		s.PerHour = d.PerHour
	}
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func toggle(l []string, s string, on bool) []string {
	out := l[:0:0]
	for _, x := range l {
		if x != s {
			out = append(out, x)
		}
	}
	if on {
		out = append(out, s)
	}
	return out
}

// namesRe matches a word that names her (whole words, any case).
func namesRe(names []string) *regexp.Regexp {
	var q []string
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			q = append(q, regexp.QuoteMeta(strings.ToLower(n)))
		}
	}
	if len(q) == 0 {
		return nil
	}
	return regexp.MustCompile(`(^|[^\pL\pN_])(` + strings.Join(q, "|") + `)($|[^\pL\pN_])`)
}

// Busy is her word when no answer came in time (her models overloaded).
const Busy = "Sorry, I can't think straight right now (my models are overloaded). Please ask me again in a few minutes."

// Goal is her task for a message she answers, as me (who is here: Nina, or one standing in: how she speaks), on the
// account (whose name her messages carry there): who wrote, where, what, and the chat's last messages (recent, oldest
// first, the message last).
func Goal(title, me, account string, m Msg, recent []Msg) string {
	where := "directly"
	if m.Kind == Group {
		where = fmt.Sprintf("in the %s group %q", title, m.ChatName)
	}
	said, each := fmt.Sprintf("%q", m.Text), ""
	if words := strings.Split(m.Text, "\n"); m.Joined > 1 && len(words) == m.Joined {
		// the lab's L9 (s-d94b4fc0, 2026-12-18): two questions joined as one quoted text got one answer, the last's
		items := make([]string, len(words))
		for i, w := range words {
			items[i] = fmt.Sprintf("%d. %q", i+1, w)
		}
		said = fmt.Sprintf("%d messages, while you were answering\n%s", m.Joined, strings.Join(items, "\n"))
		each = fmt.Sprintf(" that answers each of their %d messages", m.Joined)
	}
	switch m.Type {
	case "voice":
		said = "a voice message (you cannot listen to voice messages yet: say so briefly)"
	case "image", "video", "document", "sticker":
		said = "a " + m.Type
		if m.Text != "" {
			said += fmt.Sprintf(" with the caption %q", m.Text)
		}
	}
	var lines []string
	for _, r := range recent {
		lines = append(lines, Line(r, "you ("+account+")"))
	}
	return fmt.Sprintf("%s: %s wrote to you %s: %s.\nThe chat's last messages, oldest first:\n%s\n"+
		"Answer them as %s in one short %s message%s: plain text, no markdown, in their language. Use your tools "+
		"when the request needs them (the calendar, the tasks, timers, the web). Your answer is sent as it is: only the message.",
		title, firstOf(m.SenderName, "someone"), where, said, strings.Join(lines, "\n"), me, title, each)
}

// Line is one message as she reads it: "- Ana (Mon 15:04): text".
func Line(m Msg, me string) string {
	who := firstOf(m.SenderName, "someone")
	if m.FromHer {
		who = me
	}
	t := m.Text
	if t == "" {
		t = "[" + m.Type + "]"
	} else if m.Type != "text" {
		t = "[" + m.Type + "] " + t
	}
	return fmt.Sprintf("- %s (%s): %s", who, time.Unix(m.At, 0).Local().Format("Mon 15:04"), t)
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
