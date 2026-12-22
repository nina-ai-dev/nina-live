package app

import (
	"context"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"github.com/nina-ai-dev/nina-live/chat"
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

// TestAChatTasksCallsCarryItsReading: a task a chat's message started carries its turn's reading into its calls, the
// voice's contract: a request, heard only for the owner's own words (their direct chat, or the number's own); anyone
// else's none, so her rules hold a deed they ask for (core TestARequestWithNoWordsOfTheirsWaitsForTheirYes: none is
// held and asked, heard goes). chat TestOnlyTheOwnersOwnWordsAreHeard says whose turn is the owner's. CONTROL: a
// plugin's own task (no chat turn) carries no reading, as before.
func TestAChatTasksCallsCarryItsReading(t *testing.T) {
	for _, c := range []struct {
		turn  chat.Turn
		quote string
	}{
		{chat.Turn{Via: chat.ViaDirect, Chat: "owner@s", Owner: true}, dialoguegate.QuoteHeard},
		{chat.Turn{Via: chat.ViaDirect, Chat: "ana@s"}, dialoguegate.QuoteNone},
		{chat.Turn{Via: chat.ViaGroup, Chat: "g1"}, dialoguegate.QuoteNone},
		{chat.Turn{Chat: "stranger@s"}, dialoguegate.QuoteNone},
	} {
		ctx, _, ok := taskContext(chat.WithTurn(context.Background(), c.turn))
		if s := dialoguegate.SaidOf(ctx); !ok || s.Force != dialoguegate.Request || s.Quote != c.quote {
			t.Errorf("%+v: %+v, want a request, quote %s", c.turn, s, c.quote)
		}
	}
	ctx, _, ok := taskContext(context.Background()) // CONTROL
	if s := dialoguegate.SaidOf(ctx); ok || s != (dialoguegate.Said{}) {
		t.Errorf("CONTROL: a plugin's own task: %+v", s)
	}
}
