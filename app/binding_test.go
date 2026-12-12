package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// Her premises (premises-binding): the config's role picks the plugin that binds her to it; with no role, the only one
// that binds; a plugin turned off binds nothing. CONTROLS: a role nobody binds is an error (she starts premise-free);
// two that bind with no role are an error; a charter leaving its plugin is refused.
func TestHerPremisesFromTheMachinesRole(t *testing.T) {
	dir := t.TempDir()
	mk := func(name, manifest string) Plugin {
		d := filepath.Join(dir, name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte(manifest), 0o644)
		return Plugin{Name: name, Path: d}
	}
	ha := mk("home-assistant", "name: home-assistant\nbinds: {premises: house, role: housekeeper, charter: charter/house.md, tasks: {plugins: [home-assistant, tuya]}}\n")
	off := mk("office-worker", "name: office-worker\nkind: knowledge\nbinds: {premises: office, role: community-organizer, called: communication assistant}\n")
	g := mk("google-services", "name: google-services\n")
	bad := mk("evil", "name: evil\nbinds: {premises: lair, charter: ../../etc/passwd}\n")
	var warned []string
	warn := func(f string, a ...any) { warned = append(warned, f) }

	b, err := activeBinding("house", []Plugin{g, ha, off}, nil, warn)
	if err != nil || b.Plugin != "home-assistant" || !strings.HasSuffix(b.charterPath(), filepath.Join("home-assistant", "charter", "house.md")) || len(b.Tasks.Plugins) != 2 {
		t.Fatalf("house: %+v %v", b, err)
	}
	if b, err := activeBinding("office", []Plugin{g, ha, off}, nil, warn); err != nil || b.Plugin != "office-worker" || b.Called != "communication assistant" || b.charterPath() != "" {
		t.Fatalf("office: %+v %v", b, err)
	}
	if b, err := activeBinding("", []Plugin{g, ha}, nil, warn); err != nil || b.Plugin != "home-assistant" {
		t.Fatalf("no role, one binds: %+v %v", b, err)
	}
	if b, err := activeBinding("", []Plugin{g}, nil, warn); err != nil || b != nil {
		t.Fatalf("none binds: premise-free: %+v %v", b, err)
	}
	if b, err := activeBinding("house", []Plugin{g, ha}, map[string]bool{"home-assistant": true}, warn); err == nil || b != nil {
		t.Errorf("CONTROL: its plugin off: %+v %v", b, err)
	}
	if _, err := activeBinding("", []Plugin{ha, off}, nil, warn); err == nil || !strings.Contains(err.Error(), "say which") {
		t.Errorf("CONTROL: two bind, no role: %v", err)
	}
	if b, _ := activeBinding("lair", []Plugin{bad}, nil, warn); b != nil || len(warned) == 0 {
		t.Errorf("CONTROL: a charter leaving its plugin: %+v %v", b, warned)
	}
}

// An installed plugin its premises do not admit is named, so her log says why it is not started (pero, 2026-12-08:
// the office's tuya plugin vanished without a line once office-worker bound her there).
func TestBindingRefusedNamesUnadmittedPlugins(t *testing.T) {
	b := &binding{Plugin: "office-worker", Binds: Binds{Premises: "office", Composition: "domains/composition.yaml"}}
	b.Tasks.Plugins = []string{"google-services", "communication", "host"}
	listed := []Plugin{{Name: "office-worker"}, {Name: "google-services"}, {Name: "tuya"}, {Name: "host"}, {Name: "communication"}}
	if got := b.refused(listed); !slices.Equal(got, []string{"tuya"}) {
		t.Fatalf("refused = %v, want [tuya]", got)
	}
	if got := len(b.runtimePlugins(listed)); got != 4 {
		t.Fatalf("runtimePlugins kept %d, want 4", got)
	}
	var free *binding // premise-free: everything admitted, nothing refused
	if got := free.refused(listed); len(got) != 0 {
		t.Fatalf("premise-free refused = %v, want none", got)
	}
}

