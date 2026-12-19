package app

import (
	"context"
	"fmt"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
)

type sentTo struct{ got []string }

func (s *sentTo) Send(_ context.Context, c, text, _ string) (string, error) {
	s.got = append(s.got, c+"|"+strings.TrimPrefix(text, chat.Mark))
	return fmt.Sprint(len(s.got)), nil
}
func (s *sentTo) Typing(context.Context, string) {}

// chat_send is a deed like any other (the maintainer, 2026-12-11): tell a group, tell a person, judged by her rules
// and held for a yes. The person's own request ("send …") sends it in the call; else she asks, and it goes on their
// yes, never on a no. CONTROLS: a stranger is refused before her rules are asked; a deed her rules refuse is not
// asked of anybody; nothing is sent while she asks.
func TestHerMessageIsATellDeedHeldForAYes(t *testing.T) {
	out := &sentTo{}
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{
		Task: func(context.Context, string) (string, error) { return "", nil }, Logf: t.Logf, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("whatsapp", "", "whatsapp", out); err != nil {
		t.Fatal(err)
	}
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.In("whatsapp", []byte(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"1","sender":"p7","from":"Bob","text":"hi","bot":true}`)); err != nil {
		t.Fatal(err)
	}
	var held []core.Held
	var judged []string
	decide, refuse := "released", ""
	p := &procs{logf: t.Logf,
		confirm: func(x core.Held) string { held = append(held, x); return decide },
		judge: func(_ context.Context, plugin, tool, deed, class string, _ dialoguegate.Said) (func(bool), string) {
			judged = append(judged, strings.Join([]string{plugin, tool, deed, class}, " "))
			return func(bool) {}, refuse
		}}
	send := p.chatSend(h).Call
	call := func(task, to string) (string, string) {
		return send(tasks.WithTask(context.Background(), task), map[string]any{"to": to, "text": "lunch is at one"})
	}

	if st, text := call("t1", "Mallory"); st != "refused" || len(judged) != 0 || !strings.Contains(text, "Mallory isn't in any of my groups") {
		t.Fatalf("CONTROL: a stranger: %s %q, judged %v", st, text, judged)
	}
	if st, text := call("t1", "studio"); st != "done" || len(out.got) != 1 || out.got[0] != "g1|lunch is at one" {
		t.Fatalf("released by her registry: %s %q %v", st, text, out.got)
	}
	if judged[0] != "chat chat_send tell group" || held[0].Deed != "tell" || held[0].Class != "group" {
		t.Fatalf("its deed: %v %+v", judged, held[0])
	}
	decide = "asked"
	if st, _ := call("t2", "studio"); st != "pending" || len(out.got) != 1 {
		t.Fatalf("asked: %s, sent %v", st, out.got)
	}
	if _, err := held[1].Answer(core.ConfirmNo); err != nil || len(out.got) != 1 {
		t.Fatalf("a no sent it: %v %v", err, out.got)
	}
	call("t2", "studio")
	if res, err := held[2].Answer(core.ConfirmYes); err != nil || len(out.got) != 2 || !strings.Contains(res, "Studio") {
		t.Fatalf("the yes: %q %v %v", res, err, out.got)
	}
	refuse = "Not done: barred"
	if st, _ := call("t1", "studio"); st != "refused" || len(held) != 3 {
		t.Errorf("CONTROL: a deed her rules refuse was asked: %s, held %d", st, len(held))
	}
}

// Two people of her groups answer to the name said (the user, 2026-12-13: she had mixed two people of one name): she
// sends to neither, and her task is told to ask which, both named with their masked numbers and ids; then the id of
// the one chosen sends. CONTROL: her rules are not asked before a person is found.
func TestASendToANameTwoAnswerToAsksWhich(t *testing.T) {
	out := &sentTo{}
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{
		Task: func(context.Context, string) (string, error) { return "", nil }, Logf: t.Logf, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("whatsapp", "", "whatsapp", out); err != nil {
		t.Fatal(err)
	}
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}}); err != nil {
		t.Fatal(err)
	}
	for i, who := range []string{`"sender":"491510002222@s.whatsapp.net","from":"Tomas Brand"`, `"sender":"491510003333@s.whatsapp.net","from":"Tomas Okafor"`} {
		if _, err := h.In("whatsapp", []byte(fmt.Sprintf(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"%d",%s,"text":"hi"}`, i, who))); err != nil {
			t.Fatal(err)
		}
	}
	var judged []string
	p := &procs{logf: t.Logf,
		confirm: func(core.Held) string { return "released" },
		judge: func(_ context.Context, plugin, tool, deed, class string, _ dialoguegate.Said) (func(bool), string) {
			judged = append(judged, deed+" "+class)
			return func(bool) {}, ""
		}}
	send := p.chatSend(h).Call
	ctx := tasks.WithTask(context.Background(), "t1")
	st, text := send(ctx, map[string]any{"to": "Tomas", "text": "lunch is at one"})
	if st != "ask" || len(out.got) != 0 || len(judged) != 0 || !strings.Contains(text, "Tomas Brand (…2222, in Studio) [wa-") ||
		!strings.Contains(text, "Tomas Okafor (…3333, in Studio) [wa-") || !strings.Contains(text, "Ask the person which one") {
		t.Fatalf("two of one name: %s %q sent %v judged %v", st, text, out.got, judged)
	}
	id := text[strings.Index(text, "Tomas Okafor"):]
	id = id[strings.Index(id, "[")+1 : strings.Index(id, "]")]
	if st, text := send(ctx, map[string]any{"to": id, "text": "lunch is at one"}); st != "done" || len(out.got) != 1 ||
		out.got[0] != "491510003333@s.whatsapp.net|lunch is at one" {
		t.Fatalf("the one chosen: %s %q %v", st, text, out.got)
	}
}

