package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin's state reaches everybody (docs/design/plugin-health.md; the user, 2026-12-11: "if Tuya is not logged in
// … the person, the director, everybody knows the state of the plugin"): Tuya's own word that it is no longer signed
// in is in her world (its line, and its study light's line naming it, in what her tasks read), on her rules' port
// plugin(tuya, unsigned), in her log, and said to the person once; her rules refuse a deed on that light, with the plugin's words and fix; the same word again is not said again; signed in
// again, the light is hers and the person is told once. CONTROL: the bedroom light, Home Assistant's, is untouched
// throughout.
func TestAPluginsStateReachesHerWorldHerRulesAndThePerson(t *testing.T) {
	mapPath := filepath.Join(t.TempDir(), "map.json")
	const fixture = `{
		"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r2":{"name":"study","words":["study"]}},
		"lights":{
			"l1":{"room":"r1","words":["bedroom light"],"entity":"light.test_bedroom"},
			"l2":{"room":"r2","words":["study light"],"entity":"light.test_study","source":"tuya"}
		}
	}`
	if err := os.WriteFile(mapPath, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	rigMap = mapPath
	defer func() { rigMap = "" }()
	r := newRig(t, tasks.All)
	k := r.k
	for e, st := range map[string]string{"light.test_bedroom": "on", "light.test_study": "off"} {
		k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: st}}))
	}
	k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "settle"}))
	notes := func() (n int, last string) {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		for _, s := range r.v.notes {
			if strings.Contains(s, "tuya plugin") {
				n, last = n+1, s
			}
		}
		return
	}
	lines := func() string { return strings.Join(k.WorldLines(), "\n") }
	ok := func() (study, bedroom bool) {
		s := homeOf(k.World).State()
		return s.Lights["l2"].OK, s.Lights["l1"].OK
	}
	if s, b := ok(); !s || !b {
		t.Fatalf("before: study %v, bedroom %v", s, b)
	}

	k.PluginHealth("tuya", "link", "unsigned", "its token was refused; sign in again on her Settings, Tuya")
	k.PluginHealth("tuya", "link", "unsigned", "its token was refused; sign in again on her Settings, Tuya") // again: nothing
	if s, b := ok(); s || !b {
		t.Fatalf("Tuya unsigned: study %v (want not ok), bedroom %v (want ok)", s, b)
	}
	l := lines()
	if !strings.Contains(l, "the tuya plugin's service: not signed in") || !strings.Contains(l, "sign in again on her Settings, Tuya") ||
		!strings.Contains(l, "study light (its plugin tuya: not signed in") {
		t.Fatalf("what her tasks read:\n%s", l)
	}
	if strings.Contains(l, "bedroom light (its plugin") {
		t.Fatalf("CONTROL: the bedroom light named a plugin:\n%s", l)
	}
	if w := homeOf(k.World).B.Weight("plugin"); w([]string{"tuya", "unsigned"}, nil) != 1 {
		t.Fatal("her rules' port plugin(tuya, unsigned) is not 1")
	}
	// her rules refuse a deed on it, and the refusal carries the plugin's words and its fix (step 4); CONTROL: a
	// refusal of the bedroom light, nobody's plugin's, for its own reason, carries none
	on := func(role string) map[string]any {
		for _, tool := range k.HomeToolsFrom(FromVoice) {
			if tool.Name == "home_devices" { // the lights: her member devices (HOME-MODEL.md §10 step 7)
				ctx := dialoguegate.WithPersonWords(context.Background(), "Turn on the light.")
				return ToolResult(tool.Call(ctx, map[string]any{"intent": "ON", "device": role}))
			}
		}
		t.Fatal("no home_devices")
		return nil
	}
	if res := on("study light"); res["status"] != "refused" || !strings.Contains(res["text"].(string), "its plugin tuya: not signed in") ||
		!strings.Contains(res["text"].(string), "sign in again on her Settings, Tuya") {
		t.Fatalf("a deed on Tuya's light: %v", res)
	}
	if res := on("bedroom light"); res["status"] != "refused" || strings.Contains(res["text"].(string), "plugin") {
		t.Fatalf("CONTROL: the bedroom light, already on: %v", res)
	}
	time.Sleep(100 * time.Millisecond)
	if n, last := notes(); n != 1 || !strings.Contains(last, "is no longer signed in") || !strings.Contains(last, "sign in again") {
		t.Fatalf("the person told %d times: %q", n, last)
	}

	k.PluginHealth("tuya", "link", "well", "")
	k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.test_study", State: "off"}}))
	if s, b := ok(); !s || !b {
		t.Fatalf("signed in again: study %v, bedroom %v", s, b)
	}
	time.Sleep(100 * time.Millisecond)
	if n, last := notes(); n != 2 || !strings.Contains(last, "works again") {
		t.Fatalf("its way back told: %d, %q", n, last)
	}
	k.PluginHealth("tuya", "module", "starting", "") // a start is no news
	time.Sleep(100 * time.Millisecond)
	if n, _ := notes(); n != 2 {
		t.Fatalf("a start was told: %d", n)
	}
	// never set up (no account given yet): its devices are away and its line says so, the person is told nothing,
	// and the first set-up is no "works again"; nor after a lapsed sign-in whose account the person took away
	k.PluginHealth("tuya", "module", "running", "")
	k.PluginHealth("tuya", "link", "unset", "no Tuya account yet; add one on her Settings, Tuya")
	if s, b := ok(); s || !b {
		t.Fatalf("Tuya unset: study %v (want not ok), bedroom %v (want ok)", s, b)
	}
	if l := lines(); !strings.Contains(l, "the tuya plugin's service: not set up yet") || !strings.Contains(l, "add one on her Settings, Tuya") {
		t.Fatalf("what her tasks read of an unset plugin:\n%s", l)
	}
	if w := homeOf(k.World).B.Weight("plugin"); w([]string{"tuya", "unset"}, nil) != 1 {
		t.Fatal("her rules' port plugin(tuya, unset) is not 1")
	}
	k.PluginHealth("tuya", "link", "well", "")
	k.PluginHealth("tuya", "link", "unsigned", "its token was refused")
	k.PluginHealth("tuya", "link", "unset", "the account was removed")
	k.PluginHealth("tuya", "link", "well", "")
	k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.test_study", State: "off"}}))
	time.Sleep(100 * time.Millisecond)
	if n, last := notes(); n != 3 || !strings.Contains(last, "is no longer signed in") {
		t.Fatalf("unset and its set-up are no news (only the lapse between them is): %d, %q", n, last)
	}
	// kept while quiet: the newer word of the same plugin replaces the older; another plugin's stays
	k.keepNote("plugin prana", "Her prana plugin cannot reach its service: …")
	k.keepNote("plugin tuya", "Her tuya plugin is no longer signed in: …")
	k.mu.Lock()
	k.presenceSeen, k.presence.Present = true, false
	k.mu.Unlock()
	k.PluginHealth("tuya", "link", "unreachable", "its cloud did not answer")
	k.loop.mu.Lock()
	var said []string
	for _, n := range k.loop.kept {
		said = append(said, n.note)
	}
	k.loop.mu.Unlock()
	kept := strings.Join(said, "|")
	if strings.Count(kept, "Her tuya plugin") != 1 || !strings.Contains(kept, "Her tuya plugin cannot reach its service") ||
		!strings.Contains(kept, "Her prana plugin") {
		t.Fatalf("kept: %s", kept)
	}
}