// A tool its premises refuse (binds: tasks: refuse) never reaches her, though its plugin is admitted (the office: tuya's
// readings are hers, its tuya_control, a light's or a switch's deed, is not): not among the deployment's tools, not
// among a linked plugin's or a raw MCP server's, not in a task's catalog from her plugins' processes and modules; her
// start says so once, naming the plugin that declares it. CONTROLS: the plugin's other tools stay; premise-free, or
// premises that refuse nothing, nothing is refused.
func TestBindingRefusesNamedToolsOfAdmittedPlugins(t *testing.T) {
	dir := t.TempDir()
	office := filepath.Join(dir, "office-worker")
	os.MkdirAll(office, 0o755)
	os.WriteFile(filepath.Join(office, "plugin.yaml"), []byte("name: office-worker\nbinds: {premises: office, composition: domains/composition.yaml, tasks: {plugins: [google-services, tuya], refuse: [tuya_control]}}\n"), 0o644)
	tuya := filepath.Join(dir, "tuya")
	os.MkdirAll(tuya, 0o755)
	os.WriteFile(filepath.Join(tuya, "plugin.yaml"), []byte(`name: tuya
module:
  wasm: nina-tuya.wasm
  mcp: true
  tools:
    - {name: tuya_devices, description: read only, input_schema: {type: object}}
    - {name: tuya_control, description: turns a light on or off, input_schema: {type: object}}
`), 0o644)
	listed := []Plugin{{Name: "office-worker", Path: office}, {Name: "tuya", Path: tuya}, {Name: "google-services"}}
	b, err := activeBinding("office", listed, nil, t.Logf)
	if err != nil || !slices.Equal(b.Tasks.Refuse, []string{"tuya_control"}) {
		t.Fatalf("binds: %+v %v", b, err)
	}
	if got := b.refused(listed); len(got) != 0 {
		t.Fatalf("tuya is admitted (its sensors): refused %v", got)
	}
	names := func(ts []tasks.Tool) (out []string) {
		for _, t := range ts {
			out = append(out, t.Name)
		}
		return out
	}
	deployment := []tasks.Tool{{Name: "tuya_devices", Domain: "tuya"}, {Name: "tuya_control", Domain: "tuya"}, {Name: "ha_find", Domain: "home-assistant"}, {Name: "agenda_read", Domain: "google-services"}}
	kept := slices.DeleteFunc(slices.Clone(deployment), func(t tasks.Tool) bool { return !b.admitsTool(t) })
	if got := names(kept); !slices.Equal(got, []string{"tuya_devices", "agenda_read"}) {
		t.Errorf("the deployment's tools here: %v", got)
	}
	served := []tasks.Tool{{Name: "tuya_devices", Domain: "home"}, {Name: "tuya_control", Domain: "home"}} // a module's, through the MCP she serves for it
	if got := names(b.admitted(served)); !slices.Equal(got, []string{"tuya_devices"}) {
		t.Errorf("a module's tools here: %v", got)
	}
	p := &procs{sups: map[string]*plugSup{}}
	for _, name := range []string{"tuya", "communication"} {
		s := &plugSup{name: name, state: "ready", gen: 1, toolsGen: 1}
		s.pp.Store(p)
		p.sups[name] = s
	}
	p.sups["tuya"].tools = served
	p.sups["communication"].tools = []tasks.Tool{{Name: "send_message"}}
	if got := names(b.taskCatalog(p)); !slices.Equal(got, []string{"tuya_devices"}) {
		t.Errorf("a task's catalog here (communication not admitted, tuya_control refused): %v", got)
	}
	lines := b.refusedTools(b.runtimePlugins(listed))
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "tool tuya_control (plugin tuya): not given to her: the premises office (office-worker) refuse it") {
		t.Errorf("her start's line: %q", lines)
	}
	var free *binding // CONTROL: premise-free, every tool hers
	if got := names(free.admitted(served)); len(got) != 2 || !free.admitsTool(deployment[1]) || len(free.refusedTools(listed)) != 0 {
		t.Errorf("premise-free: %v", got)
	}
	house := &binding{Plugin: "home-assistant", Binds: Binds{Premises: "house"}} // CONTROL: premises that refuse nothing
	if got := names(house.taskCatalog(p)); len(got) != 3 || len(house.refusedTools(listed)) != 0 {
		t.Errorf("a house that refuses nothing: %v", got)
	}
}

// Premises whose composition sits on top of the home (it includes the home's interface) admit the home's providers
// though their tasks.plugins does not list them, and ask for a discovered map (the maintainer, 2026-12-09: Office
// Worker on top of Home; sensing and devices stay the home's skills). CONTROL: premises with a composition of their
// own alone admit only what they list, and a plugin that is no home provider is not admitted by either.
func TestPremisesOnTopOfTheHomeAdmitItsProviders(t *testing.T) {
	tmp := t.TempDir()
	plug := func(name, manifest string, files map[string]string) Plugin {
		dir := filepath.Join(tmp, name)
		os.MkdirAll(filepath.Join(dir, "domains"), 0o755)
		os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
		os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644)
		for f, body := range files {
			os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644)
		}
		return Plugin{Name: name, Path: dir}
	}
	thermo := plug("thermo", "name: thermo\nmodule: {wasm: thermo.wasm, home: true}\n", map[string]string{"bin/thermo.wasm": "x"})
	other := plug("other", "name: other\nmodule: {wasm: other.wasm}\n", map[string]string{"bin/other.wasm": "x"})
	binds := "binds: {premises: office, composition: domains/composition.yaml, map: discover, tasks: {plugins: [mail]}}\n"
	onHome := plug("studio", "name: studio\n"+binds, map[string]string{"domains/composition.yaml": "name: office\ninterfaces: [iface/home.llp, interfaces/members/x.llp]\n"})
	b, err := activeBinding("", []Plugin{thermo, other, onHome}, nil, t.Logf)
	if err != nil || b == nil {
		t.Fatal(err)
	}
	if !b.onHome || !b.allowsPlugin("thermo") || !b.allowsPlugin("mail") || b.allowsPlugin("other") {
		t.Errorf("on the home: onHome %v, thermo %v, mail %v, other %v", b.onHome, b.allowsPlugin("thermo"), b.allowsPlugin("mail"), b.allowsPlugin("other"))
	}
	alone := plug("studio2", "name: studio2\n"+binds, map[string]string{"domains/composition.yaml": "name: office\ninterfaces: [interfaces/members/x.llp]\n"})
	a, err := activeBinding("", []Plugin{thermo, other, alone}, nil, t.Logf)
	if err != nil || a == nil {
		t.Fatal(err)
	}
	if a.onHome || a.allowsPlugin("thermo") || !a.allowsPlugin("mail") {
		t.Errorf("CONTROL: a composition of its own alone: onHome %v, thermo %v, mail %v", a.onHome, a.allowsPlugin("thermo"), a.allowsPlugin("mail"))
	}
}

