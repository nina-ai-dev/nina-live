package app

import (
	"strings"
	"testing"
)

// A plugin's state is told to her health hook (core.PluginHealth; docs/design/plugin-health.md): its supervisor's
// states as its module's (a crash with its error), and its own self-check (plugin_health) as its link's, its why and
// its fix as the words. CONTROLS: another plugin's token, and a link that is no state, reach nothing.
func TestAPluginsStateReachesHerHealthHook(t *testing.T) {
	var got []string
	p := &procs{logf: t.Logf, tokens: map[string]string{"tok": "tuya"},
		health: func(plugin, variable, value, ref string) {
			got = append(got, plugin+" "+variable+" "+value+" ["+ref+"]")
		}}
	s := &plugSup{name: "tuya"}
	s.pp.Store(p)
	s.set("starting", "")
	s.set("failed", "exit status 2: its token file is missing")
	s.set("restarting", "")
	s.set("ready", "")
	if _, err := p.Action("plugin_health", `{"token":"bad","link":"unsigned"}`); err == nil {
		t.Fatal("CONTROL: another token was taken")
	}
	if _, err := p.Action("plugin_health", `{"token":"tok","link":"angry"}`); err == nil {
		t.Fatal("CONTROL: a link that is no state was taken")
	}
	if _, err := p.Action("plugin_health", `{"token":"tok","link":"unsigned","why":"Tuya refused its token.","fix":"sign in again on her Settings, Tuya"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Action("plugin_health", `{"token":"tok","link":"well","fix":"nothing to do"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Action("plugin_health", `{"token":"tok","link":"unset","why":"No Tuya account yet.","fix":"add one on her Settings, Tuya"}`); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"tuya module starting []",
		"tuya module failed [exit status 2: its token file is missing]",
		"tuya module starting []",
		"tuya module running []",
		"tuya link unsigned [Tuya refused its token; sign in again on her Settings, Tuya]",
		"tuya link well []",
		"tuya link unset [No Tuya account yet; add one on her Settings, Tuya]",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
