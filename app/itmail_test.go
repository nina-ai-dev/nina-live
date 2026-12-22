package app

import (
	"context"
	"encoding/json"
	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/tasks"
	"github.com/nina-ai-dev/nina-live/chat"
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
	mail.Call(ctx, map[string]any{"action": "draft", "to": "bo@example.org", "subject": "hi"}) // a subject alone is a draft's text
	if st, _ := mail.Call(ctx, map[string]any{"action": "draft", "to": "bo@example.org"}); st != "error" {
		t.Errorf("CONTROL: a draft with no text: %s", st)
	}
	ask = "Not done: ask them whom they mean"
	if st, text := mail.Call(ctx, map[string]any{"action": "draft", "to": "it", "body": "hi"}); st != "refused" || text != ask {
		t.Errorf("CONTROL: nothing to fill it with: %s %q", st, text)
	}
	if g := strings.Join(got, "|"); g != "nina_mail_draft to=erin.cooper@example.net|nina_mail_draft to=bo@example.org" {
		t.Errorf("drafted: %s", g)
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
	addr, reach := "erin.cooper@example.net", "mail" // as the contact's reader says (app/gesture.go contactAddress)
	var judged []string
	p := &procs{logf: t.Logf,
		confirm: func(core.Held) string { return "released" },
		judge: func(_ context.Context, _, _, deed, class string, _ dialoguegate.Said) (func(bool), string) {
			judged = append(judged, deed+" "+class)
			return func(bool) {}, ""
		},
		it: func(string) (core.Entry, string) {
			return core.Entry{Name: "Erin Cooper", Address: addr, Reach: reach}, ""
		}}
	send := p.chatSend(h).Call
	ctx := tasks.WithTask(context.Background(), "t1")
	if st, text := send(ctx, map[string]any{"to": "it", "text": "test"}); st != "refused" || !strings.Contains(text, "mail draft") || len(out.got) != 0 || len(judged) != 0 {
		t.Fatalf("a touched mail: %s %q, sent %v, judged %v", st, text, out.got, judged)
	}
	addr, reach = "g1", "whatsapp"
	if st, text := send(ctx, map[string]any{"to": "it", "text": "test"}); st != "done" || len(out.got) != 1 {
		t.Errorf("CONTROL: a group of hers before them: %s %q %v", st, text, out.got)
	}
}

// A call whose "it" was before them a while ago is held for the person's yes (Pascal, 2026-12-13, case 10): the mail
// draft, chat_send and a tied plugin tool each go on yes with it filled, and never on no. CONTROL: with nothing to hold
// it (no registry), refused with the question; nothing goes while she asks.
func TestACallOnWhatWasBeforeThemAWhileAgoWaitsForTheirYes(t *testing.T) {
	var mu sync.Mutex
	var drafted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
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
			drafted = append(drafted, q.Params.Args["to"].(string))
			mu.Unlock()
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "drafted"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	defer srv.Close()
	addr := "erin.cooper@example.net"
	ask := "Not done: ask them first whether they mean Erin Cooper"
	var held []core.Held
	p := &procs{logf: t.Logf, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")},
		it: func(string) (core.Entry, string) {
			return core.Entry{Item: core.Item{Class: "person"}, Name: "Erin Cooper", Address: addr}, ask
		},
		confirm: func(h core.Held) string { held = append(held, h); return "asked" }}
	ctx := context.Background()

	mail := mailTool(&procSkill{name: "google-services", procs: func() *procs { return p }})
	if st, _ := mail.Call(ctx, map[string]any{"action": "draft", "to": "it", "body": "case ten"}); st != "pending" || len(held) != 1 || len(drafted) != 0 {
		t.Fatalf("the draft while she asks: %s, held %d, drafted %v", st, len(held), drafted)
	}
	if h := held[0]; h.Deed != "tell" || h.Class != "person" || !strings.Contains(h.What, "Erin Cooper") {
		t.Errorf("what she asks: %+v", h)
	}
	held[0].Answer(core.ConfirmNo)
	if len(drafted) != 0 {
		t.Fatalf("drafted on no: %v", drafted)
	}
	if _, err := held[0].Answer(core.ConfirmYes); err != nil || len(drafted) != 1 || drafted[0] != addr {
		t.Fatalf("on yes: %v %v", err, drafted)
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  cal_invite: {deed: invite, class: person}\n"), 0o600)
	var invited []map[string]any
	invite := tasks.Tool{Name: "cal_invite", Call: func(_ context.Context, a map[string]any) (string, string) {
		invited = append(invited, a)
		return "done", "invited"
	}}
	var judged int
	judge := func(_ context.Context, _, _, _, _ string, _ dialoguegate.Said) (func(bool), string) {
		judged++
		return func(bool) {}, ""
	}
	ts := tied("google", dir, []tasks.Tool{invite}, judge, p.it, p.confirm, t.Logf)
	if st, _ := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "it"}); st != "pending" || len(invited) != 0 || judged != 0 || len(held) != 2 {
		t.Fatalf("the invite while she asks: %s %v, judged %d", st, invited, judged)
	}
	if _, err := held[1].Answer(core.ConfirmYes); err != nil || len(invited) != 1 || invited[0]["emails"] != addr || invited[0]["event"] != "tea" || judged != 1 {
		t.Fatalf("the invite on yes: %v %v, judged %d", err, invited, judged)
	}
	if st, text := tied("google", dir, []tasks.Tool{invite}, judge, p.it, nil, t.Logf)[0].Call(ctx, map[string]any{"event": "tea", "emails": "it"}); st != "refused" || text != ask || len(invited) != 1 {
		t.Errorf("CONTROL: nothing to hold it: %s %q %v", st, text, invited)
	}

	out := &sentTo{}
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{
		Task: func(context.Context, string) (string, error) { return "", nil }, Logf: t.Logf, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	h.Attach("whatsapp", "", "whatsapp", out)
	h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}})
	h.In("whatsapp", []byte(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"1","sender":"p7","from":"Bob","text":"hi","bot":true}`))
	addr = "g1"
	p.judge = func(_ context.Context, _, _, _, _ string, _ dialoguegate.Said) (func(bool), string) {
		return func(bool) {}, ""
	}
	p.confirm = func(x core.Held) string { held = append(held, x); return "asked" } // a task's send: asked, on the card
	send := p.chatSend(h).Call
	if st, _ := send(tasks.WithTask(ctx, "t1"), map[string]any{"to": "it", "text": "case ten"}); st != "pending" || len(out.got) != 0 {
		t.Fatalf("chat_send while she asks: %s %v", st, out.got)
	}
	asked := len(held)
	if _, err := held[len(held)-1].Answer(core.ConfirmYes); err != nil || len(out.got) != 1 || out.got[0] != "g1|case ten" || len(held) != asked {
		t.Fatalf("chat_send on yes: %v %v, questions %d then %d (their yes is its consent: one question)", err, out.got, asked, len(held))
	}
}

// What her voice is told of a touched contact names no address, id or full number: her host fills "it" with those
// (Pascal, 2026-12-13, case 10). CONTROL: the name, the channel and the number's last four digits are there.
func TestHerVoiceIsNotGivenATouchedContactsAddress(t *testing.T) {
	c := Contact{ID: "wa-1a2b", Class: "person", Name: "Erin Cooper", Number: "+49 151 0000 1234", Addresses: []string{"erin.cooper@example.net"}, Groups: []string{"Choir"}}
	w := contactWords(c, "")
	for _, no := range []string{"erin.cooper", "@", "wa-1a2b", "0000"} {
		if strings.Contains(w, no) {
			t.Errorf("%q names %q", w, no)
		}
	}
	for _, yes := range []string{"Erin Cooper", "mail", "WhatsApp", "…1234", "Choir"} {
		if !strings.Contains(w, yes) {
			t.Errorf("CONTROL: %q lacks %q", w, yes)
		}
	}
	if g := contactWords(Contact{ID: "wa-0538", Class: "group", Name: "Pero Theia"}, ""); strings.Contains(g, "wa-0538") || !strings.Contains(g, "Pero Theia") {
		t.Errorf("a group: %q", g)
	}
}

// Her own skills are tied as a plugin's tools are (app/ontology.yaml: adhoc-to-rules T12, T13): the mail draft and
// chat_send are tell on a person; what reaches a contact's mail is the mail draft, and its WhatsApp entry chat_send.
// CONTROL: a read is no deed; a part none reaches names none.
func TestHerOwnSkillsAreTied(t *testing.T) {
	if d, c := ownDeed("mail", map[string]any{"action": "draft"}); d != "tell" || c != "person" {
		t.Errorf("mail draft: %s %s", d, c)
	}
	if d, _ := ownDeed("mail", map[string]any{"action": "search"}); d != "" {
		t.Errorf("CONTROL: mail search is a deed: %s", d)
	}
	if d, c := ownDeed("chat_send", nil); d != "tell" || c != "person" {
		t.Errorf("chat_send: %s %s", d, c)
	}
	if tool, by, v := reachedBy("tell", "mail"); tool != "mail" || by != "action" || v != "draft" {
		t.Errorf("mail reached by %s %s %s", tool, by, v)
	}
	if tool, _, _ := reachedBy("tell", "whatsapp"); tool != "chat_send" {
		t.Errorf("whatsapp reached by %s", tool)
	}
	if tool, _, _ := reachedBy("tell", "fax"); tool != "" {
		t.Errorf("CONTROL: a fax reached by %s", tool)
	}
	if !strings.Contains(unreached("Not sent", "tell", "mail"), "mail draft") {
		t.Errorf("the refusal: %q", unreached("Not sent", "tell", "mail"))
	}
}

// A mail draft to "it" when what is before them is a contact's WhatsApp entry (the People card's WhatsApp part
// touched) is not drafted: a mail does not reach a WhatsApp entry (app/ontology.yaml: mail reaches [mail]), and the
// refusal names the skill that does (chat_send). Before, the draft went out addressed to the entry's WhatsApp id
// (claudia, T12 + T13's review: the tie's reaches was checked by chat_send only). CONTROL: a touched mail is drafted
// to, as before.
func TestAMailDraftToATouchedWhatsAppEntryIsRefused(t *testing.T) {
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
	before := core.Entry{Name: "Erin Cooper", Address: "wa-40700000001", Reach: "whatsapp"}
	p := &procs{logf: t.Logf, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")},
		it: func(deed string) (core.Entry, string) { return before, "" }}
	mail := mailTool(&procSkill{name: "google-services", procs: func() *procs { return p }})
	ctx := context.Background()
	st, text := mail.Call(ctx, map[string]any{"action": "draft", "to": "it", "body": "test from the card"})
	if st != "refused" || !strings.Contains(text, "chat_send") {
		t.Errorf("a mail draft to a touched WhatsApp entry: %s %q, want refused, naming chat_send", st, text)
	}
	before = core.Entry{Name: "Erin Cooper", Address: "erin.cooper@example.net", Reach: "mail"}
	if st, text := mail.Call(ctx, map[string]any{"action": "draft", "to": "it", "body": "hi"}); st != "done" {
		t.Errorf("CONTROL: a touched mail: %s %q", st, text)
	}
	if g := strings.Join(got, "|"); g != "nina_mail_draft to=erin.cooper@example.net" {
		t.Errorf("drafted: %s (want the touched mail only)", g)
	}
}
