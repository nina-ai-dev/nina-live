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
)

// fakeBook is a plugin providing contacts through its nina_contacts_* tools (nina-google-plugin 0.18.6's shape: a
// favourite marked; an entry of no name, as other contacts and sent mail have them).
func fakeBook(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var got []string
	entries := []map[string]any{
		{"id": "g-00000000e1", "name": "Erin Cooper", "mail": "erin.cooper@example.net", "source": "contacts"},
		{"id": "g-00000000a1", "name": "Ana Example", "mail": "ana@example.org", "source": "contacts", "favourite": true},
		{"id": "g-00000000c1", "name": "", "mail": "kit.ora77b@example.net", "source": "other contacts"},
	}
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
		text := func(v any) map[string]any {
			b, _ := json.Marshal(v)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/call":
			a, _ := json.Marshal(q.Params.Args)
			mu.Lock()
			got = append(got, q.Params.Name+" "+string(a))
			mu.Unlock()
			words, _ := q.Params.Args["words"].(string)
			id, _ := q.Params.Args["id"].(string)
			switch q.Params.Name {
			case "nina_contacts_find":
				var es []map[string]any
				for _, e := range entries {
					if words == "" || strings.Contains(strings.ToLower(e["name"].(string)), strings.ToLower(words)) {
						es = append(es, e)
					}
				}
				res = text(map[string]any{"entries": es})
			case "nina_contacts_read":
				res = map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "no contact"}}}
				for _, e := range entries {
					if e["id"] == id {
						res = text(map[string]any{"entry": e})
					}
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

type waMembers struct{ sentTo }

func (*waMembers) Members(context.Context, string) ([]chat.Member, error) {
	return []chat.Member{{ID: "491510001111@s.whatsapp.net", Name: "Erin Cooper"}, {ID: "491510002222@s.whatsapp.net", Name: "Bo Lind"}}, nil
}

// contactsRig: her procs with a Google-like book (google) and her WhatsApp book (communication, a channel: its book is
// her channel layer's), each running and providing contacts.
func contactsRig(t *testing.T) (*procs, *contacts, func() []string) {
	t.Helper()
	srv, calls := fakeBook(t)
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{
		Task: func(context.Context, string) (string, error) { return "", nil }, Logf: t.Logf, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("whatsapp", "WhatsApp", "communication", &waMembers{}); err != nil {
		t.Fatal(err)
	}
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1@g.us": true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.In("whatsapp", []byte(`{"chat":"g1@g.us","chat_name":"Studio","kind":"group","id":"1","sender":"491510002222@s.whatsapp.net","from":"Bo Lind","text":"hi"}`)); err != nil {
		t.Fatal(err)
	}
	p := &procs{logf: t.Logf, sups: map[string]*plugSup{}, chat: h,
		channels: map[string]string{"communication": "whatsapp", "google-services": ""},
		running:  map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}}
	for _, name := range []string{"google-services", "communication", "tuya"} {
		s := &plugSup{name: name, state: "ready", gen: 1}
		if name != "tuya" {
			s.proc.Provides.Contacts = []string{"find", "read"}
		}
		s.pp.Store(p)
		p.sups[name] = s
	}
	return p, &contacts{procs: func() *procs { return p }}, calls
}

