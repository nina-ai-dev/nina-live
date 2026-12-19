package app

import (
	"context"
	"testing"
)

// G1 (nina-controller, 2026-12-19, for the Play testers): every installed plugin answers her Settings' Test. One with
// a check of its own answers with it; one without, with what her host knows of it, in her words. CONTROL:
// home-assistant's own Test (its card's) is answered by its own check, unchanged.
func TestEveryPluginAnswersItsTest(t *testing.T) {
	office := &binding{} // premises that admit host alone
	office.Premises, office.Plugin, office.Composition, office.Tasks.Plugins = "office", "office-worker", "c", []string{"host"}
	for _, c := range []struct {
		h    pluginHealth
		want string
	}{
		{pluginHealth{Name: "prana", Off: true, Process: true, State: "stopped"}, "prana is off: On turns it back on."},
		{pluginHealth{Name: "feeds", NotStarted: premisesRefuse(office)("feeds")}, // her premises' words, whole
			"feeds is not started: the office premises (office-worker) do not admit it."},
		{pluginHealth{Name: "kitchen", Process: true, State: "ready", Tools: 4, Unset: []string{"Mealie's address"}},
			"kitchen is waiting for its settings: Mealie's address."},
		{pluginHealth{Name: "household"}, "household is working: it brings her rules, her premises or a persona, and no tools of its own."},
		{pluginHealth{Name: "travel", Process: true, State: "ready", Tools: 3}, "travel is working: its 3 tools are hers."},
		{pluginHealth{Name: "host", Process: true, State: "ready", Tools: 1}, "host is working: its one tool is hers."},
		{pluginHealth{Name: "search", Process: true, State: "ready"}, "search is working: it offers her tasks no tools of its own."},
		{pluginHealth{Name: "tuya", Process: true, State: "failed", Err: "exited"}, "tuya is not working: it is failed (exited)."},
		{pluginHealth{Name: "tuya", Process: true, State: "starting"}, "tuya is not working: it is starting."},
	} {
		if got := c.h.words(); got != c.want {
			t.Errorf("%+v:\n got %q\nwant %q", c.h, got, c.want)
		}
	}

	t.Setenv("HOME", t.TempDir()) // her plugins' saved settings: none
	own := 0
	m := &marketUI{
		settings: func() []pluginSettings {
			return []pluginSettings{
				{Name: "home-assistant", Test: true, Fields: []ConfigField{{Key: "url", Label: "Its address", Required: true}}},
				{Name: "prana", Fields: []ConfigField{{Key: "units", Label: "Its units", Required: true}}},
			}
		},
		test: func(_ context.Context, name string) (string, error) { own++; return name + "'s own words", nil },
		off:  func(name string) bool { return name == "communication" },
	}
	for _, c := range []struct{ name, want string }{
		{"home-assistant", "home-assistant's own words"}, // CONTROL: its own Test
		{"prana", "prana is waiting for its settings: Its units."},
		{"communication", "communication is off: On turns it back on."},
		{"household", "household is working: it brings her rules, her premises or a persona, and no tools of its own."},
	} {
		if ok, err := m.Action("plugin_test", c.name); !ok || err != nil || m.last != c.want {
			t.Errorf("%s: %v %v, said %q, want %q", c.name, ok, err, m.last, c.want)
		}
	}
	if own != 1 {
		t.Errorf("its own Test ran %d times, want once (home-assistant's)", own)
	}
}
