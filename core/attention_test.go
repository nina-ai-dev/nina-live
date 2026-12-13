package core

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// A touch on her cards (core/attention.go): the item is read again by its id, and what its reader says is what is before
// them: her voice's silent context (the entry and its id), her log; nothing is said and nothing is done. A newer touch
// replaces it; its end clears the voice's context. CONTROLS: an item with no id, or one its reader does not know, puts
// nothing before them and leaves what was; the card's own words never reach her (only the reader's); a touch with no
// reader is refused; an older touch's end does not clear a newer one.
func TestATouchPutsTheEntryBeforeThemInSilence(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1000.0
	v := &voice{}
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return now }}}
	k.SetVoice(v)
	erin := Item{Skill: "contacts", Class: "person", ID: "wa-1a2b", Part: "whatsapp"}
	if _, err := k.Point(context.Background(), erin, ViaRoom); err == nil {
		t.Fatal("CONTROL: a touch with nothing to read it")
	}
	var read []Item
	k.Cfg.ReadItem = func(_ context.Context, it Item) (Entry, error) {
		read = append(read, it)
		switch it.ID {
		case "wa-1a2b":
			return Entry{Item: Item{ID: "forged"}, Name: "Erin Cooper", Words: "Erin Cooper on whatsapp (…1234, in Choir); a message to them is chat_send with to: wa-1a2b"}, nil
		case "wa-9z":
			return Entry{Name: "Tomas Brand", Words: "Tomas Brand on whatsapp; to: wa-9z"}, nil
		}
		return Entry{}, errors.New("no one of her groups has that id now")
	}
	e, err := k.Point(context.Background(), erin, ViaRoom)
	if err != nil || e.ID != "wa-1a2b" || e.Name != "Erin Cooper" || len(read) != 1 || read[0] != erin {
		t.Fatalf("touched: %+v %v %v", e, err, read)
	}
	if got, ok := k.Pointing(); !ok || got.ID != "wa-1a2b" {
		t.Fatalf("before them: %+v %v", got, ok)
	}
	last := v.context[len(v.context)-1]
	if !strings.Contains(last, "to: wa-1a2b") || !strings.Contains(last, "Say nothing about it on your own") || len(v.notes) != 0 {
		t.Fatalf("her voice: %q, notes %v", last, v.notes)
	}
	for _, bad := range []Item{{Skill: "contacts", Class: "person"}, {Skill: "contacts", Class: "person", ID: "wa-gone"}} {
		if _, err := k.Point(context.Background(), bad, ViaRoom); err == nil {
			t.Errorf("CONTROL: %+v put before them", bad)
		}
	}
	if got, _ := k.Pointing(); got.ID != "wa-1a2b" || len(v.context) != 1 {
		t.Errorf("CONTROL: a failed touch changed what is before them: %+v, %d context lines", got, len(v.context))
	}
	k.Point(context.Background(), Item{Skill: "contacts", Class: "person", ID: "wa-9z"}, ViaRoom)
	k.endPointing(1) // the first touch's end: the second stands
	if got, ok := k.Pointing(); !ok || got.ID != "wa-9z" || v.context[len(v.context)-1] == "" {
		t.Errorf("CONTROL: an older touch's end cleared the newer: %+v %v", got, ok)
	}
	k.endPointing(2)
	if _, ok := k.Pointing(); ok || v.context[len(v.context)-1] != "" {
		t.Errorf("its end: still before them, or the voice still told: %q", v.context[len(v.context)-1])
	}
	k.Point(context.Background(), erin, ViaRoom)
	now += pointingFor + 1
	if _, ok := k.Pointing(); ok {
		t.Error("after its time: still before them")
	}
}