// Her contacts facility (docs/design/card-gestures.md step 2): every book of a plugin that provides contacts, joined
// and never merged. Two entries of one name from two books stay two, each with its provider and its id; people by
// name, then her groups; each read again by its id from its own book. A number masked but for its last four, a mail
// address masked on her screens to what comes before its @ (no domain anywhere in them) and whole only for her host;
// an entry with no name named by that; a favourite marked (the user, 2026-12-14: the tablet's card showed "only
// domains, no names"). CONTROLS: a plugin that provides no contacts is not asked; an id no book has reads nothing; a
// stopped provider is not asked; an entry that is no favourite is not marked.
func TestHerContactsJoinEveryBookAndMergeNone(t *testing.T) {
	p, c, calls := contactsRig(t)
	ctx := context.Background()
	if !c.Provided() {
		t.Fatal("no book provided")
	}
	all, unread := c.Find(ctx, "")
	var rows []string
	for _, e := range all {
		row := e.Class + " " + e.Name + " " + e.Provider + " " + e.ID[:3] + " " + e.Number + strings.Join(e.Mail, "") + " " + strings.Join(e.Parts, "+")
		if e.Favourite {
			row += " favourite"
		}
		rows = append(rows, row)
	}
	want := []string{
		"person Ana Example google-services g-0 ana mail favourite",
		"person Bo Lind communication wa- …2222 whatsapp",
		"person Erin Cooper communication wa- …1111 whatsapp",
		"person Erin Cooper google-services g-0 erin.cooper mail",
		"person kit.ora77b google-services g-0 kit.ora77b mail",
		"group Studio communication wa-  whatsapp",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") || len(unread) != 0 {
		t.Fatalf("her contacts:\n%s\nwant\n%s\nunread %v", strings.Join(rows, "\n"), strings.Join(want, "\n"), unread)
	}
	if all[2].ID == all[3].ID {
		t.Error("two books' Erin Cooper merged into one id")
	}
	erins, _ := c.Find(ctx, "erin")
	if len(erins) != 2 || erins[0].Provider == erins[1].Provider {
		t.Errorf("a name in two books: %+v", erins)
	}
	g, ok := c.Read(ctx, "g-00000000e1")
	if !ok || g.Name != "Erin Cooper" || g.Addresses[0] != "erin.cooper@example.net" || g.Mail[0] != "erin.cooper" || g.Favourite {
		t.Errorf("read from Google's book: %+v %v", g, ok)
	}
	wa, ok := c.Read(ctx, all[2].ID)
	if !ok || wa.Provider != "communication" || wa.Number != "…1111" || wa.Groups[0] != "Studio" {
		t.Errorf("read from her WhatsApp book: %+v %v", wa, ok)
	}
	if grp, ok := c.Read(ctx, all[5].ID); !ok || grp.Class != "group" || grp.Name != "Studio" || grp.Members != 2 {
		t.Errorf("a group read: %+v %v", grp, ok)
	}
	if e, ok := p.Contact(ctx, "g-00000000a1"); !ok || e.Name != "Ana Example" || !e.Favourite || e.Mail[0] != "ana" {
		t.Errorf("her host's read in process: %+v %v", e, ok)
	}
	if _, ok := c.Read(ctx, "g-ffffffffff"); ok {
		t.Error("CONTROL: an id no book has")
	}
	b, _ := json.Marshal(all)
	if strings.Contains(string(b), "@") || strings.Contains(string(b), "example.") || strings.Contains(string(b), "491510") {
		t.Errorf("her screens' entries carry an address's domain or a whole number: %s", b)
	}
	if strings.Count(string(b), `"favourite":true`) != 1 {
		t.Errorf("one favourite marked: %s", b)
	}
	for _, call := range calls() {
		if !strings.HasPrefix(call, "nina_contacts_") {
			t.Errorf("asked of the book: %s", call)
		}
	}
	p.sups["google-services"].state = "stopped"
	before := len(calls())
	if all, _ := c.Find(ctx, ""); len(all) != 3 || len(calls()) != before {
		t.Errorf("CONTROL: a stopped book still asked: %d entries, %d calls", len(all), len(calls())-before)
	}
}

// Her People card's actions: contacts_find and contacts_read answer as events (contacts, contact), with masked
// addresses only. CONTROL: an id no book has is an error, no event.
func TestHerPeopleCardsActions(t *testing.T) {
	p, _, _ := contactsRig(t)
	var events []string
	p.event = func(kind string, data map[string]any) {
		b, _ := json.Marshal(data)
		events = append(events, kind+" "+string(b))
	}
	if ok, err := p.Action("contacts_find", `{"words":"erin"}`); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := p.Action("contacts_read", `{"id":"g-00000000e1"}`); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if len(events) != 2 || !strings.HasPrefix(events[0], `contacts {"entries":[`) || strings.Count(events[0], `"name":"Erin Cooper"`) != 2 ||
		!strings.HasPrefix(events[1], `contact {"entry":{"id":"g-00000000e1"`) || strings.Contains(strings.Join(events, ""), "erin.cooper@") {
		t.Errorf("her card's events: %v", events)
	}
	if ok, err := p.Action("contacts_read", `{"id":"wa-0000000000"}`); !ok || err == nil || len(events) != 2 {
		t.Errorf("CONTROL: an id no book has: %v %v", ok, err)
	}
}
