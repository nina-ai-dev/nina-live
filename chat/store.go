package chat

// Her kept messages: one SQLite file of hers (wire/kv, pure Go), not a plugin's. Keys, in one space:
//
//	m␟channel␟chat␟at(8 bytes, big-endian)id   a message (its JSON)
//	c␟channel␟chat                            a chat she has seen (Chat's JSON)
//	s␟channel                                 a channel's settings (Settings' JSON)
//
// A chat keeps its last KeepPerChat messages, none older than KeepFor; a chat silent for longer is forgotten.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/wire/kv"
)

// What she keeps of a chat.
const (
	KeepPerChat = 200
	KeepFor     = 30 * 24 * time.Hour
)

const sep = "\x1f"

// Chat is a chat she has seen on a channel.
type Chat struct {
	Chat     string `json:"chat"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Last     int64  `json:"last"`                // its last message, Unix seconds
	LastFrom string `json:"last_from,omitempty"` // who wrote it
	LastText string `json:"last_text,omitempty"` // its first words
}

type store struct {
	db *kv.DB
	sp *kv.Space
}

// her own space's bounds: 200 messages of 32 KB at most for a few hundred chats
var storeLimits = kv.Limits{Key: kv.MaxKey, Value: 64 << 10, Entries: 500_000, Bytes: 512 << 20}

func openStore(path string) (*store, error) {
	db, err := kv.Open(path)
	if err != nil {
		return nil, err
	}
	sp, err := db.Space("chat", storeLimits)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &store{db: db, sp: sp}, nil
}

func (s *store) close() error { return s.db.Close() }

func msgPrefix(channel, chat string) []byte { return []byte("m" + sep + channel + sep + chat + sep) }

func msgKey(channel string, m Msg) []byte {
	k := msgPrefix(channel, m.Chat)
	k = binary.BigEndian.AppendUint64(k, uint64(m.At))
	return append(k, m.ID...)
}

func chatKey(channel, chat string) []byte { return []byte("c" + sep + channel + sep + chat) }

func setKey(channel string) []byte { return []byte("s" + sep + channel) }

// keep puts a message and its chat's line, and trims the chat to what is kept.
func (s *store) keep(channel string, m Msg, now time.Time) error {
	b, _ := json.Marshal(m)
	if err := s.sp.Set(msgKey(channel, m), b); err != nil {
		return err
	}
	c := Chat{Chat: m.Chat, Name: m.ChatName, Kind: m.Kind, Last: m.At, LastFrom: m.SenderName, LastText: firstWords(m.Text, 80)}
	if m.FromHer && m.SenderName == "" { // her own message carries the account's name (Hub.sent); before, hers
		c.LastFrom = "Nina"
	}
	if old, ok := s.chat(channel, m.Chat); ok {
		if c.Name == "" || m.FromHer { // her answer carries no name of the chat: its own stays
			c.Name = old.Name
		}
		if old.Last > c.Last { // an older message told late: the chat's latest stays
			c.Last, c.LastFrom, c.LastText = old.Last, old.LastFrom, old.LastText
		}
	}
	cb, _ := json.Marshal(c)
	if err := s.sp.Set(chatKey(channel, m.Chat), cb); err != nil {
		return err
	}
	return s.trim(channel, m.Chat, now)
}

// named: a chat known by its name before any message (a group she made), unless already kept.
func (s *store) named(channel, chat, name, kind string, now time.Time) error {
	if _, ok := s.chat(channel, chat); ok {
		return nil
	}
	cb, _ := json.Marshal(Chat{Chat: chat, Name: name, Kind: kind, Last: now.Unix()})
	return s.sp.Set(chatKey(channel, chat), cb)
}

// trim: a chat's messages past its last KeepPerChat, or older than KeepFor, removed.
func (s *store) trim(channel, chat string, now time.Time) error {
	cut := now.Add(-KeepFor).Unix()
	var drop [][]byte
	i := 0
	p := msgPrefix(channel, chat)
	err := s.sp.Scan(p, nil, true, 0, func(k, _ []byte) bool {
		i++
		at := int64(0)
		if len(k) >= len(p)+8 {
			at = int64(binary.BigEndian.Uint64(k[len(p):]))
		}
		if i > KeepPerChat || at < cut {
			drop = append(drop, bytes.Clone(k))
		}
		return true
	})
	for _, k := range drop {
		if e := s.sp.Del(k); e != nil && err == nil {
			err = e
		}
	}
	return err
}

// sweep: every chat trimmed, and a chat silent for longer than KeepFor forgotten.
func (s *store) sweep(now time.Time) {
	type ref struct{ channel, chat string }
	var all []ref
	var gone [][]byte
	cut := now.Add(-KeepFor).Unix()
	s.sp.Scan([]byte("c"+sep), nil, false, 0, func(k, v []byte) bool {
		parts := strings.SplitN(string(k), sep, 3)
		if len(parts) == 3 {
			all = append(all, ref{parts[1], parts[2]})
			var c Chat
			if json.Unmarshal(v, &c) == nil && c.Last < cut {
				gone = append(gone, bytes.Clone(k))
			}
		}
		return true
	})
	for _, r := range all {
		s.trim(r.channel, r.chat, now)
	}
	for _, k := range gone {
		s.sp.Del(k)
	}
}

func (s *store) chat(channel, chat string) (Chat, bool) {
	var c Chat
	b, err := s.sp.Value(chatKey(channel, chat))
	if err != nil || json.Unmarshal(b, &c) != nil {
		return c, false
	}
	return c, true
}

// chats: a channel's chats ("" every channel's: their channel in the map's key), the latest first.
func (s *store) chats(channel string) []chatOn {
	p := "c" + sep
	if channel != "" {
		p += channel + sep
	}
	var out []chatOn
	s.sp.Scan([]byte(p), nil, false, 0, func(k, v []byte) bool {
		parts := strings.SplitN(string(k), sep, 3)
		var c Chat
		if len(parts) == 3 && json.Unmarshal(v, &c) == nil {
			out = append(out, chatOn{parts[1], c})
		}
		return true
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}

type chatOn struct {
	channel string
	Chat
}

// recent: a chat's last n messages, oldest first.
func (s *store) recent(channel, chat string, n int) []Msg {
	var out []Msg
	s.sp.Scan(msgPrefix(channel, chat), nil, true, n, func(_, v []byte) bool {
		var m Msg
		if json.Unmarshal(v, &m) == nil {
			out = append(out, m)
		}
		return true
	})
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// hers: whether id is one of her answers in a chat (of the messages kept there).
func (s *store) hers(channel, chat, id string) bool {
	found := false
	s.sp.Scan(msgPrefix(channel, chat), nil, true, KeepPerChat, func(_, v []byte) bool {
		var m Msg
		if json.Unmarshal(v, &m) == nil && m.ID == id {
			found = m.FromHer
			return false
		}
		return true
	})
	return found
}

// latestFrom: a chat's latest message someone else wrote since since (ok false: none).
func (s *store) latestFrom(channel, chat string, since int64) (Msg, bool) {
	var got Msg
	ok := false
	s.sp.Scan(msgPrefix(channel, chat), nil, true, 0, func(_, v []byte) bool {
		var m Msg
		if json.Unmarshal(v, &m) != nil {
			return true
		}
		if m.At < since {
			return false
		}
		if !m.FromHer {
			got, ok = m, true
			return false
		}
		return true
	})
	return got, ok
}

func (s *store) settings(channel string) Settings {
	st := Defaults()
	if b, err := s.sp.Value(setKey(channel)); err == nil {
		st = Settings{}
		json.Unmarshal(b, &st)
	}
	st.fill()
	return st
}

func (s *store) setSettings(channel string, st Settings) error {
	b, _ := json.Marshal(st)
	return s.sp.Set(setKey(channel), b)
}

func firstWords(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && s[cut]&0xc0 == 0x80 { // not inside a character
		cut--
	}
	return s[:cut] + "…"
}
