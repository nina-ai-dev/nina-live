package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Her book of people on a channel (the user, 2026-12-13: she said "cannot send" for a name said shorter than the
// one she knew, and mixed two people of one name): a person is in it only as a member of one of her groups, the
// groups the person chose for her (Settings.Show). Nobody else is hers to write to: someone who wrote to her number
// but is in none of her groups, or is only in the phone's contacts, is not in it ("isn't in any of my groups").
// Members come from the channel when it can list a group's (MemberLister: the WhatsApp module), and from who wrote in
// her groups; their names are the ones they write under there. A name is found loosely (a first or last name, its
// start, a letter off); several people answering to it are asked about, never guessed between; a send names one
// person, by name when only one answers, else by the book's id.

// Member is a group member as a channel lists them.
type Member struct {
	ID   string `json:"id"`   // the channel's id of the person (their own chat's)
	Name string `json:"name"` // the name they write under ("" none seen)
}

// MemberLister: a channel that lists a group's members.
type MemberLister interface {
	Members(ctx context.Context, group string) ([]Member, error)
}

// Person is one of her book.
type Person struct {
	ID      string   // the book's id ("wa-…"): what a send names when a name is not enough
	Channel string   // the channel
	Chat    string   // the channel's id of their own chat
	Name    string   // the name they write under ("" none seen)
	Number  string   // their number, masked but for its last four ("" none known)
	Groups  []string // her groups they are in, by title
	names   []string // every name they were seen under (found by any; Name the longest)
}

// Words: a person as she names them: "Vlad Ivanov (…4567, in OSMI)".
func (p Person) Words() string {
	n := p.Name
	if n == "" {
		n = "someone with no name"
	}
	var in []string
	if p.Number != "" {
		in = append(in, p.Number)
	}
	if len(p.Groups) > 0 {
		in = append(in, "in "+strings.Join(p.Groups, ", "))
	}
	if len(in) > 0 {
		n += " (" + strings.Join(in, ", ") + ")"
	}
	return n
}

// ErrSeveral: more than one person of her book answers to the name.
var ErrSeveral = errors.New("several people of her groups answer to it")

// Several is ErrSeveral with the people who answer, for a card to choose among them (nina-live core/which.go).
type Several struct {
	Words  string
	People []Person
}

func (e *Several) Error() string {
	var ws []string
	for _, p := range e.People {
		ws = append(ws, p.Words()+" ["+p.ID+"]")
	}
	return fmt.Sprintf("%q could be %s: ask which, then send to that one's id: %v", strings.TrimSpace(e.Words), strings.Join(ws, "; or "), ErrSeveral)
}

func (e *Several) Unwrap() error { return ErrSeveral }

// bookID: a person's id in her book, from their channel and chat (stable, no number in it).
func bookID(channel, chat string) string {
	s := sha256.Sum256([]byte(channel + "\x00" + chat))
	return "wa-" + hex.EncodeToString(s[:5])
}

// masked: a number from a chat's id ("491511234567@s.whatsapp.net", "+49…"), all but its last four hidden; "" when
// the id carries no number (a LID).
func masked(chat string) string {
	user, server, _ := strings.Cut(chat, "@")
	if server != "" && server != "s.whatsapp.net" && server != "c.us" {
		return ""
	}
	digits := strings.TrimPrefix(user, "+")
	for _, r := range digits {
		if r < '0' || r > '9' {
			return ""
		}
	}
	if len(digits) < 6 {
		return ""
	}
	return "…" + digits[len(digits)-4:]
}

// Book: the people of her groups on a channel ("" every channel of hers), each once.
func (h *Hub) Book(ctx context.Context, channel string) []Person {
	byID := map[string]*Person{}
	var order []string
	put := func(ch, chat, name, group string) {
		if chat == "" {
			return
		}
		id := bookID(ch, chat)
		p := byID[id]
		if p == nil {
			p = &Person{ID: id, Channel: ch, Chat: chat, Number: masked(chat)}
			byID[id] = p
			order = append(order, id)
		}
		if n := strings.TrimSpace(name); n != "" && !has(p.names, n) {
			p.names = append(p.names, n)
			if len(n) > len(p.Name) {
				p.Name = n
			}
		}
		if group != "" && !has(p.Groups, group) {
			p.Groups = append(p.Groups, group)
		}
	}
	chans := []string{channel}
	if channel == "" {
		chans = h.Channels()
	}
	for _, chName := range chans {
		ch := h.channel(chName)
		shown := append([]string(nil), h.st.settings(chName).Show...)
		sort.Strings(shown)         // the same book, said the same way, every time
		for _, gid := range shown { // her groups: those the person chose, seen in a message or not
			title := "" // a group not yet seen in a message: no title to say (its id is no word)
			if c, ok := h.st.chat(chName, gid); ok && c.Name != gid {
				title = c.Name
			}
			names := map[string]string{} // who wrote there, by the name they write under
			for _, m := range h.st.recent(chName, gid, KeepPerChat) {
				if !m.FromHer && !m.Bot && m.Sender != "" && m.SenderName != "" {
					names[m.Sender] = m.SenderName
				}
			}
			listed := false
			if ch != nil {
				if ml, ok := ch.send.(MemberLister); ok {
					if ms, err := ml.Members(ctx, gid); err == nil {
						listed = true
						for _, m := range ms {
							put(chName, m.ID, m.Name, title)
							put(chName, m.ID, names[m.ID], title) // and the name they write under there
						}
					}
				}
			}
			if !listed { // a channel that cannot list them: who wrote there
				ids := make([]string, 0, len(names))
				for id := range names {
					ids = append(ids, id)
				}
				sort.Strings(ids)
				for _, id := range ids {
					put(chName, id, names[id], title)
				}
			}
		}
	}
	out := make([]Person, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out
}

// Find: her book's people who answer to the words (every word one of their name's, its start, or a letter off a word
// of five letters or more; or the last digits of their number; or their book id), the closest first.
func (h *Hub) Find(ctx context.Context, channel, words string) []Person {
	q := strings.ToLower(strings.TrimSpace(words))
	if q == "" {
		return nil
	}
	type scored struct {
		p Person
		d int
	}
	var hits []scored
	for _, p := range h.Book(ctx, channel) {
		if q == p.ID {
			return []Person{p}
		}
		if d, ok := nameMatch(q, p); ok {
			hits = append(hits, scored{p, d})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].d < hits[j].d })
	if len(hits) > 1 && hits[0].d == 0 && hits[1].d > 0 { // one answers to it exactly, the others only loosely
		hits = hits[:1]
	}
	out := make([]Person, 0, len(hits))
	for _, x := range hits {
		out = append(out, x.p)
	}
	return out
}

// nameMatch: every word of q is a word of the person's name (0), its start (1), or a letter off it (2, words of five
// letters or more); or q is the last four or more digits of their number. → how loosely.
func nameMatch(q string, p Person) (int, bool) {
	if digits := strings.TrimLeft(strings.ReplaceAll(q, " ", ""), "+"); len(digits) >= 4 && allDigits(digits) {
		user, _, _ := strings.Cut(p.Chat, "@")
		return 1, strings.HasSuffix(strings.TrimPrefix(user, "+"), digits)
	}
	best, found := 0, false
	for _, n := range p.names {
		if d, ok := wordsMatch(q, strings.Fields(strings.ToLower(n))); ok && (!found || d < best) {
			best, found = d, true
		}
	}
	return best, found
}

// wordsMatch: every word of q is one of names (0), its start (1), or a letter off it (2, words of five letters or more).
func wordsMatch(q string, names []string) (int, bool) {
	if len(names) == 0 {
		return 0, false
	}
	score := 0
	for _, w := range strings.Fields(q) {
		best := -1
		for _, n := range names {
			switch {
			case n == w:
				best = 0
			case best != 0 && len(w) >= 2 && strings.HasPrefix(n, w):
				best = 1
			case best < 0 && len([]rune(w)) >= 5 && edits(w, n) <= 1:
				best = 2
			}
		}
		if best < 0 {
			return 0, false
		}
		score += best
	}
	return score, true
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// edits: the Levenshtein distance between a and b, by letters.
func edits(a, b string) int {
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(x); i++ {
		prev := row[0]
		row[0] = i
		for j := 1; j <= len(y); j++ {
			cur := row[j]
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			row[j] = min(row[j]+1, row[j-1]+1, prev+cost)
			prev = cur
		}
	}
	return row[len(y)]
}

// person: the one person of her book the words name (a name only one answers to, or a book id); else why not.
func (h *Hub) person(ctx context.Context, channel, words string) (Person, error) {
	found := h.Find(ctx, channel, words)
	switch len(found) {
	case 0:
		return Person{}, fmt.Errorf("%s isn't in any of my groups: %w", strings.TrimSpace(words), ErrUnknown)
	case 1:
		return found[0], nil
	}
	return Person{}, &Several{Words: words, People: found}
}

// GroupEntry is one of her chosen groups as her book names it (the People card's groups).
type GroupEntry struct {
	ID      string // the book's id (wa-…), as a person's: no number in it
	Channel string
	Chat    string // the channel's id of the group
	Name    string // its title ("" none seen yet)
	Members int    // how many of her book are in it
}

// Groups: her chosen groups on a channel ("" every channel of hers), by title.
func (h *Hub) Groups(ctx context.Context, channel string) []GroupEntry {
	n := map[string]int{}
	for _, p := range h.Book(ctx, channel) {
		for _, g := range p.Groups {
			n[p.Channel+"\x00"+g]++
		}
	}
	chans := []string{channel}
	if channel == "" {
		chans = h.Channels()
	}
	var out []GroupEntry
	for _, ch := range chans {
		for _, gid := range h.st.settings(ch).Show {
			name := ""
			if c, ok := h.st.chat(ch, gid); ok && c.Name != gid {
				name = c.Name
			}
			out = append(out, GroupEntry{ID: bookID(ch, gid), Channel: ch, Chat: gid, Name: name, Members: n[ch+"\x00"+name]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Lookup: a person or a group of her book by its id (false: none such now).
func (h *Hub) Lookup(ctx context.Context, id string) (*Person, *GroupEntry, bool) {
	for _, p := range h.Book(ctx, "") {
		if p.ID == id {
			p := p
			return &p, nil, true
		}
	}
	for _, g := range h.Groups(ctx, "") {
		if g.ID == id {
			g := g
			return nil, &g, true
		}
	}
	return nil, nil, false
}

// Plugin: the plugin a channel of hers is ("" none).
func (h *Hub) Plugin(channel string) string {
	if c := h.channel(channel); c != nil {
		return c.plugin
	}
	return ""
}

// NearOption is a group or a person of her book whose name is close to words that name nothing in it.
type NearOption struct {
	ID      string // the book's id (wa-…): what a choice sends to again
	Channel string
	Name    string
	Kind    string // Group or Direct
	Detail  string // what tells it apart: "a group", a number's last four and their groups
}

// Near is ErrUnknown with the names close to the words (speech mishears a name: "Parul Taiya" for the group Pero
// Theia, Pascal 2026-12-13): never sent to as they are; the person is asked whether they mean one (a choice card).
type Near struct {
	Words   string
	Options []NearOption
}

func (e *Near) Error() string {
	var ws []string
	for _, o := range e.Options {
		ws = append(ws, o.Name+" ("+o.Detail+") ["+o.ID+"]")
	}
	return fmt.Sprintf("%q is not a name of her book; close to it: %s. Ask the person whether they mean one, then send to "+
		"that one's id; never to a name they did not confirm: %v", strings.TrimSpace(e.Words), strings.Join(ws, "; or "), ErrUnknown)
}

func (e *Near) Unwrap() error { return ErrUnknown }

// MaxNear: at most this many close names offered
const MaxNear = 3

// Near: her groups and the people of her book whose names are close to words (none answering them as Find does),
// the closest first: letters a few off (at most max(2, a third of the name's)), or alike in sound (Soundex's classes,
// as the Google plugin's book compares addresses: at most one apart). For the person to confirm, never to send to.
func (h *Hub) Near(ctx context.Context, channel, words string) []NearOption {
	q := nameKey(groupWords(words))
	if len([]rune(q)) < 3 {
		return nil
	}
	type scored struct {
		o    NearOption
		s, d int
	}
	var hits []scored
	try := func(o NearOption) {
		if s, d, ok := closeName(q, nameKey(o.Name)); ok {
			hits = append(hits, scored{o, s, d})
		}
	}
	for _, g := range h.Groups(ctx, channel) {
		if g.Name != "" {
			try(NearOption{ID: g.ID, Channel: g.Channel, Name: g.Name, Kind: Group, Detail: "a group"})
		}
	}
	for _, p := range h.Book(ctx, channel) {
		var d []string
		if p.Number != "" {
			d = append(d, p.Number)
		}
		if len(p.Groups) > 0 {
			d = append(d, "in "+strings.Join(p.Groups, ", "))
		}
		try(NearOption{ID: p.ID, Channel: p.Channel, Name: p.Name, Kind: Direct, Detail: strings.Join(d, ", ")})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].s != hits[j].s {
			return hits[i].s < hits[j].s
		}
		return hits[i].d < hits[j].d
	})
	var out []NearOption
	for _, x := range hits {
		if len(out) == MaxNear {
			break
		}
		out = append(out, x.o)
	}
	return out
}

// groupWords: the words without what only says it is a group ("the …", "… group", "… chat")
func groupWords(w string) string {
	w = strings.TrimSpace(w)
	low := strings.ToLower(w)
	if strings.HasPrefix(low, "the ") {
		w, low = strings.TrimSpace(w[4:]), low[4:]
	}
	for _, suf := range []string{" group", " chat", " group chat"} {
		if strings.HasSuffix(low, suf) && len(low) > len(suf) {
			w, low = strings.TrimSpace(w[:len(w)-len(suf)]), low[:len(low)-len(suf)]
		}
	}
	return w
}

// nameKey: a name's letters and digits only, lower case ("Pero Theia": perotheia)
func nameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// closeName: q close to a name's key k: its letters at most max(2, a third of k's) apart, or their sound keys at most
// one apart (k's of three or more, about as long). s: how far in sound, d: in letters (the closest first).
func closeName(q, k string) (s, d int, ok bool) {
	if k == "" {
		return 0, 0, false
	}
	d = edits(q, k)
	sq, sk := soundKey(q), soundKey(k)
	s = edits(sq, sk)
	byLetters := d <= max(2, len([]rune(k))/3)
	bySound := len(sk) >= 3 && s <= 1 && abs(len(sq)-len(sk)) <= 1
	return s, d, byLetters || bySound
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// soundKey: a word's sound-alike key: Soundex's classes over every letter (a..z), the vowels and h, w, y dropped,
// repeats collapsed, digits kept (nina-google-plugin's sound): "Parul Taiya" and "Pero Theia" are a letter apart
func soundKey(s string) string {
	const classes = "01230120022455012623010202"
	var b []byte
	last := byte(0)
	for _, r := range s {
		var code byte
		switch {
		case r >= 'a' && r <= 'z':
			code = classes[r-'a']
		case r >= '0' && r <= '9':
			code = byte(r)
		default:
			continue
		}
		if code == '0' {
			last = 0
			continue
		}
		if code != last {
			b = append(b, code)
		}
		last = code
	}
	return string(b)
}
