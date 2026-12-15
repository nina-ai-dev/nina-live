package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
)

func loadVoice(t *testing.T, yml string) *dialogue.Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "dialogue.yaml")
	if err := os.WriteFile(p, []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := dialogue.LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func webBlock(t *testing.T, c *dialogue.Config) map[string]any {
	t.Helper()
	n, ok := c.Plugins["web"]
	if !ok {
		t.Fatal("no web block")
	}
	var m map[string]any
	if err := n.Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

// What of her voice is hers is given by her (fsttm-live-generic phase B): with a config that says nothing of it, her
// name, the lines told to her voice model, her panel's cookie and title, her OpenRouter key's file. CONTROL: what a
// machine's own config sets is kept, and a google: mind keeps its AI Studio key (no key file put in its place).
func TestHerVoiceIsHersWhereHerConfigSaysNothing(t *testing.T) {
	c := loadVoice(t, "models: {mind: \"openrouter:some/model\"}\nplugins:\n  web: {enabled: true, addr: \"127.0.0.1:8770\"}\n")
	herVoice(c)
	if len(c.Dialog.Names) != 1 || c.Dialog.Names[0] != "Nina" {
		t.Errorf("names: %v", c.Dialog.Names)
	}
	w := c.Dialog.Words
	if w.StopTail != ", stop the radio." || w.ReadShownSay == "" || w.Woken == "" || w.ProgramOn == "" {
		t.Errorf("words: %+v", w)
	}
	if web := webBlock(t, c); web["cookie"] != "nina_panel" || web["title"] != "Nina" || web["addr"] != "127.0.0.1:8770" {
		t.Errorf("her panel: %v", web)
	}
	if c.Models.MindKey != "~/.config/nina/openrouter.env" {
		t.Errorf("her mind's key: %q", c.Models.MindKey)
	}

	own := loadVoice(t, "models: {mind: \"google:some-model\"}\ndialog:\n  names: [Ada]\n  words: {stop_tail: \", stop the music.\"}\n"+
		"plugins:\n  web: {enabled: true, cookie: other_panel, title: Ada}\n")
	herVoice(own)
	if own.Dialog.Names[0] != "Ada" || own.Dialog.Words.StopTail != ", stop the music." || own.Dialog.Words.Woken == "" {
		t.Errorf("CONTROL, the machine's own: %v %+v", own.Dialog.Names, own.Dialog.Words)
	}
	if web := webBlock(t, own); web["cookie"] != "other_panel" || web["title"] != "Ada" {
		t.Errorf("CONTROL, the machine's panel: %v", web)
	}
	if own.Models.MindKey != "" {
		t.Errorf("CONTROL, a google: mind got a key file: %q", own.Models.MindKey)
	}
}

// Her events her pages act on reach them: each is declared to her panel (moved from fsttm-live's shown_test, Pascal
// 2026-12-13: the which-one card logged every second, never drawn, because "choices" did not leave the panel).
func TestHerEventsAreDeclaredToHerPanel(t *testing.T) {
	for _, k := range []string{"setup_say", "photos_pick", "album_photos", "view", "stage", "settings", "confirm", "choices",
		"contacts", "contact", "tasks", "notes", "narration", "personas", "persona", "surprises", "presence", "whatsapp",
		"weather_series"} {
		if !herKinds[k].Shown {
			t.Errorf("%s: not declared shown to her pages", k)
		}
	}
	for _, k := range []string{"narration", "personas", "persona", "surprises", "settings", "view", "whatsapp"} {
		if !herKinds[k].Sticky {
			t.Errorf("%s: a page loading now does not get its last one", k)
		}
	}
}
