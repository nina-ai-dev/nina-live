package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
)

func fauxSaying(t *testing.T, provider string, said ...string) *providers.FauxProviderRegistration {
	t.Helper()
	f := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: provider})
	t.Cleanup(f.Unregister)
	var steps []providers.FauxResponseStep
	for _, s := range said {
		steps = append(steps, providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxText(s)}, ai.StopStop)))
	}
	f.SetResponses(steps)
	return f
}

// Nina starts with no key (Docker's first start), says so when a model is needed, asks none, and uses the key as soon
// as it is saved, without a restart.
func TestAKeySavedAfterTheStart(t *testing.T) {
	key := filepath.Join(t.TempDir(), "keys", "gemini.key")
	f := fauxSaying(t, "faux-late", "Because it was cold.", "Done.", "Done again.")
	strained := 0
	var notes []string
	r, err := New(Config{ModelValue: f.GetModel(), KeyFile: key, System: "test", Timeout: 5 * time.Second,
		Strain: func(error) { strained++ }, Note: func(_, text string) { notes = append(notes, text) }})
	if err != nil {
		t.Fatalf("no key yet, and she does not start: %v", err)
	}
	if _, err := r.Ask(context.Background(), "s", "why?"); !errors.Is(err, ErrNoKey) {
		t.Errorf("asked with no key: %v", err)
	}
	task := r.Delegate("do it", "info")
	<-task.Done
	if !errors.Is(task.Err, ErrNoKey) || task.Result != "" || len(notes) != 1 || !strings.Contains(notes[0], "setup page") {
		t.Errorf("a task with no key: %v %q, told %q", task.Err, task.Result, notes)
	}
	if strained != 0 {
		t.Errorf("a missing key was told as her model's state (%d)", strained)
	}
	if all, active := r.Models(); len(all) != 1 || len(active) != 1 {
		t.Errorf("her screens: %v %v", all, active)
	}
	os.MkdirAll(filepath.Dir(key), 0o700)
	os.WriteFile(key, []byte(" \n"), 0o600) // saved empty: no key either
	if _, err := r.Ask(context.Background(), "s", "why?"); !errors.Is(err, ErrNoKey) {
		t.Errorf("asked with an empty key: %v", err)
	}
	os.WriteFile(key, []byte("faux"), 0o600)
	if out, err := r.Ask(context.Background(), "s", "why?"); err != nil || out != "Because it was cold." {
		t.Errorf("after the key was saved: %q %v", out, err)
	}
	if got := r.keyOf("faux-late"); got != "faux" {
		t.Errorf("her task's key: %q", got)
	}
	task = r.Delegate("do it", "info")
	<-task.Done
	if task.Err != nil || task.Result != "Done." {
		t.Errorf("a task after the key was saved: %v %q", task.Err, task.Result)
	}
}

// A fallback whose key was never given (the Android app's OpenRouter key is optional) is left out, and she starts.
func TestAFallbackWithNoKeyIsLeftOut(t *testing.T) {
	dir := t.TempDir()
	key, none := filepath.Join(dir, "gemini.key"), filepath.Join(dir, "openrouter.env")
	os.WriteFile(key, []byte("faux"), 0o600)
	main, other := fauxSaying(t, "faux-main", "Yes."), fauxSaying(t, "faux-other", "The other model.")
	r, err := New(Config{ModelValue: main.GetModel(), KeyFile: key, System: "test", Timeout: 5 * time.Second,
		Fallbacks: []Fallback{{ModelValue: other.GetModel(), KeyFile: none}}})
	if err != nil {
		t.Fatalf("an optional key is missing, and she does not start: %v", err)
	}
	if c := r.chain(); len(c) != 1 || c[0].model.Provider != main.GetModel().Provider {
		t.Errorf("the models used: %d", len(c))
	}
	if all, active := r.Models(); len(all) != 2 || len(active) != 2 {
		t.Errorf("her screens still show both: %v %v", all, active)
	}
	if out, err := r.Ask(context.Background(), "s", "q"); err != nil || out != "Yes." {
		t.Errorf("%q %v", out, err)
	}
	os.WriteFile(none, []byte("OPENROUTER_API_KEY=x"), 0o600)
	os.Remove(key) // the other way round: the fallback has a key, the first model has none
	if c := r.chain(); len(c) != 0 && c[0].key() == "" && len(c) != 2 {
		t.Errorf("the models used: %d", len(c))
	}
	os.WriteFile(none, []byte("bare"), 0o600)
	if out, err := r.Ask(context.Background(), "s", "q"); err != nil || out != "The other model." {
		t.Errorf("the fallback alone: %q %v", out, err)
	}
}

// CONTROL: a key that is there and cannot be read still stops the start: a mistake, not a key to come.
func TestAKeyThatCannotBeReadStopsTheStart(t *testing.T) {
	f := fauxSaying(t, "faux-bad")
	if _, err := New(Config{ModelValue: f.GetModel(), KeyFile: t.TempDir(), System: "test"}); err == nil {
		t.Error("a folder was taken for a key to come")
	}
}

// A local model needs no key: a chain of Ollama alone is asked, not ended as ErrNoKey before any model is (the bench
// harness, 2026-12-11: TASKS=local failed every task with "no API key").
func TestALocalModelNeedsNoKey(t *testing.T) {
	r, err := New(Config{Provider: "ollama", Model: "gpt-oss:20b", System: "test", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if c := r.chain(); len(c) != 1 || c[0].key() == "" {
		t.Errorf("her chain of a local model has no key: %d models", len(c))
	}
}
