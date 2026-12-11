package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin's state reaches everybody (docs/design/plugin-health.md; the user, 2026-12-11: "if Tuya is not logged in
// … the person, the director, everybody knows the state of the plugin"): Tuya's own word that it is no longer signed
// in is in her world (its line, and its study light's line naming it, in what her tasks read), on her rules' port
// plugin(tuya, unsigned), in her log, and said to the person once; the same word again is not said again; signed in
// again, the light is hers and the person is told once. CONTROL: the bedroom light, Home Assistant's, is untouched
// throughout.
func TestAPluginsStateReachesHerWorldHerRulesAndThePerson(t *testing.T) {
	mapPath := filepath.Join(t.TempDir(), "map.json")
	const fixture = `{"provider": "ha",
		"rooms":{"r1":{"name":"bedroom","words":["bedroom"]},"r2":{"name":"study","words":["study"]}},
		"lights":{
			"l2":{"room":"r1","words":["bedroom light"],"entity":"light.test_bedroom"},
			"l3":{"room":"r2","words":["study light"],"entity":"light.test_study","source":"tuya"}
		}
	}`
	if err := os.WriteFile(mapPath, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	rigMap = mapPath
	defer func() { rigMap = "" }()
	r := newRig(t, tasks.Mechanisms{})
	k := r.k
	for _, e := range []string{"light.test_bedroom", "light.test_study"} {
		k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "on"}})
	}
	k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "settle"})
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
		s := k.World.Home.State()
		return s.Lights["l3"].OK, s.Lights["l2"].OK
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
	if w := k.World.Home.B.Weight("plugin"); w([]string{"tuya", "unsigned"}, nil) != 1 {
		t.Fatal("her rules' port plugin(tuya, unsigned) is not 1")
	}
	time.Sleep(100 * time.Millisecond)
	if n, last := notes(); n != 1 || !strings.Contains(last, "is no longer signed in") || !strings.Contains(last, "sign in again") {
		t.Fatalf("the person told %d times: %q", n, last)
	}

	k.PluginHealth("tuya", "link", "well", "")
	k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.test_study", State: "on"}})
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
	// kept while quiet: the newer word of the same plugin replaces the older; another plugin's stays
	k.loop.mu.Lock()
	k.loop.kept = append(k.loop.kept, "Her prana plugin cannot reach its service: …", "Her tuya plugin is no longer signed in: …")
	k.loop.mu.Unlock()
	k.mu.Lock()
	k.presenceSeen, k.presence.Present = true, false
	k.mu.Unlock()
	k.PluginHealth("tuya", "link", "unreachable", "its cloud did not answer")
	k.loop.mu.Lock()
	kept := strings.Join(k.loop.kept, "|")
	k.loop.mu.Unlock()
	if strings.Count(kept, "Her tuya plugin") != 1 || !strings.Contains(kept, "Her tuya plugin cannot reach its service") ||
		!strings.Contains(kept, "Her prana plugin") {
		t.Fatalf("kept: %s", kept)
	}
}
