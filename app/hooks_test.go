package app

import (
	"context"
	"testing"
	"time"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// A plugin's hooks wait for her: a task before her task runner is an error, an event before her screens is dropped,
// and both reach her once given.
func TestPluginHooksWaitForHer(t *testing.T) {
	h := &pluginHooks{}
	act := []registry.Active{{Env: registry.Env{Name: "communication"}}}
	h.give(act)
	env := act[0].Env
	if _, err := env.Task(context.Background(), "hi"); err == nil {
		t.Fatal("a task with no task runner: no error")
	}
	env.Event("whatsapp", map[string]any{"x": 1}) // dropped, no panic
	env.Changed()
	var got string
	h.setEvent(func(kind string, _ map[string]any) { got = kind })
	env.Event("wa_message", nil)
	if got != "wa_message" {
		t.Fatalf("event: %q", got)
	}
	h.mu.Lock()
	h.task = func(_ context.Context, goal string) (string, error) { return "re: " + goal, nil }
	h.mu.Unlock()
	if r, err := env.Task(context.Background(), "hi"); err != nil || r != "re: hi" {
		t.Fatalf("task: %q %v", r, err)
	}
	if env.Strain == nil {
		t.Fatal("no strain")
	}
}

// WhatsApp's old section is the communication plugin's config, as it was.
func TestWhatsAppSectionIsTheCommunicationPluginsConfig(t *testing.T) {
	var c Config
	c.WhatsApp.Enabled, c.WhatsApp.Answer, c.WhatsApp.Keep, c.WhatsApp.MinGap = true, "self", []string{"self"}, 3*time.Second
	m := legacyConfig(c, "communication")
	if m["enabled"] != true || m["answer"] != "self" || m["min_gap"] != "3s" {
		t.Fatalf("%v", m)
	}
	if k, _ := m["keep"].([]string); len(k) != 1 || k[0] != "self" {
		t.Fatalf("keep: %v", m["keep"])
	}
	if _, ok := m["show"]; ok {
		t.Fatal("an empty list given")
	}
}

// Not enabled there, the section's store still names where the plugin keeps it (a SITL's own store).
func TestAnOffSectionStillPlacesTheStore(t *testing.T) {
	var c Config
	if m := legacyConfig(c, "communication"); m != nil {
		t.Fatalf("no section: %v", m)
	}
	c.WhatsApp.Store = "/run/x/wa.db"
	if m := legacyConfig(c, "communication"); m["store"] != "/run/x/wa.db" || m["enabled"] != nil {
		t.Fatalf("%v", m)
	}
}
