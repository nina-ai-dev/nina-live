package app

import (
	"fmt"
	"strings"

	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/setup"
)

// Every installed plugin answers her Settings' Test (G1, nina-controller 2026-12-19, for the Play testers: of the
// store's plugins only home-assistant had a Test, so "is it working?" had no answer for the rest). A plugin's own check
// (its plugin.yaml's test:, a built-in's registry.Tester) still answers for it; without one her host says what it
// knows of it: off, not started and why, waiting for its settings, working with its tools, or not running. No word
// here is any one plugin's.

// pluginHealth: what her host knows of an installed plugin, for its Test.
type pluginHealth struct {
	Name       string
	Off        bool     // turned off on its card
	NotStarted string   // her premises' words when they keep it from starting ("not started: …"; "": nothing keeps it)
	Process    bool     // it runs (a module or a process of its own); false: rules, premises or a persona only
	State      string   // its supervisor's: starting, ready, restarting, failed, stopped
	Err        string   // its last error
	Tools      int      // its tools offered to her tasks now
	Unset      []string // its required settings not set, by their labels
}

// working: the supervisor's states in which a plugin is working.
var working = map[string]bool{"ready": true}

// words: its Test's answer, in her words.
func (h pluginHealth) words() string {
	switch {
	case h.Off:
		return fmt.Sprintf("%s is off: On turns it back on.", h.Name)
	case len(h.NotStarted) > 0:
		return fmt.Sprintf("%s is %s.", h.Name, h.NotStarted) // her premises' own words (premisesRefuse)
	case len(h.Unset) > 0:
		return fmt.Sprintf("%s is waiting for its settings: %s.", h.Name, strings.Join(h.Unset, ", "))
	case !h.Process:
		return fmt.Sprintf("%s is working: it brings her rules, her premises or a persona, and no tools of its own.", h.Name)
	case working[h.State] && h.Tools > 1:
		return fmt.Sprintf("%s is working: its %d tools are hers.", h.Name, h.Tools)
	case working[h.State] && h.Tools > 0:
		return fmt.Sprintf("%s is working: its one tool is hers.", h.Name)
	case working[h.State]:
		return fmt.Sprintf("%s is working: it offers her tasks no tools of its own.", h.Name)
	case len(h.Err) > 0:
		return fmt.Sprintf("%s is not working: it is %s (%s).", h.Name, h.State, h.Err)
	}
	return fmt.Sprintf("%s is not working: it is %s.", h.Name, orElse(h.State, "not running"))
}

// ownTest: the plugin has a check of its own (its settings card's Test, its plugin.yaml's test:, a built-in's Tester).
func (m *marketUI) ownTest(name string) bool {
	for _, c := range m.settingsNow() {
		if c.Name == name && c.Test {
			return true
		}
	}
	if m.dir != nil {
		if d := m.dir(name); len(d) > 0 && hasTest(d) {
			return true
		}
	}
	if p, ok := registry.Lookup(name); ok {
		_, tester := p.(registry.Tester)
		return tester
	}
	return false
}

// health: what her host knows of an installed plugin, as its Test says it.
func (m *marketUI) health(name string) string {
	h := pluginHealth{Name: name, Off: m.off != nil && m.off(name), NotStarted: m.notStarted(name)}
	if m.procs != nil {
		if p := m.procs(); p != nil {
			if s := p.sup(name); s != nil {
				st := s.status()
				h.Process, h.State, h.Err = true, st.State, st.Error
				h.Tools = len(p.toolsFor(func(n string) bool { return n == name }))
			}
		}
	}
	saved := PluginConfig(name)
	for _, c := range m.settingsNow() {
		if c.Name != name {
			continue
		}
		for _, f := range c.Fields {
			fromSetup := len(c.Setup[f.Key]) > 0 && len(setup.ReadKey(c.Setup[f.Key])) > 0
			if f.Required && len(saved[f.Key]) == 0 && !fromSetup {
				h.Unset = append(h.Unset, orElse(f.Label, f.Key))
			}
		}
	}
	return h.words()
}

// orElse: s, or else when s is empty.
func orElse(s, otherwise string) string {
	if len(s) > 0 {
		return s
	}
	return otherwise
}
