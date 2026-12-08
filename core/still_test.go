package core

import (
	"path/filepath"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// a voice that keeps what she tells her screens
type screensVoice struct{ last map[string]any }

func (v *screensVoice) Context(key, line string)      {}
func (v *screensVoice) Note(level, text string) error { return nil }
func (v *screensVoice) Log(kind string, f map[string]any) {
	if kind == "settings" {
		v.last = f
	}
}

// Her screens' stillness: her config's by default, her Settings' choice over it, and back to the config's.
func TestStillFromConfigAndSettings(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Log: L, Still: true, Now: func() float64 { return 1 }}}
	v := &screensVoice{}
	k.voice = v
	k.settingsNow()
	if v.last["still"] != true {
		t.Fatalf("the config's still not told: %v", v.last["still"])
	}
	for _, c := range []struct {
		arg  string
		want bool
	}{{"off", false}, {"on", true}, {"", true}} {
		if done, err := k.Action("still", c.arg); !done || err != nil {
			t.Fatalf("still %q: %v %v", c.arg, done, err)
		}
		if v.last["still"] != c.want {
			t.Fatalf("still %q: screens told %v, want %v", c.arg, v.last["still"], c.want)
		}
	}
	k.Cfg.Still = false
	k.Action("still", "")
	if v.last["still"] != false {
		t.Fatal("unset, the config's (off) not followed")
	}
	if _, err := k.Action("still", "maybe"); err == nil {
		t.Fatal("an argument that is neither on nor off was taken")
	}
}
