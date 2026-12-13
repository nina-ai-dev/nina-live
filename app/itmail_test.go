package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A message to a contact's mail touched on her People card (Pascal, 2026-12-13, the controller's case 9: "send her a
// message" → her task's "it"): the mail tool's draft has "it" filled by her host with the touched address (a draft:
// the person sends it); her chats' chat_send, filled with a mail address, says a message to it is a mail draft.
// CONTROLS: a draft to an address the task wrote goes as it was; with nothing before them, it is asked first and
// nothing drafted; chat_send filled with a WhatsApp id is not taken for mail.
func TestAMessageToATouchedMailIsADraftToIt(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string         `json:"name"`
				Args map[string]any `json:"arguments"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/call":
			mu.Lock()
			got = append(got, q.Params.Name+" to="+q.Params.Args["to"].(string))
			mu.Unlock()
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "a draft, for the person to send"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	defer srv.Close()
	ask := ""
	p := &procs{logf: t.Logf, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")},
		it: func(deed string) (core.Entry, string) {
			if ask != "" {
				return core.Entry{}, ask
			}
			return core.Entry{Name: "Erin Cooper", Address: "erin.cooper@example.net"}, ""
		}}
	mail := mailTool(&procSkill{name: "google-services", procs: func() *procs { return p }})
	ctx := context.Background()
	if st, text := mail.Call(ctx, map[string]any{"action": "draft", "to": "it", "body": "test from the card"}); st != "done" {
		t.Fatalf("draft to it: %s %q", st, text)
	}
	mail.Call(ctx, map[string]any{"action": "draft", "to": "bo@example.org", "body": "hi"})
	ask = "Not done: ask them whom they mean"
	if st, text := mail.Call(ctx, map[string]any{"action": "draft", "to": "it", "body": "hi"}); st != "refused" || text != ask {
		t.Errorf("CONTROL: nothing to fill it with: %s %q", st, text)
	}
	if g := strings.Join(got, "|"); g != "nina_mail_draft to=erin.cooper@example.net|nina_mail_draft to=bo@example.org" {
		t.Errorf("drafted: %s", g)
	}
	if !isMailAddress("erin.cooper@example.net") || isMailAddress("491510001111@s.whatsapp.net") || isMailAddress("120363@g.us") || isMailAddress("wa-1a2b") {
		t.Error("isMailAddress")
	}
}

// chat_send whose "it" is a touched mail address says a message to it is a mail draft, and sends nothing; CONTROL: its
// "it" a WhatsApp entry of her groups goes on to her rules as before.
func TestChatSendToATouchedMailSaysDraftIt(t *testing.T) {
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
	h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}})
	h.In("whatsapp", []byte(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"1","sender":"p7","from":"Bob","text":"hi","bot":true}`))
	addr := "erin.cooper@example.net"
	var judged []string
	p := &procs{logf: t.Logf,
		confirm: func(core.Held) string { return "released" },
		turnOf:  func(string) (string, bool) { return "send it the message", true },
		judge: func(_, _, deed, class, _ string) (func(bool), string) {
			judged = append(judged, deed+" "+class)
			return func(bool) {}, ""
		},
		it: func(string) (core.Entry, string) { return core.Entry{Name: "Erin Cooper", Address: addr}, "" }}
	send := p.chatSend(h).Call
	ctx := tasks.WithTask(context.Background(), "t1")
	if st, text := send(ctx, map[string]any{"to": "it", "text": "test"}); st != "refused" || !strings.Contains(text, "mail draft") || len(out.got) != 0 || len(judged) != 0 {
		t.Fatalf("a touched mail: %s %q, sent %v, judged %v", st, text, out.got, judged)
	}
	addr = "g1"
	if st, text := send(ctx, map[string]any{"to": "it", "text": "test"}); st != "done" || len(out.got) != 1 {
		t.Errorf("CONTROL: a group of hers before them: %s %q %v", st, text, out.got)
	}
}
