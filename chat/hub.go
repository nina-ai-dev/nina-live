package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
)

// Sender is a channel's plugin as she sends through it.
type Sender interface {
	// Send posts text to a chat (replyTo: the message it answers, "" none): the channel's id of her message.
	Send(ctx context.Context, chat, text, replyTo string) (string, error)
	// Typing shows that she is writing there (where the channel can; a failure is ignored).
	Typing(ctx context.Context, chat string)
}

// Hooks are what the hub needs of her.
type Hooks struct {
	Task func(ctx context.Context, goal string) (string, error) // her quiet task: its result is the answer
	// Cards: her questions open now, as a direct chat's task is told them (numbered); never a group's ("": none)
	Cards  func() string
	Event  func(plugin, kind string, data map[string]any) // her screens: an event of the channel's plugin
	Strain func(err error)                                // a failure to answer (her models busy…)
	Logf   func(string, ...any)
	Now    func() time.Time
	// Confirm: a message's words told to her questions before a held call (core ConfirmFrom) with where they came from:
	// direct (a known person's direct message: their own chat with her number, or somebody of a group of hers) or
	// group_chat (never a person's yes: her rules refuse it). → whether the words were taken as an answer.
	Confirm func(via, words string) bool
	// Here: who is here (her persona, or one standing in for her): the name she goes by, the names that call her, and
	// the other personas' names, which are not hers while it is here (nil: Nina, the channel's names alone).
	Here func() (name string, names, others []string)
}

// sleep waits out a chat's MinGap (a test's: none).
var sleep = time.Sleep

// AnswerIn is how long her task has to answer; past it her busy word is sent.
var AnswerIn = 100 * time.Second

// TypingEvery: her "typing" sign again while she writes (WhatsApp's fades in about 25 s; the maintainer, 2026-12-09:
// it vanished while a slow model still wrote, and looked dropped).
var TypingEvery = 20 * time.Second

// Hub is her side of every channel.
type Hub struct {
	h  Hooks
	st *store

	mu    sync.Mutex
	chans map[string]*channel
	swept time.Time
	wg    sync.WaitGroup
}

type channel struct {
	name, title, plugin string
	send                Sender
	set                 Settings
	names               *regexp.Regexp
	last                map[string]time.Time // per chat: her last answer
	busy                map[string]bool      // per chat: an answer under way
	queued              map[string][]Msg     // per chat: messages come while she answers, taken up when it is out
	run                 map[string]*run      // per chat: her answers in a row with nobody else writing (loop guard)
	hour                []time.Time          // her answers in the last hour
}

// Open opens her store of kept messages at path (made, mode 600, when new).
func Open(path string, h Hooks) (*Hub, error) {
	st, err := openStore(path)
	if err != nil {
		return nil, fmt.Errorf("her chats' store: %w", err)
	}
	if h.Now == nil {
		h.Now = time.Now
	}
	if h.Logf == nil {
		h.Logf = func(string, ...any) {}
	}
	return &Hub{h: h, st: st, chans: map[string]*channel{}}, nil
}

// Close closes her store once the answers under way are done.
func (h *Hub) Close() error {
	h.wg.Wait()
	return h.st.close()
}

