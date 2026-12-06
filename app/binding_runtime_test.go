package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/tasks"
)

type bindingDevice chan string

func (d bindingDevice) Do(kind, role, op string, _ any) bool {
	d <- kind + ":" + role + ":" + op
	return true
}

func TestOfficeBindingSelectsTheRuntimeCatalogue(t *testing.T) {
	metisc := os.Getenv("METISC")
	if metisc == "" {
		t.Skip("METISC is required for the runtime fixture")
	}
	house, err := filepath.Abs("../catalog")
	if err != nil {
		t.Fatal(err)
	}
	office := os.Getenv("NINA_TEST_OFFICE")
	if office == "" {
		office, err = filepath.Abs("../../nina-narratives/workspaces/office")
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(office, "domains", "composition.yaml")); err != nil {
		t.Skipf("office composition unavailable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(house, "domains", "build")); err != nil {
		t.Skipf("house composition was not built: %v", err)
	}
	for _, trial := range []struct {
		name, role string
	}{
		{"bound office", "office"},
		{"premise-free control", ""},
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
			manifest := "name: office-worker\nkind: knowledge\nbinds:\n  premises: office\n  map: world/office.map.json\n  composition: domains/composition.yaml\n  tasks: {plugins: [communication]}\n"
			if data, err := os.ReadFile(filepath.Join(office, "plugin.yaml")); err == nil {
				manifest = string(data)
			}
			write(filepath.Join(officePlugin, "plugin.yaml"), manifest)
			for _, name := range []string{"domains", "world"} {
				if err := os.Symlink(filepath.Join(office, name), filepath.Join(officePlugin, name)); err != nil {
					t.Fatal(err)
				}
			}
			charter := filepath.Join(dir, "charter.md")
			write(charter, "Offline composition test.")
			dialogue := filepath.Join(dir, "dialogue.yaml")
			write(dialogue, fmt.Sprintf("charter: %q\nkey: %q\n", charter, filepath.Join(dir, "absent-key")))
			c := Config{
				Log: filepath.Join(dir, "nina.db"), Dialogue: dialogue, Role: trial.role, PluginStore: "none",
				Plugins: []Plugin{{Name: "home-assistant", Path: homeProvider}},
			}
			c.Home.Root, c.Home.Metisc, c.Home.Composed = house, metisc, true
			c.Home.Packages = []string{"lights", "scenes"}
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
			device := make(bindingDevice, 4)
			b, err := WithHome(ctx, c, Backends{Device: device, TaskTools: []tasks.Tool{{Name: "ha_via_mcp", Domain: "home-assistant"}}})
			if err != nil {
				t.Fatal(err)
			}
			a, err := New(ctx, c, b)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { stop(); a.L.Close() }()
			tools := make(map[string]bool)
			for _, tool := range a.K.HomeTools() {
				tools[tool.Name] = true
			}
			if trial.role == "" {
				if !tools["home_lights"] || !tools["home_scenes"] {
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
				callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				if o := a.K.Call(callCtx, "home_lights", map[string]any{"intent": "ON", "device": "l2"}); o.Status != "done" {
					t.Fatalf("premise-free light command returned %+v", o)
				}
				select {
				case got := <-device:
					if got != "light:l2:on" {
						t.Fatalf("premise-free provider received %q", got)
					}
				default:
					t.Fatal("premise-free command never reached the provider")
				}
				return
			}
			if a.K.Cfg.Root != officePlugin || a.K.Cognition == nil || tools["home_lights"] || tools["home_scenes"] {
				t.Fatalf("the office is running the wrong catalogue: root=%s, tools=%v", a.K.Cfg.Root, tools)
			}
			if len(a.K.World.Home.M.Lights) != 0 || len(a.b.TaskTools) != 0 || len(a.listed) != 1 || a.listed[0].Name != "office-worker" {
				t.Fatal("the office inherited the house map or provider scope")
			}
			for tool, args := range map[string]map[string]any{
				"home_lights": {"intent": "ON", "device": "bedroom light"},
				"home_scenes": {"intent": "MOOD", "mood": "cozy"},
			} {
				if o := a.K.Call(ctx, tool, args); o.Status != "error" {
					t.Errorf("the office admitted %s: %+v", tool, o)
				}
			}
			if len(device) != 0 {
				t.Fatal("the office sent a command to the home provider")
			}
		})
	}
}
