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

	if st, text := call("t1", "Mallory"); st != "refused" || len(judged) != 0 || !strings.Contains(text, "knows") {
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
