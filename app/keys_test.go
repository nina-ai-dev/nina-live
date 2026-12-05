package app

import (
	"os"
	"path/filepath"
	"testing"
)

// PROTOTYPE (s-5621d2ba). Her two Gemini keys: the voice's and her tasks' (tasks, fallbacks, search, narration). Both
// there: each its own. One there: everything on it, as with one key before (a desktop). None: her setup mode, where
// her voice is a Live model (a text mind with its own provider never is). CONTROL: a desktop naming one file for all
// keeps every path as it was, and has no tasks key file of its own. Her tasks' key alone: whole, her voice off.
func TestHerTwoGeminiKeys(t *testing.T) {
	dir := t.TempDir()
	voice, tasks := filepath.Join(dir, "gemini.key"), filepath.Join(dir, "gemini-tasks.key")
	conf := func() Config {
		var c Config
		y := "tasks: {enabled: true, provider: google, model: m, key: " + tasks + ", fallback: [{provider: google, model: f, key: " + tasks + "}, {provider: openrouter, model: o, key: /or.env}]}\n" +
			"search: {enabled: true, models: [m], key: " + tasks + "}\nnarration: {enabled: true, provider: google, google_key: " + tasks + "}\n"
		if err := LoadConfig([]byte(y), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	put := func(p string, on bool) {
		os.Remove(p)
		if on {
			os.WriteFile(p, []byte("AIza-x\n"), 0o600)
		}
	}
	for _, tc := range []struct {
		what             string
		hasVoice, hasTsk bool
		live, setupOnly  bool
		wantVoice, wantT string
		voiceOff         bool
	}{
		{"both", true, true, true, false, voice, tasks, false},
		{"the voice's only: her tasks on it", true, false, true, false, voice, voice, false},
		{"her tasks' only (her voice not wanted): whole, her voice off, typed words on her tasks' key", false, true, true, false, tasks, tasks, true},
		{"her tasks' only, a text mind: nothing off", false, true, false, false, tasks, tasks, false},
		{"none: her setup mode", false, false, true, true, voice, tasks, false},
		{"none, a text mind: no setup mode", false, false, false, false, voice, tasks, false},
	} {
		put(voice, tc.hasVoice)
		put(tasks, tc.hasTsk)
		c, v := conf(), voice
		if tk := tasksKeyFile(c, v); tk != tasks {
			t.Fatalf("%s: tasks key file %q", tc.what, tk)
		}
		got, off := resolveGeminiKeys(&c, &v, tc.live)
		if off != tc.voiceOff {
			t.Errorf("%s: voice off %v", tc.what, off)
		}
		if got != tc.setupOnly || v != tc.wantVoice || c.Tasks.Key != tc.wantT || c.Tasks.Fallback[0].Key != tc.wantT ||
			c.Search.Key != tc.wantT || c.Narration.GoogleKey != tc.wantT {
			t.Errorf("%s: setup mode %v, voice %q, tasks %q, fallback %q, search %q, narration %q", tc.what, got, v, c.Tasks.Key,
				c.Tasks.Fallback[0].Key, c.Search.Key, c.Narration.GoogleKey)
		}
		if c.Tasks.Fallback[1].Key != "/or.env" {
			t.Errorf("%s: another provider's key changed: %q", tc.what, c.Tasks.Fallback[1].Key)
		}
		if tc.setupOnly {
			setupOnlyConfig(&c)
			if c.Tasks.Enabled || c.Search.Enabled || c.Narration.Enabled {
				t.Errorf("%s: setup mode keeps tasks %v, search %v, narration %v", tc.what, c.Tasks.Enabled, c.Search.Enabled, c.Narration.Enabled)
			}
		}
	}
	// CONTROL: one file for everything (a desktop): nothing changes, no tasks file of its own
	put(voice, true)
	var c Config
	LoadConfig([]byte("tasks: {enabled: true, provider: google, model: m, key: "+voice+"}\nsearch: {enabled: true, key: "+voice+"}\n"), &c)
	v := voice
	if tk := tasksKeyFile(c, v); tk != "" {
		t.Errorf("CONTROL: one key, a tasks file %q", tk)
	}
	if so, off := resolveGeminiKeys(&c, &v, true); so || off || v != voice || c.Tasks.Key != voice || c.Search.Key != voice {
		t.Errorf("CONTROL: one key changed: %q %q %q", v, c.Tasks.Key, c.Search.Key)
	}
	if !liveVoice("gemini-3.1-flash-live-preview") || liveVoice("openrouter:x/y") {
		t.Error("liveVoice")
	}
}
