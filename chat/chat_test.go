package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSender is a channel's plugin: what she sent through it.
type fakeSender struct {
	mu     sync.Mutex
	sent   []string // "chat|reply|text"
	typing int
	fail   error
}

func (f *fakeSender) Send(_ context.Context, chat, text, reply string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return "", f.fail
	}
	if !strings.HasPrefix(text, Mark) {
		return "", fmt.Errorf("her answer without her mark: %q", text)
	}
	f.sent = append(f.sent, chat+"|"+reply+"|"+strings.TrimPrefix(text, Mark))
	return fmt.Sprintf("out-%d", len(f.sent)), nil
}

func (f *fakeSender) Typing(context.Context, string) { f.mu.Lock(); f.typing++; f.mu.Unlock() }

func (f *fakeSender) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

type rig struct {
	h      *Hub
	s      *fakeSender
	mu     sync.Mutex
	goals  []string
	events []string
	answer func(goal string) (string, error)
	now    time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{s: &fakeSender{}, now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	r.answer = func(string) (string, error) { return "Hello from Nina", nil }
	h, err := Open(filepath.Join(t.TempDir(), "chat.db"), Hooks{
		Task: func(_ context.Context, goal string) (string, error) {
			r.mu.Lock()
			r.goals = append(r.goals, goal)
			a := r.answer
			r.mu.Unlock()
			return a(goal)
		},
		Event: func(plugin, kind string, _ map[string]any) {
			r.mu.Lock()
			r.events = append(r.events, plugin+" "+kind)
			r.mu.Unlock()
		},
		Now: func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("telegram", "", "telegram", r.s); err != nil {
		t.Fatal(err)
	}
	r.h = h
	return r
}

func (r *rig) in(t *testing.T, js string) string {
	t.Helper()
	got, err := r.h.In("telegram", []byte(js))
	if err != nil {
		t.Fatalf("In %s: %v", js, err)
	}
	return got
}

func (r *rig) wait() { r.h.wg.Wait() }

// choose makes groups hers (on her screens, answered when meant for her).
func (r *rig) choose(t *testing.T, chats ...string) {
	t.Helper()
	ch := Change{Show: map[string]bool{}}
	for _, c := range chats {
		ch.Show[c] = true
	}
	if err := r.h.Set("telegram", ch); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) answering(t *testing.T, on bool) {
	t.Helper()
	if err := r.h.Set("telegram", Change{Answering: &on}); err != nil {
		t.Fatal(err)
	}
}

func dm(chat, id, text string) string {
	return `{"chat":"` + chat + `","chat_name":"Ana","kind":"direct","id":"` + id + `","sender":"` + chat + `","from":"Ana","text":"` + text + `"}`
}

func grp(id, text, extra string) string {
	return `{"chat":"-100","chat_name":"Office","kind":"group","id":"` + id + `","sender":"7","from":"Bob","text":"` + text + `"` + extra + `}`
}

// Whom she answers (the maintainer, 2026-12-09), while her answering switch is on (the default): direct messages; in
// a group the person chose, a message that names her (her name as a word, or the channel's mention) or replies to
// hers; never her own, never a bot's. CONTROL: a group not chosen is kept even
// when it names her; with the switch off every message is kept, the number's own chat too.
func TestWhoSheAnswers(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	if got := r.in(t, grp("1", "Nina, are you there?", "")); got != "kept: a group not chosen" {
		t.Errorf("a group not chosen, naming her: %q", got)
	}
	r.choose(t, "-100")
	for _, c := range []struct{ js, want string }{
		{dm("42", "2", "hi"), Answering},
		{grp("3", "lunch at noon?", ""), Kept},
		{grp("4", "Nina, what's the weather?", ""), Answering},
		{grp("5", "ninapolis is a city", ""), Kept},
		{grp("6", "@nina_home_bot weather", `,"mentions_her":true`), Answering},
		{grp("7", "thanks", `,"reply_to":"99","reply_to_her":true`), Answering},
		{grp("7b", "and you?", `,"reply_to":"out-2"`), Answering}, // a reply to her answer (out-2: her 4th's), found in her store
		{grp("7c", "agreed", `,"reply_to":"3"`), Kept},            // a reply to someone else's message
		{grp("7d", "\u2063Nina here: it is noon", ""), Kept},      // another Nina's answer (her mark): never answered
		{grp("8", "nina, beep", `,"bot":true`), Kept},
		{grp("9", "nina said so", `,"me":true`), Kept},
	} {
		got := r.in(t, c.js)
		r.wait()
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.js, got, c.want)
		}
	}
	sent := r.s.got()
	want := []string{"42||Hello from Nina", "-100|4|Hello from Nina", "-100|6|Hello from Nina", "-100|7|Hello from Nina", "-100|7b|Hello from Nina"}
	if strings.Join(sent, "\n") != strings.Join(want, "\n") {
		t.Errorf("sent:\n%s\nwant:\n%s", strings.Join(sent, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(r.goals[1], `Telegram: Bob wrote to you in the Telegram group "Office": "Nina, what's the weather?"`) ||
		!strings.Contains(r.goals[1], "- Bob (") || !strings.Contains(r.goals[2], "- you (Nina) (") {
		t.Errorf("her goal: %s", r.goals[1])
	}
	// her answering switch off: she communicates with no one
	r.answering(t, false)
	if got := r.in(t, dm("42", "10", "hi")); got != "kept: her answering switch off" {
		t.Errorf("switch off, a direct message: %q", got)
	}
	self := `{"chat":"40","chat_name":"self","kind":"direct","id":"11","sender":"40","from":"me","text":"remind me","self":true}`
	if got := r.in(t, self); got != "kept: her answering switch off" {
		t.Errorf("switch off, the number's own chat: %q", got)
	}
	if got := r.in(t, grp("12", "nina?", "")); got != "kept: her answering switch off" {
		t.Errorf("switch off, a chosen group naming her: %q", got)
	}
	if st := r.h.State("telegram"); st["answering"] != false {
		t.Errorf("her card's state: answering %v", st["answering"])
	}
	r.answering(t, true)
	if got := r.in(t, dm("43", "13", "hi")); got != Answering {
		t.Errorf("switch on again, a new chat: %q", got)
	}
	r.wait()
}

// MinGapOff makes a test's answers immediate (no MinGap waits).
func MinGapOff(t *testing.T) {
	sleep = func(time.Duration) {}
	t.Cleanup(func() { sleep = time.Sleep })
}

// Throttled: one answer at a time in a chat (another waits for it: TestMessagesWhileSheAnswersWaitForIt), and PerHour
// in all; past it the message is kept and said on her screens, not answered. Her busy word when her task fails.
func TestThrottlingAndHerBusyWord(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	one := 1
	r.h.Set("telegram", Change{MinGap: &one})
	release := make(chan struct{})
	r.answer = func(string) (string, error) { <-release; return "ok", nil }
	if got := r.in(t, dm("42", "1", "a")); got != Answering {
		t.Fatalf("first: %q", got)
	}
	if got := r.in(t, dm("42", "2", "b")); got != Kept+": "+Queued {
		t.Errorf("second in the same chat while she answers: %q", got)
	}
	close(release)
	r.wait()
	three := 3 // 42's a and b, then 43's c
	r.h.Set("telegram", Change{PerHour: &three})
	if got := r.in(t, dm("43", "3", "c")); got != Answering {
		t.Errorf("another chat: %q", got)
	}
	r.wait()
	if got := r.in(t, dm("43", "4", "d")); got != "kept: throttled (3 answers in the last hour)" {
		t.Errorf("past per_hour: %q", got)
	}
	r.mu.Lock()
	r.now = r.now.Add(61 * time.Minute)
	r.answer = func(string) (string, error) { return "", errors.New("high demand") }
	r.mu.Unlock()
	if got := r.in(t, dm("43", "5", "e")); got != Answering {
		t.Errorf("an hour later: %q", got)
	}
	r.wait()
	sent := r.s.got()
	if len(sent) != 4 || sent[3] != "43||"+Busy { // 42's a, then its b (queued), 43's c, and the busy word
		t.Errorf("sent: %q", sent)
	}
	if !strings.Contains(strings.Join(r.events, ","), "telegram chat_throttled") {
		t.Errorf("events: %q", r.events)
	}
}

// What she keeps: 200 messages a chat, none older than 30 days, her own answers among them; a chat silent for longer
// is forgotten at the next sweep. chat_read reads one chat by its name, and what is new across channels.
func TestKeptMessagesAndChatRead(t *testing.T) {
	r := newRig(t)
	base := r.now.Unix()
	for i := 0; i < 230; i++ {
		js := fmt.Sprintf(`{"chat":"-100","chat_name":"Office","kind":"group","id":"m%d","sender":"7","from":"Bob","text":"line %d","at":%d}`, i, i, base-int64(230-i)*60)
		r.in(t, js)
	}
	if got := r.h.st.recent("telegram", "-100", 1000); len(got) != KeepPerChat || got[0].Text != "line 30" || got[199].Text != "line 229" {
		t.Errorf("kept %d, first %q", len(got), got[0].Text)
	}
	old := fmt.Sprintf(`{"chat":"9","chat_name":"Old friend","kind":"direct","id":"o1","sender":"9","from":"Old friend","text":"long ago","at":%d}`, base-31*24*3600)
	if got := r.in(t, old); got != Kept+": older than she keeps, not answered" {
		t.Errorf("a message of 31 days ago: %q", got)
	}
	r.wait() // an answer, had she given one, is kept by now
	if got := r.h.st.recent("telegram", "9", 10); len(got) != 0 {
		t.Errorf("a message of 31 days ago kept: %v", got)
	}
	read := r.h.Read("", "office", 3)
	if !strings.HasPrefix(read, "Telegram, Office:\n- Bob (") || !strings.HasSuffix(read, "line 229") || strings.Count(read, "\n") != 3 {
		t.Errorf("chat_read office:\n%s", read)
	}
	if got := r.h.Read("", "", 15); !strings.Contains(got, "Telegram, Office: Bob (") || !strings.Contains(got, "line 229") || strings.Contains(got, "Old friend") {
		t.Errorf("what is new:\n%s", got)
	}
	if got := r.h.Read("whatsapp", "office", 3); got != `no chat named "office" on Whatsapp` {
		t.Errorf("another channel: %q", got)
	}
	tool := r.h.Tool()
	if tool.Name != "chat_read" || !strings.Contains(tool.Description, "(telegram)") {
		t.Errorf("tool: %+v", tool)
	}
	if got := tool.Call(map[string]any{"channel": "Telegram", "chat": "Office", "count": float64(1)}); !strings.HasSuffix(got, "line 229") {
		t.Errorf("tool call: %q", got)
	}
	r.mu.Lock()
	r.now = r.now.Add(31 * 24 * time.Hour)
	r.mu.Unlock()
	r.in(t, dm("42", "x", "new"))
	for _, c := range r.h.st.chats("telegram") {
		if c.Chat.Chat == "-100" {
			t.Errorf("a chat silent for 31 days still known: %+v", c)
		}
	}
	if got := r.h.st.recent("telegram", "-100", 10); len(got) != 0 {
		t.Errorf("its messages: %d", len(got))
	}
}

// Her screens: a shown chat's new messages (and hers) as chat_message and chat, its plugin's events; the channel's
// state (its chats, shown or not, her answering switch) for its card; settings kept across her runs.
func TestScreensStateAndSettingsKept(t *testing.T) {
	MinGapOff(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "chat.db")
	s := &fakeSender{}
	var events []string
	var mu sync.Mutex
	h, err := Open(path, Hooks{Task: func(context.Context, string) (string, error) { return "hi", nil },
		Event: func(p, k string, d map[string]any) { mu.Lock(); events = append(events, p+" "+k); mu.Unlock() }})
	if err != nil {
		t.Fatal(err)
	}
	h.Attach("telegram", "Telegram", "tg", s)
	h.In("telegram", []byte(grp("1", "hello", "")))
	if err := h.Set("telegram", Change{Show: map[string]bool{"-100": true}}); err != nil {
		t.Fatal(err)
	}
	h.In("telegram", []byte(grp("2", "nina?", "")))
	h.wg.Wait()
	st := h.State("telegram")
	chats := st["chats"].([]map[string]any)
	if len(chats) != 1 || chats[0]["name"] != "Office" || chats[0]["shown"] != true || chats[0]["last_from"] != "Nina" || st["answering"] != true {
		t.Errorf("state: %v", st)
	}
	mu.Lock()
	ev := strings.Join(events, ",")
	mu.Unlock()
	for _, want := range []string{"tg chat_state", "tg chat", "tg chat_message", "tg chat_asked"} {
		if !strings.Contains(ev, want) {
			t.Errorf("no %s in %s", want, ev)
		}
	}
	h.Close()
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("its store's mode: %v %v", fi, err)
	}
	h, _ = Open(path, Hooks{})
	h.Attach("telegram", "", "tg", s)
	off := false
	h.Set("telegram", Change{Answering: &off})
	h.Close()
	h, _ = Open(path, Hooks{})
	defer h.Close()
	h.Attach("telegram", "", "tg", s)
	if set := h.State("telegram")["settings"].(Settings); !has(set.Show, "-100") || !set.Silent || set.MinGap != 10 {
		t.Errorf("settings at her next run: %+v", set)
	}
	if ok, err := h.Action("chat_set", `{"channel":"telegram","min_gap":0}`); !ok || err == nil {
		t.Errorf("a bad min_gap: %v %v", ok, err)
	}
	if ok, err := h.Action("chat_state", `{"channel":"nope"}`); !ok || err == nil {
		t.Errorf("no such channel: %v %v", ok, err)
	}
	if ok, _ := h.Action("plugin_call", `{}`); ok {
		t.Error("not its action, taken")
	}
}

// Her answering switch changed is told on her screens' chat, the fact her chat card is drawn from after a reload (it was
// told on chat_state alone: the card drew the old switch). CONTROL: a change of neither the switch nor the chats shown
// (min_gap) tells no chat.
func TestTheAnsweringSwitchIsToldWhereHerCardIsDrawnFrom(t *testing.T) {
	MinGapOff(t)
	var mu sync.Mutex
	var chats []map[string]any
	h, err := Open(filepath.Join(t.TempDir(), "chat.db"), Hooks{Event: func(p, k string, d map[string]any) {
		if k == "chat" {
			mu.Lock()
			chats = append(chats, d)
			mu.Unlock()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	h.Attach("telegram", "Telegram", "tg", &fakeSender{})
	last := func() (int, any) {
		mu.Lock()
		defer mu.Unlock()
		if len(chats) == 0 {
			return 0, nil
		}
		return len(chats), chats[len(chats)-1]["answering"]
	}
	n0, _ := last()
	if ok, err := h.Action("chat_set", `{"channel":"telegram","answering":false}`); !ok || err != nil {
		t.Fatalf("chat_set: %v %v", ok, err)
	}
	if n, a := last(); n != n0+1 || a != false {
		t.Errorf("switched off: %d chat events after %d, answering %v", n, n0, a)
	}
	h.Action("chat_set", `{"channel":"telegram","answering":true}`)
	if n, a := last(); n != n0+2 || a != true {
		t.Errorf("switched on again: %d chat events after %d, answering %v", n, n0, a)
	}
	n1, _ := last()
	h.Action("chat_set", `{"channel":"telegram","min_gap":20}`)
	if n, _ := last(); n != n1 {
		t.Errorf("CONTROL: min_gap told a chat (%d events after %d)", n, n1)
	}
}

// What a channel tells is checked: CONTROL a good message passes.
func TestParseRefusesBadMessages(t *testing.T) {
	for _, js := range []string{
		`{"chat":"","kind":"direct","id":"1"}`,
		`{"chat":"1","kind":"channel","id":"1"}`,
		`{"chat":"1","kind":"direct","id":""}`,
		`{"chat":"1\n","kind":"direct","id":"1"}`,
		`{"chat":"1","kind":"direct","id":"1","extra":1}`,
		`{"chat":"1","kind":"direct","id":"1","text":"` + strings.Repeat("x", MaxText+1) + `"}`,
	} {
		if _, err := Parse([]byte(js)); err == nil {
			t.Errorf("taken: %.80s", js)
		}
	}
	if m, err := Parse([]byte(dm("42", "1", "hi"))); err != nil || m.Type != "text" || m.At != 0 {
		t.Errorf("CONTROL: %+v %v", m, err)
	}
	if err := (&Hub{chans: map[string]*channel{}}).Attach("Tele gram", "", "x", nil); err == nil {
		t.Error("a channel name with a space taken")
	}
}

// While a slow model still writes, her "typing" sign is shown again (WhatsApp's fades in about 25 s), and no more once
// her answer is sent.
func TestTypingWhileSheWrites(t *testing.T) {
	MinGapOff(t)
	old := TypingEvery
	TypingEvery = 5 * time.Millisecond
	t.Cleanup(func() { TypingEvery = old })
	r := newRig(t)
	r.answer = func(string) (string, error) { time.Sleep(60 * time.Millisecond); return "slow", nil }
	if got := r.in(t, dm("42", "1", "hi")); got != Answering {
		t.Fatalf("%q", got)
	}
	r.wait()
	r.s.mu.Lock()
	n := r.s.typing
	r.s.mu.Unlock()
	if n < 3 {
		t.Errorf("typing shown %d times while a 60 ms answer was written every 5 ms", n)
	}
	time.Sleep(30 * time.Millisecond)
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if r.s.typing != n {
		t.Errorf("typing after her answer: %d, then %d", n, r.s.typing)
	}
	if got := r.s.sent; len(got) != 1 {
		t.Errorf("sent: %v", got)
	}
}

// nina-controller's case 3 (communication 0.4.4, 2026-12-09): her one word in a group is the account's first name, as
// the plugin gives it (chat_set names): "Hey <owner>, …" in a chosen group is answered; a message naming neither her
// word nor the owner is kept; the owner's own message is never answered. Invented names and messages only.
func TestAGroupMessageNamingTheOwner(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	r.choose(t, "-100")
	if ok, err := r.h.Action("chat_set", `{"channel":"telegram","names":"Grace"}`); !ok || err != nil {
		t.Fatalf("chat_set names: %v %v", ok, err)
	}
	for _, c := range []struct{ js, want string }{
		{grp("g1", "Hey Grace, are you coming at six?", ""), Answering},
		{grp("g2", "grace? the keys are on the desk", ""), Answering}, // her word as a word, any case
		{grp("g3", "lunch at noon, everyone?", ""), Kept},             // naming neither: kept
		{grp("g4", "Gracefully done", ""), Kept},                      // CONTROL: a longer word is not her name
		{grp("g5", "Grace here: I am on my way", `,"me":true`), Kept}, // the owner's own message
	} {
		got := r.in(t, c.js)
		r.wait()
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.js, got, c.want)
		}
	}
}

// A message's words reach her open questions before a held call (her trust model) with where they came from: a known
// person's direct message (somebody of a group of hers, or the number's own chat) as direct, taken as their answer and
// not sent on to a task; a group's message as group_chat (her rules refuse it), and it goes on as any message.
// CONTROL: a stranger's direct message is not told: it is no known person's answer.
func TestADirectMessageFromAKnownPersonAnswersAGroupNever(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	var told []string
	r.h.h.Confirm = func(via, words string) bool { told = append(told, via+": "+words); return via == "direct" }
	r.choose(t, "-100")
	if got := r.in(t, grp("1", "Nina, yes", "")); got != Answering || strings.Join(told, "|") != "group_chat: Nina, yes" {
		t.Fatalf("a group's yes: %q, told %v", got, told)
	}
	if got := r.in(t, dm("7", "2", "yes")); got != Kept+": an answer to her question" || len(told) != 2 || told[1] != "direct: yes" {
		t.Fatalf("a known person's direct yes: %q, told %v", got, told)
	}
	if got := r.in(t, `{"chat":"99","chat_name":"me","kind":"direct","id":"4","sender":"99","from":"me","self":true,"text":"always"}`); got != Kept+": an answer to her question" || told[2] != "direct: always" {
		t.Fatalf("the number's own chat: %q, told %v", got, told)
	}
	if got := r.in(t, dm("42", "3", "yes")); got != Answering || len(told) != 3 {
		t.Errorf("CONTROL: a stranger's direct yes: %q, told %v", got, told)
	}
	r.wait()
}

// The message behind a task rides on its context with where it came from: a known person's direct message is direct
// (their own request, for her registry of held calls), a group's is group_chat, a stranger's is nobody's.
func TestATasksMessageSaysWhoseTurnItIs(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	var mu sync.Mutex
	var turns []string
	task := r.h.h.Task
	r.h.h.Task = func(ctx context.Context, goal string) (string, error) {
		tr, _ := TurnOf(ctx)
		mu.Lock()
		turns = append(turns, tr.Via+": "+tr.Words)
		mu.Unlock()
		return task(ctx, goal)
	}
	r.choose(t, "-100")
	r.in(t, grp("1", "Nina, trash the old list", ""))
	r.wait()
	r.in(t, dm("7", "2", "share it with Ana"))
	r.wait()
	r.in(t, dm("42", "3", "trash it"))
	r.wait()
	if got := strings.Join(turns, " | "); got != "group_chat: Nina, trash the old list | direct: share it with Ana | : trash it" {
		t.Errorf("whose turns: %s", got)
	}
}

// TestMessagesWhileSheAnswersWaitForIt: Pascal, 2026-12-17. A person sent addresses one a message while she was writing
// her answer in that chat; each was "throttled (busy in this chat)" and never answered. Now three one-liners that come
// while she answers wait for it, and are then taken up as one turn, their words in order; nothing is dropped. Her
// task names each of them and asks for an answer to each (the lab's L9, 2026-12-18: two questions joined as one text
// got one answer, the last's). CONTROL: a message in another chat is not held up by hers.
func TestMessagesWhileSheAnswersWaitForIt(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	release := make(chan struct{})
	r.answer = func(goal string) (string, error) {
		if strings.Contains(goal, "add these to the list") {
			<-release
		}
		return "ok", nil
	}
	if got := r.in(t, dm("42", "1", "add these to the list")); got != Answering {
		t.Fatalf("first: %q", got)
	}
	for i, a := range []string{"ana@example.org", "bo@example.org", "cy@example.org"} {
		if got := r.in(t, dm("42", fmt.Sprint(i+2), a)); got != Kept+": "+Queued {
			t.Fatalf("%s while she answers: %q", a, got)
		}
	}
	if got := r.in(t, dm("43", "9", "hello")); got != Answering { // CONTROL
		t.Errorf("CONTROL: another chat waited for hers: %q", got)
	}
	close(release)
	r.wait()
	r.mu.Lock()
	goals := append([]string(nil), r.goals...)
	r.mu.Unlock()
	var taken []string
	for _, g := range goals {
		if strings.Contains(g, "wrote to you directly: 3 messages, while you were answering\n"+
			`1. "ana@example.org"`+"\n"+`2. "bo@example.org"`+"\n"+`3. "cy@example.org".`) &&
			strings.Contains(g, "one short Telegram message that answers each of their 3 messages:") {
			taken = append(taken, g)
		}
	}
	if len(goals) != 3 || len(taken) != 1 {
		t.Fatalf("the three after her answer: %d goals %q", len(goals), goals)
	}
	if sent := r.s.got(); len(sent) != 3 {
		t.Errorf("answers sent: %q, want 3 (the first, hello's, the three's)", sent)
	}
}

// TestWhoIsHereIsWhoTheyCall: a persona changes how she speaks and, on a number of her own, the name she answers to;
// never the account (the user, 2026-12-18, correcting 9f40e93: on the personal number her messages were "Elio"). On
// the person's own number (its names theirs, "Vlad"), Elio here: "Vlad, …" answered, "Elio, …" and "Nina, …" not;
// her answer kept as the account's ("Vlad"), her task told to answer as Elio and that her lines are the account's.
// On her own number (its names "Nina", its account "Nina Pero TM"), Elio here: "Elio, …" answered, "Nina, …" not;
// her answer kept as "Nina Pero TM". CONTROL: Nina here on her own number, the reverse.
func TestWhoIsHereIsWhoTheyCall(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	r.choose(t, "-100")
	set := func(names, account string) {
		if err := r.h.Set("telegram", Change{Names: &names, Account: &account}); err != nil {
			t.Fatal(err)
		}
	}
	here := func(name string, names, others []string) {
		r.mu.Lock()
		r.h.h.Here = func() (string, []string, []string) { return name, names, others }
		r.now = r.now.Add(time.Hour) // past the run of her answers in a row
		r.mu.Unlock()
	}
	n := 0
	ask := func(text string) string {
		n++
		got := r.in(t, grp(fmt.Sprint("w", n), text, ""))
		r.wait()
		return got
	}
	lastGoal := func() string { r.mu.Lock(); defer r.mu.Unlock(); return r.goals[len(r.goals)-1] }
	kept := func(name string) bool { // her last answer as kept (the chat card's, her context's), and as read
		var last Msg
		for _, m := range r.h.st.recent("telegram", "-100", 10) {
			if m.FromHer {
				last = m
			}
		}
		return last.SenderName == name && strings.Contains(r.h.Read("telegram", "Office", 3), "- "+name+" (")
	}

	set("Vlad", "Vlad") // the person's own number
	here("Elio", []string{"Elio"}, []string{"Nina"})
	if got := ask("Vlad, are you there?"); got != Answering {
		t.Errorf("their number, the account's name: %q", got)
	}
	if g := lastGoal(); !strings.Contains(g, "Answer them as Elio ") {
		t.Errorf("their number: her task's words: %q", g)
	}
	if !kept("Vlad") || kept("Elio") {
		t.Errorf("their number: her answer not kept as the account's: %q", r.h.Read("telegram", "Office", 3))
	}
	if got := ask("Elio, what time is it?"); got != Kept {
		t.Errorf("their number, Elio here, called Elio: %q, want kept (secretary mode: their names only)", got)
	}
	if got := ask("Nina, what time is it?"); got != Kept {
		t.Errorf("their number, called Nina: %q, want kept", got)
	}

	set("Nina", "Nina Pero TM") // a number of her own
	here("Elio", []string{"Elio"}, []string{"Nina"})
	if got := ask("Elio, what time is it?"); got != Answering {
		t.Errorf("her number, Elio here, called Elio: %q", got)
	}
	if !kept("Nina Pero TM") || kept("Elio") {
		t.Errorf("her number: her answer not kept as the account's: %q", r.h.Read("telegram", "Office", 3))
	}
	if got := ask("Nina, what time is it?"); got != Kept {
		t.Errorf("her number, Elio here, called Nina: %q, want kept", got)
	}

	here("Nina", []string{"Nina"}, []string{"Elio"}) // CONTROL
	if got := ask("Nina, what time is it?"); got != Answering {
		t.Errorf("CONTROL: her number, Nina here, called Nina: %q", got)
	}
	if got := ask("Elio, what time is it?"); got != Kept {
		t.Errorf("CONTROL: her number, Nina here, called Elio: %q, want kept", got)
	}
}

// TestOnlyTheOwnersOwnWordsAreHeard: whose message is the owner's own words, for her task's reading (Turn.Reading;
// s-d94b4fc0, nina-controller 2026-12-18): the owner's direct chat (Settings.Owner) and the number's chat with itself
// (secretary mode). Not: a known person's direct message, a group's (the owner's own in a group too), a stranger's.
// CONTROL: with no owner set, the owner's number is anyone's.
func TestOnlyTheOwnersOwnWordsAreHeard(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	r.choose(t, "-100")
	var turns []Turn
	r.answer = func(string) (string, error) { return "ok", nil }
	r.h.h.Task = func(ctx context.Context, _ string) (string, error) {
		tr, _ := TurnOf(ctx)
		r.mu.Lock()
		turns = append(turns, tr)
		r.mu.Unlock()
		return "ok", nil
	}
	owner := "42"
	if err := r.h.Set("telegram", Change{Owner: &owner}); err != nil {
		t.Fatal(err)
	}
	if bad := "4\x012"; r.h.Set("telegram", Change{Owner: &bad}) == nil {
		t.Error("an owner that is no chat's id was taken")
	}
	send := func(js string) Turn {
		t.Helper()
		if got := r.in(t, js); got != Answering {
			t.Fatalf("%s: %q", js, got)
		}
		r.wait()
		r.mu.Lock()
		defer r.mu.Unlock()
		return turns[len(turns)-1]
	}
	if tr := send(dm("42", "1", "turn the heating up")); !tr.Owner {
		t.Error("the owner's direct message: not theirs")
	}
	self := `{"chat":"7","chat_name":"self","kind":"direct","id":"2","sender":"7","from":"Vlad","text":"turn the heating up","self":true}`
	if tr := send(self); !tr.Owner {
		t.Error("the number's own chat (secretary mode): not the owner's")
	}
	if tr := send(dm("43", "3", "turn the heating up")); tr.Owner {
		t.Error("someone else's direct message: the owner's")
	}
	if tr := send(grp("4", "nina, turn the heating up", `,"sender":"42"`)); tr.Owner {
		t.Error("the owner's message in a group: heard as their own direct words")
	}
	none := ""
	r.h.Set("telegram", Change{Owner: &none}) // CONTROL
	r.mu.Lock()
	r.now = r.now.Add(time.Hour)
	r.mu.Unlock()
	if tr := send(dm("42", "5", "turn the heating up")); tr.Owner {
		t.Error("CONTROL: no owner set: the number 42 is the owner's")
	}
}

// Her open questions are told to a direct chat's task (Hooks.Cards: numbered there, answered by chat_choose), never to
// a group's (the controller's review: numbered lists in direct chats only). CONTROL: a group's message that names her
// gets no list.
func TestHerOpenCardsAreToldToADirectChatOnly(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	r.h.h.Cards = func() string { return "\nQuestions she has open for them: invented" }
	r.choose(t, "-100")
	r.in(t, grp("1", "Nina, are you there?", ""))
	r.wait()
	r.in(t, `{"chat":"7","chat_name":"Bob","kind":"direct","id":"2","sender":"7","from":"Bob","text":"1 3"}`)
	r.wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.goals) != 2 {
		t.Fatalf("goals: %q", r.goals)
	}
	if strings.Contains(r.goals[0], "Questions she has open") {
		t.Errorf("CONTROL: a group's task told her cards:\n%s", r.goals[0])
	}
	if !strings.HasSuffix(r.goals[1], "\nQuestions she has open for them: invented") {
		t.Errorf("a direct chat's task not told her cards:\n%s", r.goals[1])
	}
}