// With her screens (core/which.go), the two of one name are a card, not a list in words: each the book's entry, its
// masked number and groups shown; the person's choice sends to that one's id, judged by her rules then, as a send
// asked for in the first call's turn. CONTROLS: nothing is sent or judged before the choice; the model's own words
// never pick (the option's args are the book's id).
func TestTwoOfOneNameAreACardAndTheChoiceSends(t *testing.T) {
	out := &sentTo{}
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{
		Task: func(context.Context, string) (string, error) { return "", nil }, Logf: t.Logf, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("whatsapp", "", "whatsapp", out); err != nil {
		t.Fatal(err)
	}
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}}); err != nil {
		t.Fatal(err)
	}
	for i, who := range []string{`"sender":"491510002222@s.whatsapp.net","from":"Tomas Brand"`, `"sender":"491510003333@s.whatsapp.net","from":"Tomas Okafor"`} {
		if _, err := h.In("whatsapp", []byte(fmt.Sprintf(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"%d",%s,"text":"hi"}`, i, who))); err != nil {
			t.Fatal(err)
		}
	}
	var judged []string
	var offered []core.Which
	p := &procs{logf: t.Logf,
		confirm: func(core.Held) string { return "released" }, // her registry's word (no words of theirs are a yes)
		judge: func(_ context.Context, plugin, tool, deed, class string, _ dialoguegate.Said) (func(bool), string) {
			judged = append(judged, deed+" "+class)
			return func(bool) {}, ""
		},
		which: func(w core.Which) bool { offered = append(offered, w); return true }}
	send := p.chatSend(h).Call
	st, text := send(tasks.WithTask(context.Background(), "t1"), map[string]any{"to": "Tomas", "text": "lunch is at one"})
	if st != "pending" || len(offered) != 1 || len(out.got) != 0 || len(judged) != 0 || !strings.Contains(text, "Her screens show") ||
		!strings.Contains(text, "which one: Tomas Brand, or Tomas Okafor?") || strings.Contains(text, "…") || strings.Contains(text, "2222") { // CONTROL: two, which one (by name: the labels differ, no number said)
		t.Fatalf("two of one name: %s %q offered %d sent %v judged %v", st, text, len(offered), out.got, judged)
	}
	w := offered[0]
	if w.What != "which Tomas" || len(w.Options) != 2 || w.Options[1].Label != "Tomas Okafor" || w.Options[1].Detail != "…3333, in Studio" ||
		!strings.HasPrefix(w.Options[1].ID, "wa-") || w.Options[1].Args["to"] != w.Options[1].ID {
		t.Fatalf("the card: %+v", w)
	}
	res, err := w.Again(w.Options[1].Args)
	if err != nil || res != "sent to Tomas Okafor" || len(out.got) != 1 || out.got[0] != "491510003333@s.whatsapp.net|lunch is at one" ||
		len(judged) != 1 || judged[0] != "tell person" {
		t.Fatalf("the one chosen: %q %v sent %v judged %v", res, err, out.got, judged)
	}
}

// TestAReplyToWhoeverWroteIsTheirsToAsk: Pascal, 2026-12-17 (and the group, Pascal's lib, 2026-12-18: a send back to
// the group where she was addressed is that turn's answer too). A person wrote to her directly; her task answered and,
// beside its answer, sent them a word with chat_send: that send was held for their yes, so every reply asked "may I
// send …?" and one such yes froze her WhatsApp. A send back to the person whose own direct message the task answers,
// in the chat they wrote in, has their message as its provenance: held as Requested (her rules' by_request lets it
// go: core TestARequestedHoldGoesAtOnce). CONTROLS: a send to a third person in the same task, a send in a task a
// group's message started, and one in a task no message started, are held as not requested (their yes is asked).
func TestAReplyToWhoeverWroteIsTheirsToAsk(t *testing.T) {
	out := &sentTo{}
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{
		Task: func(context.Context, string) (string, error) { return "", nil }, Logf: t.Logf, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("whatsapp", "", "whatsapp", out); err != nil {
		t.Fatal(err)
	}
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}}); err != nil {
		t.Fatal(err)
	}
	ana, bo := "491510002222@s.whatsapp.net", "491510003333@s.whatsapp.net"
	for i, who := range []string{`"sender":"` + ana + `","from":"Ana Brand"`, `"sender":"` + bo + `","from":"Bo Okafor"`} {
		if _, err := h.In("whatsapp", []byte(fmt.Sprintf(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"%d",%s,"text":"hi"}`, i, who))); err != nil {
			t.Fatal(err)
		}
	}
	turns := map[string]chat.Turn{
		"t-ana":   {Via: chat.ViaDirect, Words: "add these to the list", Channel: "whatsapp", Chat: ana},
		"t-group": {Via: chat.ViaGroup, Words: "Nina, tell Ana it's done", Channel: "whatsapp", Chat: "g1"},
	}
	var held []core.Held
	p := &procs{logf: t.Logf,
		confirm: func(x core.Held) string { held = append(held, x); return "asked" },
		turnOf:  func(task string) (chat.Turn, bool) { tr, ok := turns[task]; return tr, ok }}
	send := p.chatSend(h).Call
	call := func(task, to string) {
		t.Helper()
		if st, text := send(tasks.WithTask(context.Background(), task), map[string]any{"to": to, "text": "added"}); st != "pending" {
			t.Fatalf("%s to %s: %s %q", task, to, st, text)
		}
	}
	call("t-ana", "Ana")
	call("t-ana", "Bo")    // CONTROL: a third person
	call("t-group", "Ana") // CONTROL: a group's turn
	call("t-none", "Ana")  // CONTROL: no turn behind the task
	call("t-group", "Studio")
	if len(held) != 5 || !held[0].Requested || held[0].Class != "person" {
		t.Fatalf("the reply to Ana: %+v", held)
	}
	if !held[4].Requested || held[4].Class != "group" { // Pascal's lib, 2026-12-18: the answer in the group, held for a yes
		t.Errorf("the answer in the group where she was addressed: %+v", held[4])
	}
	for i, why := range []string{"a third person", "a group's turn", "no turn"} {
		if held[i+1].Requested {
			t.Errorf("CONTROL %s: requested", why)
		}
	}
}

