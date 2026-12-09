package core

import (
	"os"
	"path/filepath"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Her Settings' thinking level: low by default, the person's choice over it, told to her screens with her models'
// state (the model in use now). CONTROL: a level not offered (xhigh) is refused and the one chosen stays.
func TestHerSettingsChooseHowMuchHerModelsThink(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte("x"), 0o600)
	r, err := tasks.New(tasks.Config{Provider: "google", Model: "gemini-4-hydrogen", KeyFile: key, System: "test"})
	if err != nil {
		t.Fatal(err)
	}
	k := &Core{Log: L, Tasks: r, Cfg: Config{Log: L, Now: func() float64 { return 1 }}}
	v := &screensVoice{}
	k.voice = v
	told := func() map[string]any { tm, _ := v.last["task_models"].(map[string]any); return tm }
	k.settingsNow()
	if tm := told(); tm["thinking"] != "low" || tm["now"] != "google/gemini-4-hydrogen" {
		t.Fatalf("by default: %v", tm)
	}
	if done, err := k.Action("task_thinking", "High"); !done || err != nil {
		t.Fatal(done, err)
	}
	if tm := told(); tm["thinking"] != "high" {
		t.Fatalf("chosen: %v", tm["thinking"])
	}
	if _, err := k.Action("task_thinking", "xhigh"); err == nil {
		t.Error("CONTROL: xhigh taken")
	}
	if got, _ := r.Thinking(); got != "high" {
		t.Errorf("CONTROL: after xhigh, in use %s", got)
	}
}
