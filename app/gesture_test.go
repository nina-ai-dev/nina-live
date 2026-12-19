package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/core"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// A touch on a contact (gesture.go): the panel's gesture action names the provider's id, and her host reads the entry
// again from its own book (the contacts facility), so what is before them is the book's: a Google contact's address in
// full (what an invitation or a mail names), a WhatsApp entry's masked number, groups and the id to send to.
// CONTROLS: an id no book has, another skill, or a malformed action put nothing before them and leave what was.
func TestATouchedContactIsReadAgainFromItsBook(t *testing.T) {
	p, _, _ := contactsRig(t)
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	a := &App{procs: p}
	a.K = &core.Core{Log: L, Cfg: core.Config{Now: func() float64 { return 1000 }, ReadItem: a.readItem}}
	if err := a.gesture(`{"item":{"skill":"contacts","class":"person","id":"g-00000000e1","part":"mail"}}`); err != nil {
		t.Fatal(err)
	}
	if e, ok := a.K.Pointing(); !ok || e.Name != "Erin Cooper" || !strings.Contains(e.Words, "their mail (") ||
		strings.Contains(e.Words, "@") || e.Address != "erin.cooper@example.net" { // the address: her host's, never her voice's
		t.Fatalf("a Google contact before them: %+v %v", e, ok)
	}
	bo := p.chat.Find(context.Background(), "", "Bo Lind")[0].ID
	if err := a.gesture(fmt.Sprintf(`{"item":{"skill":"contacts","class":"person","id":%q,"part":"whatsapp"}}`, bo)); err != nil {
		t.Fatal(err)
	}
	e, ok := a.K.Pointing()
	if !ok || e.Name != "Bo Lind" || !strings.Contains(e.Words, "…2222, in Studio") || strings.Contains(e.Words, bo) || e.Address != bo {
		t.Fatalf("a WhatsApp contact before them: %+v %v", e, ok)
	}
	for _, bad := range []string{`{"item":{"skill":"contacts","class":"person","id":"g-0000000000"}}`,
		`{"item":{"skill":"sensors","class":"place","id":"office"}}`, `not json`} {
		if err := a.gesture(bad); err == nil {
			t.Errorf("CONTROL: %s put before them", bad)
		}
	}
	if e, _ := a.K.Pointing(); e.ID != bo {
		t.Errorf("CONTROL: a failed touch replaced it: %+v", e)
	}
}

// A task's "it" (the person's words named no one: "invite her", a contact touched): her host fills it from what is
// before them before her rules judge the deed, so the deed is judged and done on the contact's own address; what the
// task is to ask first comes back as the refusal, nothing called. CONTROLS: a call with no "it" is as it was; with
// nothing to fill it, refused.
func TestATasksItIsWhatIsBeforeThem(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  cal_invite: {deed: invite, class: person}\n"), 0o600)
	var got []map[string]any
	invite := tasks.Tool{Name: "cal_invite", Call: func(_ context.Context, a map[string]any) (string, string) {
		got = append(got, a)
		return "done", "invited"
	}}
	var deeds []string
	judge := func(_ context.Context, _, _, deed, class string, _ dialoguegate.Said) (func(bool), string) {
		deeds = append(deeds, deed+" "+class)
		return func(bool) {}, ""
	}
	ask := ""
	it := func(deed string) (core.Entry, string) {
		if ask != "" {
			return core.Entry{}, ask
		}
		return core.Entry{Name: "Erin Cooper", Address: "erin.cooper@example.net"}, ""
	}
	ts := tied("google", dir, []tasks.Tool{invite}, judge, it, nil, func(string, ...any) {})
	if !strings.Contains(ts[0].Description, itNote) {
		t.Errorf("the tool does not say what \"it\" is: %q", ts[0].Description)
	}
	if d := tied("google", dir, []tasks.Tool{invite}, judge, nil, nil, func(string, ...any) {})[0].Description; strings.Contains(d, itNote) {
		t.Errorf("CONTROL: with nothing to fill it, the tool offers it: %q", d)
	}
	ctx := context.Background()
	if st, _ := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "it"}); st != "done" || len(got) != 1 ||
		got[0]["emails"] != "erin.cooper@example.net" || got[0]["event"] != "tea" || len(deeds) != 1 {
		t.Fatalf("filled: %s %v %v", st, got, deeds)
	}
	ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "bo@example.org"})
	if got[1]["emails"] != "bo@example.org" {
		t.Errorf("CONTROL: a call without it: %v", got[1])
	}
	ask = "Not done: ask them first whether they mean Erin Cooper"
	if st, text := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "It"}); st != "refused" || text != ask || len(got) != 2 {
		t.Errorf("to ask first: %s %q, called %d", st, text, len(got))
	}
	if _, why := fillIt(nil, "invite", map[string]any{"emails": "it"}); why == "" {
		t.Error("CONTROL: nothing to fill it with, and it went")
	}
}

// A touched contact whose book cannot be asked now (the contacts provider restarting, offline) is still before them:
// only a book that answered can say it no longer has the contact (adhoc-to-rules T6; claudia's review: any failed
// call read as "gone", so a touch ended whenever the provider was out of reach). CONTROL: an id the book answers it
// does not have is gone, as before.
func TestATouchedContactStaysWhileItsBookCannotBeAsked(t *testing.T) {
	p, _, _ := contactsRig(t)
	a := &App{procs: p}
	ctx := context.Background()
	if _, err := a.readItem(ctx, core.Item{Skill: "contacts", Class: "person", ID: "g-0000000000"}); !errors.Is(err, core.ErrGone) {
		t.Errorf("CONTROL: an id its book answers it has not: %v, want gone", err)
	}
	if e, err := a.readItem(ctx, core.Item{Skill: "contacts", Class: "person", ID: "g-00000000e1"}); err != nil || e.Name != "Erin Cooper" {
		t.Fatalf("a contact its book has: %+v %v", e, err)
	}
	p.mu.Lock()
	p.running["google-services"] = "127.0.0.1:1" // its book out of reach: nothing listens there
	p.mu.Unlock()
	if _, err := a.readItem(ctx, core.Item{Skill: "contacts", Class: "person", ID: "g-00000000e1"}); err == nil || errors.Is(err, core.ErrGone) {
		t.Errorf("a contact whose book cannot be asked: %v, want an error that is not gone", err)
	}
}