// Channel names: lower-case letters, digits and "-", at most 32.
func nameOK(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// Title is a channel's name as she says it ("telegram": Telegram) when its plugin gives none.
func Title(name string) string {
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// Attach is a channel's plugin (its process or module started): what it tells comes in under name, her answers go
// out through send.
func (h *Hub) Attach(name, title, plugin string, send Sender) error {
	if !nameOK(name) {
		return fmt.Errorf("channel %q: lower-case letters, digits and -", name)
	}
	if title == "" {
		title = Title(name)
	}
	set := h.st.settings(name)
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.chans[name]
	if c == nil {
		c = &channel{last: map[string]time.Time{}, busy: map[string]bool{}, queued: map[string][]Msg{}, run: map[string]*run{}}
		h.chans[name] = c
	}
	c.name, c.title, c.plugin, c.send, c.set, c.names = name, title, plugin, send, set, namesRe(set.Names)
	return nil
}

// Screen tells her screens the channel's shown chats (the event "chat"), as each message to them does: at its
// attach, so a page loading later finds them (none shown: the chats empty).
func (h *Hub) Screen(name string) {
	if c := h.channel(name); c != nil {
		h.screen(c)
	}
}

// Detach: the channel's plugin gone (its messages stay kept, and readable).
func (h *Hub) Detach(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.chans, name)
}

// Channels: the attached channels' names, sorted.
func (h *Hub) Channels() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for n := range h.chans {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (h *Hub) channel(name string) *channel {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.chans[name]
}

// What In did with a message.
const (
	Kept      = "kept"
	Answering = "answering"
)

// In is a message a channel tells (its JSON, Msg's fields): kept, shown, and answered when it is hers to answer. Its
// result says which: "answering", "kept", or "kept: " and why she does not answer it.
func (h *Hub) In(name string, b []byte) (string, error) {
	c := h.channel(name)
	if c == nil {
		return "", fmt.Errorf("chat_in: %q is not a channel of hers", name)
	}
	m, err := Parse(b)
	if err != nil {
		return "", fmt.Errorf("chat_in: %v", err)
	}
	now := h.h.Now()
	if m.At <= 0 {
		m.At = now.Unix()
	}
	m.Channel = name
	if t, ok := strings.CutPrefix(m.Text, Mark); ok { // another Nina's answer: kept, never answered (two Ninas in a chat
		m.Text, m.Bot = t, true // answered each other for ever: the maintainer's group, 2026-12-09)
	}
	if m.ReplyTo != "" && h.st.hers(name, m.Chat, m.ReplyTo) { // a reply to one of her answers, whoever the channel
		m.ReplyToHer = true // says it quotes (on the person's own number, a reply to their message is not one to her)
	}
	h.mu.Lock()
	set, names := c.set, c.names
	h.mu.Unlock()
	names = h.namesNow(set, names)
	why := addressed(&m, set, names)
	h.someoneElse(c, m)
	if err := h.st.keep(name, m, now); err != nil {
		h.h.Logf("chat %s: a message not kept: %v", name, err)
	}
	h.sweep(now)
	if now.Unix()-m.At > int64(KeepFor/time.Second) { // older than she keeps (a channel's backlog told again): neither
		return Kept + ": older than she keeps, not answered", nil // answered nor a yes to her question (CI, 2026-12-12)
	}
	if has(set.Show, m.Chat) {
		h.event(c, "chat_message", map[string]any{"channel": name, "msg": m})
		h.screen(c)
	}
	if m.Addressed && h.h.Confirm != nil && !m.FromHer && !m.Bot && strings.TrimSpace(m.Text) != "" {
		switch h.via(name, m, set.Show) {
		case "direct":
			if h.h.Confirm("direct", m.Text) {
				return Kept + ": an answer to her question", nil
			}
		case "group_chat":
			h.h.Confirm("group_chat", m.Text) // told, and refused by her rules: a group's message answers nothing
		}
	}
	if !m.Addressed {
		if why == "" {
			return Kept, nil
		}
		return Kept + ": " + why, nil
	}
	if why := h.ask(c, m); why != "" {
		return Kept + ": " + why, nil
	}
	return Answering, nil
}

// Turn: the message a task answers, as her trust model reads it: where it came from (direct: a known person's direct
// message; group_chat: a group's; "": a stranger's) and its words. A known person's direct request is their own turn
// (their request is the yes for the deed it names); a group's never is.
type Turn struct {
	Via, Words, Channel, Chat string
	Owner                     bool         // the owner's own direct message (Settings.Owner, or the number's own chat)
	answered                  *atomic.Bool // its answer went, by a send in its task (Sent): the task's own is not sent again
}

// Reading: a task's context with its turn's reading, the voice's contract (dialoguegate: force, quote): a request,
// its words heard only when they are the owner's own; anyone else's (a known person's, a group's, a stranger's) are
// none, so her rules hold a deed they ask for (agency's unheard) and the owner's yes is asked, a group's yes being
// mute (s-d94b4fc0, nina-controller 2026-12-18: a chat task's calls carried no reading, so a deed in it went as a
// routine's step, whoever wrote).
func (tr Turn) Reading(ctx context.Context) context.Context {
	q := dialoguegate.QuoteNone
	if tr.Owner {
		q = dialoguegate.QuoteHeard
	}
	return dialoguegate.WithQuote(dialoguegate.WithForce(ctx, dialoguegate.Request), q)
}

// Sent: her message went to t in the turn's task; when it Answers the turn it is the turn's answer (one turn, one
// answer in its chat: Pascal, 2026-12-17, a send to the person and then the task's answer, two of one thing).
func (tr Turn) Sent(t Target) {
	if tr.answered != nil && tr.Answers(t) {
		tr.answered.Store(true)
	}
}

// Answers: a send to t goes back where this turn's message was written: a known person's direct chat, or the group
// where she was addressed. That message is its provenance (dialogue's requested), not her reading of it; it is the
// turn's answer, as the one she gives when her task ends (Pascal's lib, 2026-12-18: in a group, her send to the group
// was held for a yes while her task's answer to it went). Never a send to anyone else or to another chat, nor in a
// stranger's turn.
func (tr Turn) Answers(t Target) bool {
	if tr.Chat == "" || t.Channel != tr.Channel || t.Chat != tr.Chat {
		return false
	}
	return tr.Via == ViaDirect && t.Kind == Direct || tr.Via == ViaGroup && t.Kind == Group
}

type turnKey struct{}

// WithTurn: the message behind a task's goal, on its context.
func WithTurn(ctx context.Context, t Turn) context.Context {
	return context.WithValue(ctx, turnKey{}, t)
}

// TurnOf: the message behind a task's goal (false: none).
func TurnOf(ctx context.Context) (Turn, bool) { t, ok := ctx.Value(turnKey{}).(Turn); return t, ok }

// Where a message came from, as her trust model names it (the ontology's via): a known person's direct message, a
// group's message; "" a stranger's.
const (
	ViaDirect = "direct"
	ViaGroup  = "group_chat"
)

// via: where a message came from, as her trust model names it.
func (h *Hub) via(channel string, m Msg, groups []string) string {
	switch {
	case m.Kind == Group:
		return ViaGroup
	case m.Self || h.known(channel, m.Sender, groups):
		return ViaDirect
	}
	return ""
}

// known: the sender is somebody of a group of hers (shown), as the channel names them there.
func (h *Hub) known(channel, sender string, groups []string) bool {
	if sender == "" {
		return false
	}
	for _, g := range groups {
		for _, m := range h.st.recent(channel, g, KeepPerChat) {
			if m.Sender == sender && !m.FromHer {
				return true
			}
		}
	}
	return false
}

// namesNow: the words that name her in a group now. On a number of her own (its names are one of her personas'):
// the channel's and who is here's own, another persona's never (Elio standing in answers to "Elio", not to "Nina":
// the plan of s-d94b4fc0). On a person's own number (secretary mode: its names are theirs, "Vlad"): the channel's
// alone, whoever is here (the user, 2026-12-18).
func (h *Hub) namesNow(set Settings, channels *regexp.Regexp) *regexp.Regexp {
	if h.h.Here == nil {
		return channels
	}
	_, mine, others := h.h.Here()
	not, hers := map[string]bool{}, map[string]bool{}
	for _, o := range others {
		not[strings.ToLower(strings.TrimSpace(o))] = true
		hers[strings.ToLower(strings.TrimSpace(o))] = true
	}
	for _, o := range mine {
		hers[strings.ToLower(strings.TrimSpace(o))] = true
	}
	own := false
	for _, w := range set.Names {
		own = own || hers[strings.ToLower(strings.TrimSpace(w))]
	}
	if !own {
		return channels
	}
	var words []string
	for _, w := range append(append([]string(nil), set.Names...), mine...) {
		if !not[strings.ToLower(strings.TrimSpace(w))] {
			words = append(words, w)
		}
	}
	return namesRe(words)
}

// herName: who is here (how she speaks), "Nina" without one.
func (h *Hub) herName() string {
	if h.h.Here != nil {
		if n, _, _ := h.h.Here(); strings.TrimSpace(n) != "" {
			return n
		}
	}
	return "Nina"
}

// accountName: the name her messages carry on a channel: its account's own (Settings.Account), "Nina" before its
// plugin told it. Never who is here's (a persona does not rename the account).
func (h *Hub) accountName(channel string) string {
	if c := h.channel(channel); c != nil {
		h.mu.Lock()
		a := c.set.Account
		h.mu.Unlock()
		if a != "" {
			return a
		}
	}
	return "Nina"
}

// addressed: whether a message is hers to answer (m.Addressed), and when it names her but she will not, why.
func addressed(m *Msg, set Settings, names *regexp.Regexp) string {
	if m.FromHer || m.Bot {
		return ""
	}
	if m.Kind == Group && !(m.MentionsHer || m.ReplyToHer || (names != nil && names.MatchString(strings.ToLower(m.Text)))) {
		return ""
	}
	switch {
	case set.Silent:
		return "her answering switch off"
	case m.Kind == Group && !has(set.Show, m.Chat):
		return "a group not chosen"
	}
	m.Addressed = true
	return ""
}

// The loop guard (nina-controller and the user, 2026-12-13, before she can make groups): another Nina's answers
// carry her mark and a bot's are the channel's to say (both kept, never answered: In); but a Nina whose mark is lost
// (an older one, a channel that strips it) looks like a person, and two of them answer each other for ever. So in a
// chat she answers at most MaxRun times in a row while nobody else writes there: a run ends when someone she has not
// answered in it writes (a person joining in), or when the chat has been quiet RunQuiet since her last answer. Past
// MaxRun she keeps the messages and says so on her screens, and the other side, unanswered, stops too. The number's
// own chat (the person themselves) is never held.
var (
	MaxRun   = 8
	RunQuiet = 10 * time.Minute
)

type run struct {
	n       int
	senders []string
	last    time.Time
}

// someoneElse ends a chat's run when somebody other than those she answered in it writes there.
func (h *Hub) someoneElse(c *channel, m Msg) {
	if m.FromHer || m.Bot {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := c.run[m.Chat]; r != nil && (!m.Addressed || !has(r.senders, m.Sender)) {
		delete(c.run, m.Chat)
	}
}

// inRun: why she does not answer m (its chat's run is full), else "" and m counted in it. Under h.mu.
func (c *channel) inRun(m Msg, now time.Time) string {
	if m.Self {
		return ""
	}
	r := c.run[m.Chat]
	if r != nil && now.Sub(r.last) >= RunQuiet {
		r = nil
	}
	if r == nil {
		r = &run{}
		c.run[m.Chat] = r
	}
	if r.n >= MaxRun {
		return fmt.Sprintf("%d answers in a row here with nobody else writing: she waits until someone else writes, or %s of quiet", r.n, RunQuiet)
	}
	r.n++
	r.last = now
	if !has(r.senders, m.Sender) {
		r.senders = append(r.senders, m.Sender)
	}
	return ""
}

// sweep trims every chat once an hour.
func (h *Hub) sweep(now time.Time) {
	h.mu.Lock()
	due := now.Sub(h.swept) >= time.Hour
	if due {
		h.swept = now
	}
	h.mu.Unlock()
	if due {
		h.st.sweep(now)
	}
}

func (h *Hub) event(c *channel, kind string, data map[string]any) {
	if h.h.Event != nil {
		h.h.Event(c.plugin, kind, data)
	}
}

// screen: the chats on her screens, each with its last 30 messages.
func (h *Hub) screen(c *channel) {
	h.mu.Lock()
	show, answering := append([]string(nil), c.set.Show...), !c.set.Silent
	h.mu.Unlock()
	chats := []map[string]any{}
	for _, id := range show {
		ch, _ := h.st.chat(c.name, id)
		chats = append(chats, map[string]any{"chat": id, "name": ch.Name, "kind": ch.Kind, "messages": h.st.recent(c.name, id, 30)})
	}
	h.event(c, "chat", map[string]any{"channel": c.name, "chats": chats, "answering": answering})
}

// ask: the message to her task runner, throttled, and her answer to the chat ("" under way; else why not).
func (h *Hub) ask(c *channel, m Msg) string {
	now := h.h.Now()
	h.mu.Lock()
	keep := c.hour[:0]
	for _, t := range c.hour {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	c.hour = keep
	if c.busy[m.Chat] { // one answer at a time in a chat: the message waits for it, never dropped (Pascal, 2026-12-17:
		c.queued[m.Chat] = append(c.queued[m.Chat], m) // addresses sent one a message while she wrote went unanswered)
		h.mu.Unlock()
		h.event(c, "chat_queued", map[string]any{"channel": c.name, "chat": m.ChatName, "from": m.SenderName, "text": m.Text})
		return Queued
	}
	if len(c.hour) >= c.set.PerHour {
		why := fmt.Sprintf("%d answers in the last hour", len(c.hour))
		h.mu.Unlock()
		h.event(c, "chat_throttled", map[string]any{"channel": c.name, "chat": m.ChatName, "from": m.SenderName, "text": m.Text, "why": why})
		return "throttled (" + why + ")"
	}
	if why := c.inRun(m, now); why != "" {
		h.mu.Unlock()
		h.event(c, "chat_throttled", map[string]any{"channel": c.name, "chat": m.ChatName, "from": m.SenderName, "text": m.Text, "why": why})
		h.h.Logf("chat %s: %s not answered: %s", c.name, firstOf(m.ChatName, "a chat"), why)
		return "throttled (" + why + ")"
	}
	c.busy[m.Chat] = true
	c.hour = append(c.hour, now)
	owner := m.Kind == Direct && (m.Self || c.set.Owner != "" && m.Chat == c.set.Owner)
	wait := time.Duration(c.set.MinGap)*time.Second - now.Sub(c.last[m.Chat])
	send, title := c.send, c.title
	h.mu.Unlock()
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer func() { // her answer is out: what came meanwhile is taken up, as one turn
			h.mu.Lock()
			c.busy[m.Chat], c.last[m.Chat] = false, h.h.Now()
			q := c.queued[m.Chat]
			delete(c.queued, m.Chat)
			h.mu.Unlock()
			if len(q) > 0 {
				h.ask(c, joined(q))
			}
		}()
		if wait > 0 {
			sleep(wait)
		}
		ctx, cancel := context.WithTimeout(context.Background(), AnswerIn)
		defer cancel()
		turn := Turn{Via: h.via(c.name, m, c.set.Show), Words: m.Text, Channel: c.name, Chat: m.Chat, Owner: owner, answered: new(atomic.Bool)}
		ctx = WithTurn(ctx, turn) // whose turn asked for the task
		send.Typing(ctx, m.Chat)
		// her sign ends before her answer goes: stopped and waited for as soon as the answer is written, so none
		// follows it (a tick and the end ready together could show one more: CI, 2026-12-09)
		writing, signed := make(chan struct{}), make(chan struct{})
		written := sync.OnceFunc(func() { close(writing); <-signed })
		defer written()
		go func() {
			defer close(signed)
			tk := time.NewTicker(TypingEvery)
			defer tk.Stop()
			for {
				select {
				case <-writing:
					return
				case <-ctx.Done():
					return
				case <-tk.C:
					select {
					case <-writing:
						return
					default:
					}
					send.Typing(ctx, m.Chat)
				}
			}
		}()
		recent := h.st.recent(c.name, m.Chat, 12)
		h.event(c, "chat_asked", map[string]any{"channel": c.name, "chat": m.ChatName, "from": m.SenderName, "text": m.Text})
		text, err := "", errors.New("no task runner (her config's tasks:)")
		if h.h.Task != nil {
			goal := Goal(title, h.herName(), h.accountName(c.name), m, recent)
			if turn.Via == ViaDirect && h.h.Cards != nil { // her open questions: a direct chat may answer them (app chatChoose)
				goal += h.h.Cards()
			}
			text, err = h.h.Task(ctx, goal)
		}
		written()
		if turn.answered.Load() { // a send in the task was its answer: sent once, and logged as it
			h.event(c, "chat_answered", map[string]any{"channel": c.name, "chat": m.ChatName, "from": m.SenderName, "by": "her send in the task", "unsent": strings.TrimSpace(text)})
			return
		}
		reply := ""
		if m.Kind == Group { // in a group her answer replies to the message; in a direct chat it needs no quote
			reply = m.ID
		}
		if err != nil {
			if h.h.Strain != nil {
				h.h.Strain(err)
			}
			h.event(c, "chat_error", map[string]any{"channel": c.name, "chat": m.ChatName, "err": err.Error()})
			sctx, scancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer scancel()
			_ = h.sent(sctx, c, m, Busy, reply)
			return
		}
		if strings.TrimSpace(text) == "" {
			return
		}
		_ = h.sent(ctx, c, m, strings.TrimSpace(text), reply)
	}()
	return ""
}

// Queued: why a message is not answered at once: it waits for her answer under way in its chat.
const Queued = "queued (busy in this chat: taken up when her answer is out)"

// joined: messages come one after another in a chat while she answered, as one turn: the last's, with all their words,
// a line each, oldest first.
func joined(q []Msg) Msg {
	m := q[len(q)-1]
	if len(q) > 1 {
		words := make([]string, len(q))
		for i, o := range q {
			words[i] = o.Text
		}
		m.Text, m.Joined = strings.Join(words, "\n"), len(q)
	}
	return m
}

// sent: her text sent to m's chat and kept as hers.
func (h *Hub) sent(ctx context.Context, c *channel, m Msg, text, reply string) error {
	id, err := c.send.Send(ctx, m.Chat, Mark+text, reply)
	if err != nil {
		h.event(c, "chat_error", map[string]any{"channel": c.name, "chat": m.ChatName, "err": err.Error()})
		h.h.Logf("chat %s: her message in %s not sent: %v", c.name, m.Chat, err)
		return err
	}
	if id == "" {
		id = fmt.Sprintf("nina-%d", h.h.Now().UnixNano())
	}
	mine := Msg{Channel: c.name, Chat: m.Chat, ChatName: m.ChatName, Kind: m.Kind, ID: id, SenderName: h.accountName(c.name), Text: text, Type: "text",
		At: h.h.Now().Unix(), ReplyTo: reply, FromHer: true}
	if err := h.st.keep(c.name, mine, h.h.Now()); err != nil {
		h.h.Logf("chat %s: her answer not kept: %v", c.name, err)
	}
	h.mu.Lock()
	shown := has(c.set.Show, m.Chat)
	h.mu.Unlock()
	if shown {
		h.event(c, "chat_message", map[string]any{"channel": c.name, "msg": mine})
		h.screen(c)
	}
	return nil
}

// State is a channel as its card shows it: its settings, her answering switch, and the chats she has
// seen there (the latest first, 50 at most), each shown or not.
func (h *Hub) State(name string) map[string]any {
	c := h.channel(name)
	set := h.st.settings(name)
	title := Title(name)
	if c != nil {
		h.mu.Lock()
		set, title = c.set, c.title
		h.mu.Unlock()
	}
	chats := []map[string]any{}
	for i, ch := range h.st.chats(name) {
		if i == 50 {
			break
		}
		chats = append(chats, map[string]any{"chat": ch.Chat.Chat, "name": ch.Name, "kind": ch.Kind, "last": ch.Last,
			"last_from": ch.LastFrom, "last_text": ch.LastText, "shown": has(set.Show, ch.Chat.Chat)})
	}
	return map[string]any{"channel": name, "title": title, "attached": c != nil, "settings": set, "answering": !set.Silent,
		"chats": chats}
}

// ShowState tells the channel's card its state (chat_state).
func (h *Hub) ShowState(name string) error {
	c := h.channel(name)
	if c == nil {
		return fmt.Errorf("chat: %q is not a channel of hers", name)
	}
	h.event(c, "chat_state", h.State(name))
	return nil
}

// Change is a change of a channel's settings from its cards (chat_set): only the fields given change. Show sets
// groups on or off by id; Answering is her home card's switch.
type Change struct {
	Answering *bool           `json:"answering"`
	Names     *string         `json:"names"`   // comma separated
	Owner     *string         `json:"owner"`   // the owner's own direct chat ("" none: only the number's own chat)
	Account   *string         `json:"account"` // the account's own name (its plugin's)
	MinGap    *int            `json:"min_gap"`
	PerHour   *int            `json:"per_hour"`
	Show      map[string]bool `json:"show"`
}

// Set changes a channel's settings, keeps them, and tells its card.
func (h *Hub) Set(name string, ch Change) error {
	c := h.channel(name)
	if c == nil {
		return fmt.Errorf("chat: %q is not a channel of hers", name)
	}
	h.mu.Lock()
	set := c.set
	set.Show, set.Names = append([]string(nil), set.Show...), append([]string(nil), set.Names...)
	h.mu.Unlock()
	if ch.Answering != nil {
		set.Silent = !*ch.Answering
	}
	if ch.Names != nil {
		set.Names = nil
		for _, n := range strings.Split(*ch.Names, ",") {
			if n = strings.TrimSpace(n); n != "" {
				set.Names = append(set.Names, n)
			}
		}
	}
	if ch.Account != nil {
		a := strings.TrimSpace(*ch.Account)
		if a != "" && !idOK(a) { // as a chat's id: no control characters, not too long
			return fmt.Errorf("account: %q is not a name", a)
		}
		set.Account = a
	}
	if ch.Owner != nil {
		o := strings.TrimSpace(*ch.Owner)
		if o != "" && !idOK(o) {
			return fmt.Errorf("owner: %q is not a chat's id", o)
		}
		set.Owner = o
	}
	if ch.MinGap != nil {
		if *ch.MinGap < 1 || *ch.MinGap > 3600 {
			return errors.New("min_gap: 1 to 3600 seconds")
		}
		set.MinGap = *ch.MinGap
	}
	if ch.PerHour != nil {
		if *ch.PerHour < 1 || *ch.PerHour > 600 {
			return errors.New("per_hour: 1 to 600")
		}
		set.PerHour = *ch.PerHour
	}
	for id, on := range ch.Show {
		if idOK(id) {
			set.Show = toggle(set.Show, id, on)
		}
	}
	set.fill()
	if err := h.st.setSettings(name, set); err != nil {
		return fmt.Errorf("chat: its settings not kept: %v", err)
	}
	h.mu.Lock()
	c.set, c.names = set, namesRe(set.Names)
	h.mu.Unlock()
	h.event(c, "chat_state", h.State(name))
	// her screens' chat (the fact her chat card is drawn from again, after a reload) carries the answering switch: a
	// change of it is told there too, or the card drew the old one (G6 on Pascal, 2026-12-19: off, reloaded, on again)
	if len(ch.Show) > 0 || ch.Answering != nil {
		h.screen(c)
	}
	return nil
}

// Read is what chat_read answers: one chat's last n messages (by its name or id), or, with no chat, what is new (each
// chat's latest message from someone else in the last day, the newest first, 10 at most). channel "": every channel.
func (h *Hub) Read(channel, chat string, n int) string {
	if channel != "" && !nameOK(channel) {
		return fmt.Sprintf("no channel %q", channel)
	}
	all := h.st.chats(channel)
	if strings.TrimSpace(chat) == "" {
		since := h.h.Now().Add(-24 * time.Hour).Unix()
		type got struct {
			c chatOn
			m Msg
		}
		var news []got
		for _, c := range all {
			if c.Last < since {
				continue
			}
			if m, ok := h.st.latestFrom(c.channel, c.Chat.Chat, since); ok {
				news = append(news, got{c, m})
			}
		}
		sort.SliceStable(news, func(i, j int) bool { return news[i].m.At > news[j].m.At })
		if len(news) == 0 {
			return "no new messages in the last day"
		}
		out := []string{"New in the last day, the newest first:"}
		for i, g := range news {
			if i == 10 {
				break
			}
			out = append(out, h.titleOf(g.c.channel)+", "+firstOf(g.c.Name, "a chat")+": "+strings.TrimPrefix(Line(g.m, h.accountName(g.c.channel)), "- "))
		}
		return strings.Join(out, "\n")
	}
	want := strings.TrimSpace(chat)
	for _, c := range all { // the latest chat of that name (or that id)
		if strings.EqualFold(c.Name, want) || c.Chat.Chat == want {
			var out []string
			for _, m := range h.st.recent(c.channel, c.Chat.Chat, n) {
				out = append(out, Line(m, h.accountName(c.channel)))
			}
			if len(out) == 0 {
				return "nothing written there yet"
			}
			return h.titleOf(c.channel) + ", " + firstOf(c.Name, c.Chat.Chat) + ":\n" + strings.Join(out, "\n")
		}
	}
	where := "any channel"
	if channel != "" {
		where = h.titleOf(channel)
	}
	return fmt.Sprintf("no chat named %q on %s", want, where)
}

func (h *Hub) titleOf(name string) string {
	if c := h.channel(name); c != nil {
		return c.title
	}
	return Title(name)
}

// ReadTool is chat_read, her tasks' one tool for every channel (read only).
type ReadTool struct {
	Name, Description string
	Parameters        map[string]any
	Call              func(args map[string]any) string
}

// Tool is chat_read over this hub.
func (h *Hub) Tool() ReadTool {
	chans := strings.Join(h.Channels(), ", ")
	return ReadTool{Name: "chat_read",
		Description: "The last messages of one of Nina's chats on a messaging channel (" + chans + "): a group, or a person who " +
			"wrote to her, oldest first. Without a chat (\"any new messages?\"): the chats someone wrote in during the last day, " +
			"each with its latest message, the newest first; never guess a chat's name. Read only.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"channel": map[string]any{"type": "string", "description": "the channel (" + chans + "); leave it out for every channel"},
			"chat":    map[string]any{"type": "string", "description": "the group's or the person's name, as the person said it; leave it out for what is new"},
			"count":   map[string]any{"type": "integer", "description": "how many messages (default 15, at most 50)"}}},
		Call: func(a map[string]any) string {
			ch, _ := a["channel"].(string)
			name, _ := a["chat"].(string)
			n := 15
			if f, ok := a["count"].(float64); ok && f > 0 {
				n = int(math.Min(f, 50))
			}
			return h.Read(strings.ToLower(strings.TrimSpace(ch)), name, n)
		}}
}

// Action is a card's call about a channel (her panel's actions): chat_state {"channel"} tells its card its state;
// chat_set {"channel", …Change} changes its settings. false: not one of these.
func (h *Hub) Action(action, arg string) (bool, error) {
	if action != "chat_state" && action != "chat_set" {
		return false, nil
	}
	if h == nil {
		return true, errors.New(action + ": no channel plugin is installed")
	}
	var a struct {
		Channel string `json:"channel"`
		Change
	}
	if err := json.Unmarshal([]byte(arg), &a); err != nil {
		return true, fmt.Errorf("%s: JSON (%v)", action, err)
	}
	if action == "chat_state" {
		return true, h.ShowState(a.Channel)
	}
	return true, h.Set(a.Channel, a.Change)
}
