package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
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
		turnOf:  func(task string) (string, bool) { return "Nina, send the studio: lunch is at one", task == "t1" },
		judge: func(plugin, tool, deed, class, _ string) (func(bool), string) {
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
		t.Fatalf("the person's own request to the group: %s %q %v", st, text, out.got)
	}
	if judged[0] != "chat chat_send tell group" || !held[0].Requested || held[0].Deed != "tell" || held[0].Class != "group" {
		t.Fatalf("its deed: %v %+v", judged, held[0])
	}
	decide = "asked"
	if st, _ := call("t2", "studio"); st != "pending" || len(out.got) != 1 || held[1].Requested {
		t.Fatalf("her own idea is asked: %s, sent %v, requested %v", st, out.got, held[1].Requested)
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
		turnOf:  func(string) (string, bool) { return "send Tomas: lunch is at one", true },
		judge: func(plugin, tool, deed, class, _ string) (func(bool), string) {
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
		confirm: func(h core.Held) string {
			if !h.Requested {
				return "asked"
			}
			return "released"
		},
		turnOf: func(task string) (string, bool) { return "send Tomas a message: lunch is at one", task == "t1" },
		judge: func(plugin, tool, deed, class, _ string) (func(bool), string) {
			judged = append(judged, deed+" "+class)
			return func(bool) {}, ""
		},
		which: func(w core.Which) bool { offered = append(offered, w); return true }}
	send := p.chatSend(h).Call
	st, text := send(tasks.WithTask(context.Background(), "t1"), map[string]any{"to": "Tomas", "text": "lunch is at one"})
	if st != "pending" || len(offered) != 1 || len(out.got) != 0 || len(judged) != 0 || !strings.Contains(text, "Her screens show") ||
		!strings.Contains(text, "which one: Tomas Brand (ending 2222, in Studio), or Tomas Okafor (ending 3333, in Studio)?") || strings.Contains(text, "…") { // CONTROL: two, which one (by ear: the last four digits)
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

// A name misheard (Pascal, 2026-12-13: "Send message to Parul Taiya" for her group Pero Theia; nothing of her book
// answered, and she said she could not send): the names close to it, a group's among them, are a card asking whether
// the person means one; their choice sends to that one, judged then. "the … group" names the group itself. CONTROLS:
// nothing is sent or judged before the choice; words close to nothing are refused as before; without her screens the
// task is told to ask, the close names and their ids given.
func TestAMisheardNameIsOfferedTheCloseOnes(t *testing.T) {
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
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1@g.us": true, "g2@g.us": true}}); err != nil {
		t.Fatal(err)
	}
	for i, m := range []string{`"chat":"g1@g.us","chat_name":"Pero Theia","sender":"491510002222@s.whatsapp.net","from":"Tomas Brand"`,
		`"chat":"g2@g.us","chat_name":"Book Club","sender":"491510003333@s.whatsapp.net","from":"Ilse Varga"`} {
		if _, err := h.In("whatsapp", []byte(fmt.Sprintf(`{"kind":"group","id":"%d",%s,"text":"hi"}`, i, m))); err != nil {
			t.Fatal(err)
		}
	}
	var judged []string
	var offered []core.Which
	p := &procs{logf: t.Logf,
		confirm: func(core.Held) string { return "released" },
		turnOf:  func(string) (string, bool) { return "send a message to Parul Taiya: lunch is at one", true },
		judge: func(plugin, tool, deed, class, _ string) (func(bool), string) {
			judged = append(judged, deed+" "+class)
			return func(bool) {}, ""
		},
		which: func(w core.Which) bool { offered = append(offered, w); return true }}
	send := p.chatSend(h).Call
	ctx := tasks.WithTask(context.Background(), "t1")
	st, text := send(ctx, map[string]any{"to": "Parul Taiya", "text": "lunch is at one"})
	if st != "pending" || len(offered) != 1 || len(out.got) != 0 || len(judged) != 0 || !strings.Contains(text, "whether they mean Pero Theia") {
		t.Fatalf("Parul Taiya: %s %q offered %d sent %v judged %v", st, text, len(offered), out.got, judged)
	}
	w := offered[0]
	if len(w.Options) != 1 || w.Options[0].Label != "Pero Theia" || w.Options[0].Detail != "a group" || w.Options[0].Args["to"] != w.Options[0].ID {
		t.Fatalf("the card: %+v", w)
	}
	if res, err := w.Again(w.Options[0].Args); err != nil || res != "sent to Pero Theia" || len(out.got) != 1 ||
		out.got[0] != "g1@g.us|lunch is at one" || len(judged) != 1 || judged[0] != "tell group" {
		t.Fatalf("the one confirmed: %q %v sent %v judged %v", res, err, out.got, judged)
	}
	if st, text := send(ctx, map[string]any{"to": "the book club group", "text": "lunch is at one"}); st != "done" || out.got[1] != "g2@g.us|lunch is at one" {
		t.Errorf("the … group: %s %q %v", st, text, out.got)
	}
	if st, text := send(ctx, map[string]any{"to": "Mallory Quist", "text": "x"}); st != "refused" || len(offered) != 1 || !strings.Contains(text, "isn't in any of my groups") {
		t.Errorf("CONTROL: close to nothing: %s %q offered %d", st, text, len(offered))
	}
	p.which = nil
	if st, text := p.chatSend(h).Call(ctx, map[string]any{"to": "Parul Taiya", "text": "x"}); st != "ask" || !strings.Contains(text, "Pero Theia (a group) [wa-") ||
		!strings.Contains(text, "never to a name they did not confirm") {
		t.Errorf("CONTROL: no screens, the task asks: %s %q", st, text)
	}
}
