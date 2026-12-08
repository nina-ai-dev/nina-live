package core

import (
	"context"
	"path/filepath"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

type fakeWA struct{ links, unlinks, refreshes int }

func (f *fakeWA) SetShow([]string)                  {}
func (f *fakeWA) Shown() []string                   { return nil }
func (f *fakeWA) Info() map[string]any              { return map[string]any{"linked": f.links > f.unlinks} }
func (f *fakeWA) StartLink(context.Context) error   { f.links++; return nil }
func (f *fakeWA) Unlink(context.Context) error      { f.unlinks++; return nil }
func (f *fakeWA) RefreshGroups(ctx context.Context) { f.refreshes++ }

// her screens link and unlink her WhatsApp through the panel's actions; none is a setting
func TestWhatsAppDeviceActions(t *testing.T) {
	k := &Core{}
	if ok, err := k.Action("whatsapp_link", ""); !ok || err == nil {
		t.Fatalf("no WhatsApp: %v %v", ok, err)
	}
	w := &fakeWA{}
	k.WhatsApp = w
	for _, a := range []string{"whatsapp_link", "whatsapp_refresh", "whatsapp_unlink"} {
		if ok, err := k.Action(a, ""); !ok || err != nil {
			t.Fatalf("%s: %v %v", a, ok, err)
		}
	}
	if w.links != 1 || w.refreshes != 1 || w.unlinks != 1 {
		t.Fatalf("calls: %+v", w)
	}
}

type showWA struct {
	fakeWA
	shows [][]string
}

func (f *showWA) SetShow(s []string) { f.shows = append(f.shows, s) }

// the groups on her screen saved from the communication plugin's card: the names given to her WhatsApp; none ticked is
// none (an empty list, not nil, which would leave the last ones shown), and stays none when her settings are read again
// at her next start
func TestWhatsAppShowNoneIsNone(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	cfg := Config{Now: func() float64 { return 100 }}
	w := &showWA{}
	k := &Core{Log: L, Cfg: cfg, WhatsApp: w}
	if ok, err := k.Action("whatsapp_show", "Office, Pero Theia"); !ok || err != nil {
		t.Fatalf("show: %v %v", ok, err)
	}
	if ok, err := k.Action("whatsapp_show", " "); !ok || err != nil {
		t.Fatalf("none: %v %v", ok, err)
	}
	if len(w.shows) != 2 || len(w.shows[0]) != 2 || w.shows[0][1] != "Pero Theia" || w.shows[1] == nil || len(w.shows[1]) != 0 {
		t.Fatalf("given: %#v", w.shows)
	}
	again := &showWA{}
	k2 := &Core{Log: L, Cfg: cfg}
	k2.loadSettings(context.Background())
	k2.UseWhatsApp(again)
	if len(again.shows) != 1 || again.shows[0] == nil || len(again.shows[0]) != 0 {
		t.Errorf("at the next start: %#v", again.shows)
	}
}