type sentLocked struct {
	mu  sync.Mutex
	got []string
}

func (s *sentLocked) Send(_ context.Context, c, text, _ string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, c+"|"+strings.TrimPrefix(text, chat.Mark))
	return fmt.Sprint(len(s.got)), nil
}
func (s *sentLocked) Typing(context.Context, string) {}
func (s *sentLocked) all() []string                  { s.mu.Lock(); defer s.mu.Unlock(); return slices.Clone(s.got) }

// TestOneTurnGetsOneAnswerInItsChat (and in a group where she is addressed: Pascal's lib, 2026-12-18): Pascal, 2026-12-17. A person wrote to her; her task sent them a word with
// chat_send and then answered, so they got two of one thing. A send in the task that Answers its turn (back to whoever
// wrote, where they wrote) is the turn's answer: the task's own answer is not sent again. CONTROL: a send to a third
// person in a task leaves that task's answer in place.
func TestOneTurnGetsOneAnswerInItsChat(t *testing.T) {
	out := &sentLocked{}
	var p *procs
	var h *chat.Hub
	turns := sync.Map{}
	sendTo := map[string]string{} // the writer's words → whom the task sends to
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{Logf: t.Logf, Now: time.Now,
		Task: func(ctx context.Context, goal string) (string, error) {
			tr, _ := chat.TurnOf(ctx)
			turns.Store(tr.Words, tr)
			ctx = tasks.WithTask(ctx, tr.Words)
			if st, text := p.chatSend(h).Call(ctx, map[string]any{"to": sendTo[tr.Words], "text": "added"}); st != "done" {
				t.Logf("send: %s %s", st, text)
				return "", fmt.Errorf("send: %s %s", st, text)
			}
			return "I've added them", nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("whatsapp", "", "whatsapp", out); err != nil {
		t.Fatal(err)
	}
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}}); err != nil {
		t.Fatal(err)
	}
	ana, bo := "491510002222@s.whatsapp.net", "491510003333@s.whatsapp.net"
	for i, who := range []string{`"sender":"` + ana + `","from":"Ana Brand"`, `"sender":"` + bo + `","from":"Bo Okafor"`} {
		if _, err := h.In("whatsapp", []byte(fmt.Sprintf(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"%d",%s,"text":"hi"}`, i, who))); err != nil {
			t.Fatal(err)
		}
	}
	p = &procs{logf: t.Logf, confirm: func(core.Held) string { return "released" },
		turnOf: func(task string) (chat.Turn, bool) {
			tr, ok := turns.Load(task)
			if !ok {
				return chat.Turn{}, false
			}
			return tr.(chat.Turn), true
		}}
	wait := func(n int) []string {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if len(out.all()) >= n {
				break
			}
		}
		time.Sleep(100 * time.Millisecond) // and nothing more after it
		return out.all()
	}
	sendTo["add these"] = "Ana"
	if got, err := h.In("whatsapp", []byte(`{"chat":"`+ana+`","chat_name":"Ana Brand","kind":"direct","id":"d1","sender":"`+ana+`","from":"Ana Brand","text":"add these"}`)); err != nil || got != chat.Answering {
		t.Fatalf("Ana's message: %q %v", got, err)
	}
	if got := wait(1); len(got) != 1 || got[0] != ana+"|added" {
		t.Fatalf("Ana's turn: sent %q, want her send only", got)
	}
	sendTo["tell Ana hi"] = "Ana" // CONTROL: Bo's turn, a send to a third person
	if got, err := h.In("whatsapp", []byte(`{"chat":"`+bo+`","chat_name":"Bo Okafor","kind":"direct","id":"d2","sender":"`+bo+`","from":"Bo Okafor","text":"tell Ana hi"}`)); err != nil || got != chat.Answering {
		t.Fatalf("Bo's message: %q %v", got, err)
	}
	if got := wait(3); len(got) != 3 || got[1] != ana+"|added" || got[2] != bo+"|I've added them" {
		t.Errorf("CONTROL: Bo's turn: sent %q, want the send to Ana and Bo's answer", got)
	}
	// the group where she is addressed (Pascal's lib, 2026-12-18): her send to it is the turn's answer, sent once
	sendTo["Nina, what time is it?"] = "Studio"
	if got, err := h.In("whatsapp", []byte(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"g9","sender":"`+bo+`","from":"Bo Okafor","text":"Nina, what time is it?"}`)); err != nil || got != chat.Answering {
		t.Fatalf("the group's message: %q %v", got, err)
	}
	if got := wait(4); len(got) != 4 || got[3] != "g1|added" {
		t.Errorf("the group's turn: sent %q, want her send to the group only", got)
	}
}
