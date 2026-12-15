package app

import (
	"context"
	"fmt"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

type bindingDevice chan string

func (d bindingDevice) Do(kind, role, op string, _ any) bool {
	d <- kind + ":" + role + ":" + op
	return true
}

// bindingProvider: the house's home provider on the subject model (HOME-MODEL.md §10 step 7, as core's
// subjectrig_test.go mapProvider): the home it found, the bedroom and its light, and the world's orders it carried.
type bindingProvider chan semhome.Order

func (bindingProvider) Discovered(context.Context, bool) []*semhome.Discovered {
	onoff := map[string]map[string]string{"power": {"off": "off", "*": "on"}}
	return []*semhome.Discovered{{Source: "home-assistant", Rooms: []semhome.DRoom{{UID: "r1", Name: "bedroom"}},
		Devices: []semhome.DDevice{{UID: "light.test_bedroom", Name: "bedroom light", Room: "r1", Kind: "light",
			Entity: "light.test_bedroom", Can: []string{"power"}, Read: onoff, Words: []string{"bedroom light"}}}}}
}

func (p bindingProvider) Carry(o semhome.Order) error {
	p <- o
	return nil
}

func TestOfficeBindingSelectsTheRuntimeCatalogue(t *testing.T) {
	metisc := rigenv.Metisc(t)
	house, err := filepath.Abs("../catalog")
	if err != nil {
		t.Fatal(err)
	}
	office := os.Getenv("NINA_TEST_OFFICE")
	if office == "" {
		office, err = filepath.Abs("../../nina-office-worker")
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(office, "domains", "composition.yaml")); err != nil {
		rigenv.Missing(t, fmt.Sprintf("office composition unavailable (NINA_TEST_OFFICE, or ../../nina-office-worker): %v", err))
	}
	manifest, err := os.ReadFile(filepath.Join(office, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(house, "domains", "build")); err != nil {
		rigenv.Missing(t, fmt.Sprintf("house composition was not built: %v", err))
	}
	for _, trial := range []struct {
		name, role, problem, wakeName string
	}{
		{name: "bound office", role: "office"},
		{name: "bound office with wake name", role: "office", wakeName: "Orla"},
		{name: "missing composition", role: "office", problem: "missing"},
		{name: "unreadable composition", role: "office", problem: "unreadable"},
		{name: "unbuildable image", role: "office", problem: "missing"},
		{name: "wrong image certificate", role: "office", problem: "uncertified"},
		{name: "absent image certificate", role: "office", problem: "uncertified"},
		{name: "premise-free control"},
	} {
		t.Run(trial.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(path, contents string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			homeProvider := filepath.Join(dir, "ha")
			write(filepath.Join(homeProvider, "plugin.yaml"), "name: home-assistant\nkind: knowledge\n")
			officePlugin := filepath.Join(dir, "office")
			// office-worker 0.4.x finds its map from the home's providers (binds.map: discover); this fixture has no provider
			// that discovers, so she reads the office's own map until one is (binding.go ownMap: its only world/*.map.json,
			// the SITL's studio), never the house's
			write(filepath.Join(officePlugin, "plugin.yaml"), string(manifest))
			for _, name := range []string{"domains", "world", "principals.yaml", "day.yaml"} {
				if name == "domains" && trial.problem != "" {
					if trial.problem == "uncertified" {
						if trial.name == "wrong image certificate" {
							write(filepath.Join(officePlugin, "domains", "image.golden"), "wrong-hash\n")
						} else if err := os.Mkdir(filepath.Join(officePlugin, "domains"), 0700); err != nil {
							t.Fatal(err)
						}
						for _, leaf := range []string{"composition.yaml", "build"} {
							if err := os.Symlink(filepath.Join(office, "domains", leaf), filepath.Join(officePlugin, "domains", leaf)); err != nil {
								t.Fatal(err)
							}
						}
					} else if trial.problem == "unreadable" {
						write(filepath.Join(officePlugin, "domains", "composition.yaml"), "specialists: [\n")
					} else if trial.name == "unbuildable image" {
						write(filepath.Join(officePlugin, "domains", "composition.yaml"), "name: broken\nspecialists: [absent-member]\n")
					}
					continue
				}
				if err := os.Symlink(filepath.Join(office, name), filepath.Join(officePlugin, name)); err != nil {
					t.Fatal(err)
				}
			}
			charter := filepath.Join(dir, "charter.md")
			write(charter, "Offline composition test.")
			dialogue := filepath.Join(dir, "dialogue.yaml")
			key := filepath.Join(dir, "test-key")
			write(key, "offline-fixture\n")
			write(dialogue, fmt.Sprintf("charter: %q\nkey: %q\ndialog:\n  wake:\n    label: %q\n", charter, key, trial.wakeName))
			c := Config{
				Log: filepath.Join(dir, "nina.db"), Dialogue: dialogue, Role: trial.role, PluginStore: "none",
				Plugins: []Plugin{{Name: "home-assistant", Path: homeProvider}},
			}
			c.Home.Root, c.Home.Metisc, c.Home.Composed = house, metisc, true
			c.Home.ChoiceShadowAddressees = []string{"member"}
			c.Tasks.Enabled, c.Tasks.Provider, c.Tasks.Model, c.Tasks.Key = true, "google", "gemini-3.5-flash", key
			c.Home.Packages = []string{"devices", "scenes"}
			c.Home.Ontology = os.Getenv("NINA_TEST_ONTOLOGY")
			c.Home.Map = filepath.Join(dir, "house.map.json")
			write(c.Home.Map, `{"rooms":{"r1":{"name":"bedroom"}},"lights":{"l2":{"room":"r1","words":["bedroom light"],"entity":"light.test_bedroom"}}}`)
			t.Setenv("METIS_HOME_MAP", c.Home.Map)
			t.Setenv("METIS_HOME_HA", "")
			if trial.role != "" {
				c.Plugins = append(c.Plugins, Plugin{Name: "office-worker", Path: officePlugin})
			}
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			device, provider := make(bindingDevice, 4), make(bindingProvider, 4)
			backends := Backends{Device: device, TaskTools: []tasks.Tool{{Name: "ha_via_mcp", Domain: "home-assistant"}}}
			if trial.role == "" { // the house's provider tells her world its home (the office admits none in this fixture)
				backends.Discovered, backends.Carrier = provider.Discovered, provider
			}
			b, err := WithHome(ctx, c, backends)
			if err != nil {
				t.Fatal(err)
			}
			a, err := New(ctx, c, b)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { stop(); a.L.Close() }()
			if a.D == nil || a.K.Tasks == nil || a.SetupOnly {
				t.Fatal("the voice and task runner must be available")
			}
			if trial.problem != "" {
				if a.K.Home != nil || a.K.World != nil || len(a.K.HomeTools()) != 0 || len(a.b.TaskTools) != 0 {
					t.Fatal("a broken office composition opened a runtime or exposed device tools")
				}
				if o := a.K.Call(ctx, "home_devices", map[string]any{"intent": "ON", "device": "bedroom light"}); o.Status != "refused" || len(device) != 0 || len(provider) != 0 {
					t.Fatalf("a direct call could reach the house: %+v", o)
				}
				voice := voiceTools(a.K, nil, "two", nil).Funcs
				if voice["delegate"] == nil || voice["director"] != nil || voice["attended"] != nil || len(a.K.WorldLines()) == 0 {
					t.Fatal("the degraded startup should delegate without exposing home cards")
				}
				found := false
				for _, entry := range a.Setup.View()["integrations"].([]map[string]any) {
					if entry["id"] == "premises" && strings.Contains(entry["why"].(string), trial.problem) {
						found = true
					}
				}
				if !found {
					t.Fatal("Settings did not explain why the premises are disabled")
				}
				found = false
				if err := a.L.Read(ctx, 0, func(e nlog.Event) error {
					if e.Kind == "premises_unavailable" {
						found = strings.Contains(string(e.Data), trial.problem)
					}
					return nil
				}, "sys"); err != nil || !found {
					t.Fatalf("the startup log did not explain why the premises are disabled: %v", err)
				}
				runCtx, cancel := context.WithTimeout(ctx, 15*time.Millisecond)
				defer cancel()
				a.K.Run(runCtx, time.Millisecond)
				return
			}
			tools := make(map[string]bool)
			for _, tool := range a.K.HomeTools() {
				tools[tool.Name] = true
			}
			if trial.role == "" {
				if !tools["home_devices"] || !tools["home_scenes"] || tools["home_lights"] {
					t.Fatalf("the premise-free fixture lost its device cards: %v", tools)
				}
				if len(a.b.TaskTools) != 1 {
					t.Fatal("the premise-free fixture lost a plugin task tool")
				}
				ev := semhome.Event{At: a.K.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.test_bedroom", State: "off"}}
				if _, err := a.K.World.Apply(ev); err != nil {
					t.Fatal(err)
				}
				go a.K.Run(ctx, 50*time.Millisecond)
				callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				if o := a.K.Call(callCtx, "home_devices", map[string]any{"intent": "ON", "device": "bedroom light"}); o.Status != "done" {
					t.Fatalf("premise-free light command returned %+v", o)
				}
				select { // her member devices acts on what the world was told: the world's order, to the light's provider
				case o := <-provider:
					if o.Entity != "light.test_bedroom" || o.Act != "turn_on" {
						t.Fatalf("premise-free provider was ordered %+v", o)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("premise-free command never reached the provider")
				}
				return
			}
			// office-worker 0.4.x is on top of the home (nina-live 35dbacf): its composition carries the home's cards
			// (devices, scenes: step 7) with its own (music, told); the map is the office's own, never the house's
			if a.K.Cfg.Root != officePlugin || a.K.Cognition == nil || !tools["home_devices"] || tools["home_lights"] || !tools["home_scenes"] || !tools["home_music"] || !tools["home_told"] {
				t.Fatalf("the office is running the wrong catalogue: root=%s, tools=%v", a.K.Cfg.Root, tools)
			}
			lights := a.K.World.Home.M.Lights
			if _, house := lights["l2"]; house || len(lights) != 1 || len(a.b.TaskTools) != 0 || len(a.listed) != 1 || a.listed[0].Name != "office-worker" {
				t.Fatalf("the office inherited the house map or provider scope: lights %v, task tools %d", lights, len(a.b.TaskTools))
			}
			if a.K.Cfg.Map != filepath.Join(officePlugin, "world", "office.map.json") {
				t.Fatalf("the office's map before any discovery is %s, not its own world/office.map.json", a.K.Cfg.Map)
			}
			if len(device) != 0 || len(provider) != 0 {
				t.Fatal("the office sent a command to the home provider")
			}
			// its own files: nobody owns the studio, the manager is taken at their word, an arrival is greeted
			if !tools["home_told"] || a.K.Cfg.Everybody != "member" || a.K.Cfg.Trusted != "owner" || a.K.Cfg.GreetAfter <= 0 {
				t.Fatalf("the office's principals and day were not read: told=%v everybody=%q trusted=%q greet=%v",
					tools["home_told"], a.K.Cfg.Everybody, a.K.Cfg.Trusted, a.K.Cfg.GreetAfter)
			}
			// the told card answers on her beats
			// the studio's player: one that takes every station (no player at all is said so, music.NoPlayer: her rules'
			// answers are what this tests)
			a.K.Music.Backend = officePlayer{}
			runCtx, stopRun := context.WithCancel(ctx)
			defer stopRun()
			go a.K.Run(runCtx, 50*time.Millisecond)
			{ // the house's bedroom light (its map's l2) is not the office's: not reached
				c, cancel := context.WithTimeout(ctx, 5*time.Second)
				if o := a.K.Call(c, "home_devices", map[string]any{"intent": "ON", "device": "bedroom light"}); o.Status == "done" {
					t.Errorf("the office reached the house's bedroom light: %+v", o)
				}
				cancel()
			}
			card := func(name string, args map[string]any) metishome.Outcome { // as the voice asks: the turn's force with it
				c, cancel := context.WithTimeout(dialoguegate.WithForce(ctx, dialoguegate.Request), 5*time.Second)
				defer cancel()
				for _, h := range a.K.HomeToolsFrom(core.FromVoice) {
					if h.Name == name {
						status, text := h.Call(c, args)
						return metishome.Outcome{Status: status, Text: text}
					}
				}
				t.Fatalf("no %s tool for the voice", name)
				return metishome.Outcome{}
			}
			told := func(args map[string]any) metishome.Outcome { return card("home_told", args) }
			// the studio's radio (office-worker 0.3.0: the persona's music member in the office's composition): her
			// music card is the voice's, and its rules answer here (nothing plays yet: stopping it is refused, as at home)
			if o := card("home_music", map[string]any{"intent": "STOP"}); o.Status != "refused" || !strings.Contains(o.Text, "Nothing is on") {
				t.Fatalf("the office's radio: %+v", o)
			}
			if o := card("home_music", map[string]any{"intent": "PLAY", "genre": "jazz", "words": "some jazz"}); o.Status != "done" {
				t.Fatalf("the office's radio, some jazz: %+v", o)
			}
			if o := card("home_music", map[string]any{"intent": "STOP"}); o.Status != "done" {
				t.Fatalf("the office's radio, stopped: %+v", o)
			}
			maria := map[string]any{"intent": "KEEP", "about": "Maria", "relation": "away", "value": "until Friday"}
			gone := map[string]any{"intent": "FORGET", "about": "Maria", "relation": "away"}
			if o := told(maria); o.Status != "done" {
				t.Fatalf("a member's note: %+v", o)
			}
			// the office asks back before any lasting deed, whoever asks (its consent_office): nothing is removed unasked
			if o := told(gone); o.Status != "doubted" {
				t.Fatalf("a member's removal in the office: %+v", o)
			}
			// her rules' question (security: confirm_asked(D,K,rules)), answered by a person in the room: only the
			// administrator's yes counts ("I'm Groot, yes": the statement, then the yes)
			open := func() []string {
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
					if ids := a.K.Asking(); len(ids) > 0 {
						return ids
					}
				}
				return nil
			}
			asked := open()
			if len(asked) != 1 || !strings.HasPrefix(asked[0], "r-") {
				t.Fatalf("the office's consent is not asked as her rules' question: %v", asked)
			}
			yes := func() bool { return a.K.ConfirmFrom(core.ViaRoom, "yes") }
			if !yes() || len(a.K.Asking()) != 1 {
				t.Fatalf("a member's yes released it: %v", a.K.Asking())
			}
			if o := told(map[string]any{"intent": "KEEP", "about": "me", "relation": "part", "value": "administrator"}); o.Status != "done" {
				t.Fatalf("I am the administrator: %+v", o)
			}
			if !yes() || len(a.K.Asking()) != 0 {
				t.Fatalf("the administrator's yes did not release it: %v", a.K.Asking())
			}
			if yes() {
				t.Fatal("one yes released two things")
			}
			// the yes released it, and the world kept it: the note is gone (released by a yes it was kept by nobody:
			// "Forgotten" was said and the note stood, 2026-12-12)
			if o := told(gone); o.Status != "refused" {
				t.Fatalf("the administrator's yes said it was forgotten, and the note stands: %+v", o)
			}
			if o := told(maria); o.Status != "done" {
				t.Fatalf("a member's note again: %+v", o)
			}
			if o := told(gone); o.Status != "doubted" {
				t.Fatalf("the administrator's removal is asked back too: %+v", o)
			}
			if asked := open(); len(asked) != 1 { // its question opened before the owner comes near
				t.Fatalf("the administrator's removal is not asked: %v", asked)
			}
			// the owner's paired phone near her (docs/design/near-phone.md): the owner in the room approves it, unasked.
			// One protocol (the user, 2026-12-12: the office has no consent of its own): the removal is held as every
			// lasting deed in the office, her host asks it, and the owner's presence is the answer (security
			// by_owner_near): released with no question to anybody.
			waiting := len(a.K.Asking())
			if _, err := a.K.World.Apply(semhome.Event{At: a.K.Cfg.Now(), Kind: "near", Value: "-60", Ref: "the owner's phone"}); err != nil {
				t.Fatal(err)
			}
			if o := told(gone); o.Status != "doubted" {
				t.Fatalf("the removal with the owner's phone near is held as any in the office: %+v", o)
			}
			stands := func() bool { // what she was told that stands now: Maria's note, or not
				return slices.ContainsFunc(a.K.ToldLines(), func(l string) bool { return strings.HasPrefix(l, "maria is away") })
			}
			for end := time.Now().Add(5 * time.Second); stands() && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			}
			if stands() {
				t.Fatalf("the removal with the owner's phone near was not released: asking %v, told %v", a.K.Asking(), a.K.ToldLines())
			}
			if o := told(gone); o.Status != "refused" { // "I was told nothing of that kind": it is gone
				t.Fatalf("the note stands after the owner's phone near released its removal: %+v", o)
			}
			if n := len(a.K.Asking()); n != waiting {
				t.Fatalf("the owner's phone near asked somebody all the same: %d questions open, %d before", n, waiting)
			}
			report := voiceTools(a.K, nil, "", nil).Funcs["keep_in_mind"]
			if report == nil {
				t.Fatal("the office lost its commitments card")
			}
			for _, words := range []string{
				"Remind everyone about lunch at noon tomorrow",
				firstOf(trial.wakeName, "Nina") + ", remind everyone about lunch",
				"Please remind the volunteer crew about lunch",
				"Remind me and the organizers about lunch",
			} {
				group := dialoguegate.WithPersonWords(ctx, words)
				out := report(group, map[string]any{"verb": "KEEP", "words": "lunch", "for": "others"})
				if out["status"] != "refused" || len(a.K.Cognition.Kept()) != 0 {
					t.Fatalf("the group request %q entered the personal ledger: %v", words, out)
				}
			}
			if handled, err := a.K.Action("name", "Clara"); !handled || err != nil {
				t.Fatalf("setting her name: handled %t, %v", handled, err)
			}
			name := firstOf(trial.wakeName, "Clara")
			namedGroup := dialoguegate.WithPersonWords(ctx, "Hey "+name+", remind everyone about lunch")
			out := report(namedGroup, map[string]any{"verb": "KEEP", "words": "lunch", "for": "others"})
			if out["status"] != "refused" || !strings.HasPrefix(out["text"].(string), "I can only keep reminders for you.") || len(a.K.Cognition.Kept()) != 0 {
				t.Fatalf("the named group request entered the personal ledger or produced the wrong wording: %v", out)
			}
			personal := dialoguegate.WithPersonWords(ctx, name+", remind me next time to bring my notebook")
			out = report(personal, map[string]any{"verb": "KEEP", "words": "bring my notebook", "for": "me"})
			if out["status"] != "done" || len(a.K.Cognition.Kept()) != 1 {
				t.Fatalf("the personal reminder control did not reach commitments: %v", out)
			}
		})
	}
}

// officePlayer: the studio's player in the office harness, taking every station
type officePlayer struct{}

func (officePlayer) Play(context.Context, string) error    { return nil }
func (officePlayer) Stop(context.Context) error            { return nil }
func (officePlayer) Volume(context.Context, float64) error { return nil }