// A persona plugin (kind: persona) is admitted by any premises, though not among its tasks' plugins: it is who she is
// to the people there, and brings no tool (pero, 2026-12-10: the office turned Juliette and Teodor away). CONTROL:
// a plugin of another kind not named there is still turned away.
func TestPremisesAdmitPersonaPlugins(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		d := filepath.Join(dir, name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte(body), 0o644)
		return d
	}
	listed := []Plugin{
		{Name: "office", Path: write("office", "name: office\nkind: knowledge\nbinds:\n  premises: office\n  role: clerk\n  composition: domains/composition.yaml\n  tasks: {plugins: [mail]}\n")},
		{Name: "persona-juliette", Path: write("persona-juliette", "name: persona-juliette\nkind: persona\n")},
		{Name: "mail", Path: write("mail", "name: mail\nkind: endpoints\n")},
		{Name: "other", Path: write("other", "name: other\nkind: endpoints\n")},
	}
	b, err := activeBinding("", listed, nil, func(string, ...any) {}) // the only one that binds
	if err != nil || b == nil {
		t.Fatalf("the binding: %+v %v", b, err)
	}
	if !b.allowsPlugin("persona-juliette") || !b.allowsPlugin("mail") {
		t.Errorf("a persona %v, mail %v", b.allowsPlugin("persona-juliette"), b.allowsPlugin("mail"))
	}
	if got := b.refused(listed); !slices.Equal(got, []string{"other"}) {
		t.Errorf("CONTROL: refused = %v, want [other]", got)
	}
}

// A premises on top of the home reads its own map until her home's providers discover one (the maintainer,
// 2026-12-13): the one its binds: names, else its only world/*.map.json; with none, or several and none named, no
// map (an empty one), never the house's catalog map.
func TestAPremisesReadsItsOwnMapUntilOneIsDiscovered(t *testing.T) {
	for _, trial := range []struct {
		name, fallback string
		maps           []string
		want           string // the plugin's file, or "" the empty map
	}{
		{name: "its only map", maps: []string{"office.map.json"}, want: "world/office.map.json"},
		{name: "the one it names", fallback: "world/b.map.json", maps: []string{"a.map.json", "b.map.json"}, want: "world/b.map.json"},
		{name: "none", want: ""},
		{name: "several, none named", maps: []string{"a.map.json", "b.map.json"}, want: ""},
	} {
		t.Run(trial.name, func(t *testing.T) {
			dir, house := t.TempDir(), t.TempDir()
			for _, m := range trial.maps {
				if err := os.MkdirAll(filepath.Join(dir, "world"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "world", m), []byte(`{"rooms":{"r1":{"name":"studio"}}}`), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var c Config
			c.Log = filepath.Join(t.TempDir(), "nina.db")
			c.Home.Root = house
			b := &binding{Dir: dir}
			b.Premises, b.Map, b.FallbackMap = "office", "discover", trial.fallback
			fallback, err := b.ownMap(&c)
			if err != nil {
				t.Fatal(err)
			}
			c.Home.Fallback, c.Home.Discover = fallback, true
			got := MapPath(c)
			if trial.want != "" {
				if got != filepath.Join(dir, filepath.FromSlash(trial.want)) {
					t.Fatalf("her map before any discovery is %s, not the premises' %s", got, trial.want)
				}
				return
			}
			if strings.HasPrefix(got, house) || strings.HasPrefix(got, dir) {
				t.Fatalf("with no map of its own she reads %s", got)
			}
			if b, err := os.ReadFile(got); err != nil || strings.TrimSpace(string(b)) != "{}" {
				t.Fatalf("with no map of its own she reads %s: %q %v", got, b, err)
			}
		})
	}
	t.Run("a named map that leaves the plugin", func(t *testing.T) {
		b := &binding{Dir: t.TempDir()}
		b.Premises, b.Map, b.FallbackMap = "office", "discover", "../house/world/home.map.json"
		if _, err := b.ownMap(&Config{}); err == nil {
			t.Fatal("a fallback_map outside the plugin was taken")
		}
	})
}
