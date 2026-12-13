package app

import (
	"context"
	"fmt"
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
	if e, ok := a.K.Pointing(); !ok || e.Name != "Erin Cooper" || !strings.Contains(e.Words, "mail erin.cooper@example.net (") {
		t.Fatalf("a Google contact before them: %+v %v", e, ok)
	}
	bo := p.chat.Find(context.Background(), "", "Bo Lind")[0].ID
	if err := a.gesture(fmt.Sprintf(`{"item":{"skill":"contacts","class":"person","id":%q,"part":"whatsapp"}}`, bo)); err != nil {
		t.Fatal(err)
	}
	e, ok := a.K.Pointing()
	if !ok || e.Name != "Bo Lind" || !strings.Contains(e.Words, "…2222, in Studio") || !strings.Contains(e.Words, "to: "+bo) {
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
