package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-live/market"
	"github.com/nina-ai-dev/nina-live/mcp"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/setup"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// A plugin's own settings (the user, 2026-11-29: "plugins ... should have their own card in the settings ... the
// configuration for Home Assistant endpoint"). Its plugin.yaml declares the fields:
//
//	config:
//	  - {key: url,   label: "Home Assistant's address", kind: url, default: "http://homeassistant.local:8123"}
//	  - {key: token, label: "A long-lived access token", kind: secret}
//
// Her Settings shows a card per plugin with fields; what the person sets is kept in the machine's own files, never
// in a committed config or her log: ~/.config/nina/plugins/<name>/config.yaml for the plain values and one file per
// secret beside it, all mode 600 (the directory 700). Her screens see a secret only as set or not. The plugin gets
// the values in its Env.Config at her start (a deployment's own nina.yaml config for it stays under them).
//
// A setting configures where a plugin's backend reaches (an address, a token), never a way to the devices around
// her rules: physical actuation stays accountable through the LLP rules (the user, 2026-11-29).

// ConfigField is one setting a plugin declares.
type ConfigField struct {
	Key      string `yaml:"key" json:"key"`
	Label    string `yaml:"label" json:"label"`
	Kind     string `yaml:"kind" json:"kind"` // url | text | secret | switch (its value "on" or "off": her settings' checkbox)
	Help     string `yaml:"help" json:"help,omitempty"`
	Default  string `yaml:"default" json:"default,omitempty"`
	Required bool   `yaml:"required" json:"required,omitempty"`
}

var configKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// configKinds: the kinds of setting her settings' card draws (nina-kiosk nina-cards.js); switchValues: what a switch
// may hold (none: its default)
var (
	configKinds  = map[string]bool{"url": true, "text": true, "secret": true, "switch": true}
	switchValues = map[string]bool{"": true, "on": true, "off": true}
	kindValues   = map[string]map[string]bool{"switch": switchValues}
)

// configFields reads a plugin's declared settings from its plugin.yaml (none: no card); a field with a bad key or
// kind is left out.
func configFields(dir string) []ConfigField {
	var m struct {
		Config []ConfigField `yaml:"config"`
	}
	if market.Manifest(dir, &m) != nil {
		return nil
	}
	var out []ConfigField
	for _, f := range m.Config {
		if !configKey.MatchString(f.Key) || !configKinds[f.Kind] {
			continue
		}
		if f.Label == "" {
			f.Label = f.Key
		}
		out = append(out, f)
	}
	return out
}

// pluginConfigDir is where a plugin's settings are kept on this machine.
// pluginConfigDir is a plugin's settings folder: ~/.config/nina/plugins/<name>, or under $NINA_PLUGIN_CONFIG (a SITL's
// own: its settings saves never reach the machine's real ones)
func pluginConfigDir(name string) string {
	if d := os.Getenv("NINA_PLUGIN_CONFIG"); d != "" {
		return filepath.Join(d, name)
	}
	return expand("~/.config/nina/plugins/" + name)
}

var pluginName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// PluginConfig is the settings the person gave a plugin on this machine (secrets included): for a deployment's
// binary that makes the plugin's backend itself (nina-ha-integration's Home Assistant: its address and token,
// falling back to nina.yaml's hass:). Empty when none were given.
func PluginConfig(name string) map[string]string {
	out := map[string]string{}
	if !pluginName.MatchString(name) {
		return out
	}
	dir := pluginConfigDir(name)
	if b, err := os.ReadFile(filepath.Join(dir, "config.yaml")); err == nil {
		var m map[string]string
		if yaml.Unmarshal(b, &m) == nil {
			for k, v := range m {
				if configKey.MatchString(k) {
					out[k] = v
				}
			}
		}
	}
	if es, err := os.ReadDir(dir); err == nil {
		for _, e := range es {
			if n := e.Name(); configKey.MatchString(n) && !e.IsDir() {
				if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
					out[n] = strings.TrimSpace(string(b))
				}
			}
		}
	}
	return out
}

// savePluginConfig keeps what the person set for a plugin: only its declared keys; a url must be http(s); a secret
// left empty keeps the one there ("-" clears it), unless a url changes: then every secret not set anew is cleared.
// Plain values in config.yaml, each secret in its own file.
func savePluginConfig(name string, fields []ConfigField, values map[string]string) error {
	if !pluginName.MatchString(name) {
		return fmt.Errorf("no plugin %q", name)
	}
	known := map[string]ConfigField{}
	for _, f := range fields {
		known[f.Key] = f
	}
	for k := range values {
		if _, ok := known[k]; !ok {
			return fmt.Errorf("%s has no setting %q", name, k)
		}
	}
	dir := pluginConfigDir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	plain := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(dir, "config.yaml")); err == nil {
		yaml.Unmarshal(b, &plain)
	}
	// a new address needs its secrets again: a changed url clears the plugin's stored secrets unless this same save
	// sets them (her panel takes actions from the LAN: a token must never be sent on to an address someone else put
	// there; nina-lead's review, 2026-11-29)
	moved := false
	for k, v := range values {
		if f := known[k]; f.Kind == "url" && strings.TrimRight(strings.TrimSpace(v), "/") != plain[k] {
			moved = true
		}
	}
	if moved {
		for _, f := range fields {
			if v := strings.TrimSpace(values[f.Key]); f.Kind == "secret" && (v == "" || v == "-") {
				if err := os.Remove(filepath.Join(dir, f.Key)); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
		}
	}
	for k, v := range values {
		f, v := known[k], strings.TrimSpace(v)
		if only := kindValues[f.Kind]; only != nil && !only[v] { // a switch: on or off
			return fmt.Errorf("%s: on or off", f.Label)
		}
		switch f.Kind {
		case "secret":
			p := filepath.Join(dir, k)
			switch v {
			case "":
				continue // kept
			case "-":
				if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
					return err
				}
			default:
				if strings.ContainsAny(v, "\n\r") {
					return fmt.Errorf("%s: one line", f.Label)
				}
				if err := os.WriteFile(p, []byte(v+"\n"), 0o600); err != nil {
					return err
				}
				os.Chmod(p, 0o600)
			}
		case "url":
			if v != "" {
				u, err := url.Parse(v)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					return fmt.Errorf("%s: an http or https address", f.Label)
				}
				v = strings.TrimRight(v, "/")
			}
			fallthrough
		default:
			if v == "" {
				delete(plain, k)
			} else {
				plain[k] = v
			}
		}
	}
	for k, f := range known { // a required one: given now or before
		if f.Required && f.Kind != "secret" && plain[k] == "" && f.Default == "" {
			return fmt.Errorf("%s is needed", f.Label)
		}
	}
	b, err := yaml.Marshal(plain)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

// withPluginConfig puts each plugin's saved settings into its config (over the deployment's nina.yaml config for it),
// and returns the settings cards: each plugin that declares fields.
func withPluginConfig(list []Plugin) ([]Plugin, []pluginSettings) {
	out := make([]Plugin, len(list))
	var cards []pluginSettings
	for i, p := range list {
		out[i] = p
		if p.Path == "" {
			continue
		}
		fields := configFields(expand(p.Path))
		if len(fields) == 0 {
			continue
		}
		saved := PluginConfig(p.Name)
		if len(saved) > 0 {
			c := map[string]any{}
			for k, v := range p.Config {
				c[k] = v
			}
			for _, f := range fields {
				if v, ok := saved[f.Key]; ok {
					c[f.Key] = v
				}
			}
			out[i].Config = c
		}
		cards = append(cards, pluginSettings{Name: p.Name, Fields: fields, Dir: expand(p.Path), Test: hasTest(expand(p.Path))})
	}
	return out, cards
}

// youTubeKeyFile is the file her setup keeps YouTube's key in (nina.yaml's youtube: key:, else her config folder's).
func youTubeKeyFile(c Config) string { return firstOf(c.YouTube.Key, "~/.config/nina/youtube.key") }

// setupKeys: the keys her own setup makes and keeps in her files that are a plugin's setting: plugin → its setting →
// the key's file. Her Google setup makes YouTube's key (setup/google: youtube.key), and the videos are the
// google-services plugin's, which takes the key itself as its setting youtube_key.
func setupKeys(c Config) map[string]map[string]string {
	return map[string]map[string]string{"google-services": {"youtube_key": youTubeKeyFile(c)}}
}

// withSetupKeys gives a plugin the key her setup made where its own setting for it is not set: the key itself, read
// from the setup's file at each start of the plugin (never the file's path: a module reads no file of hers). A key
// the person typed on its card, or the deployment's own config for it, stays the one used. Only for a setting the
// plugin declares as a secret, and never for a plugin linked into this binary (its old config named the file).
//
// Until 2026-12-12 nothing did this for a plugin that is a process or a module: the setup said "YouTube's key: ok"
// and the plugin, reading only its own settings and its data folder, said "no YouTube key": no videos on any
// machine set up by her setup alone (seen on the Fire; Pascal had the same key typed on the card by hand).
func withSetupKeys(c Config, list []Plugin, cards []pluginSettings) ([]Plugin, []pluginSettings) {
	keys := setupKeys(c)
	for ci := range cards {
		files := keys[cards[ci].Name]
		if _, linked := registry.Lookup(cards[ci].Name); len(files) == 0 || linked {
			continue
		}
		for _, f := range cards[ci].Fields {
			file := files[f.Key]
			if f.Kind != "secret" || file == "" {
				continue
			}
			if cards[ci].Setup == nil {
				cards[ci].Setup = map[string]string{}
			}
			cards[ci].Setup[f.Key] = file
			for i := range list {
				if list[i].Name != cards[ci].Name {
					continue
				}
				if own, _ := list[i].Config[f.Key].(string); strings.TrimSpace(own) != "" {
					continue
				}
				if key := setup.ReadKey(file); key != "" {
					conf := map[string]any{} // its own map: the deployment's config for it is not written into
					for k, v := range list[i].Config {
						conf[k] = v
					}
					conf[f.Key] = key
					list[i].Config = conf
				}
			}
		}
	}
	return list, cards
}

// hasTest: its plugin.yaml names a test (test: plugin_test).
func hasTest(dir string) bool {
	var m struct {
		Test string `yaml:"test"`
	}
	return market.Manifest(dir, &m) == nil && m.Test != ""
}

// pluginSettings is a plugin's settings card.
type pluginSettings struct {
	Name   string
	Fields []ConfigField
	Dir    string
	Test   bool // its plugin.yaml names a test (her Settings' Test button)
	// Setup: its secrets that her own setup makes too (withSetupKeys): setting → the setup's file, used while the
	// plugin's own is not set
	Setup map[string]string
}

// settingsView: the cards as her screens show them; a secret only as set or not, never its value (from: "setup" when
// the one in use is her setup's, the plugin's own not set).
func settingsView(cards []pluginSettings) []map[string]any {
	out := []map[string]any{}
	for _, c := range cards {
		saved := PluginConfig(c.Name)
		var fs []map[string]any
		for _, f := range c.Fields {
			v := map[string]any{"key": f.Key, "label": f.Label, "kind": f.Kind, "help": f.Help, "default": f.Default, "required": f.Required}
			if f.Kind == "secret" {
				v["set"] = saved[f.Key] != ""
				if saved[f.Key] == "" && c.Setup[f.Key] != "" && setup.ReadKey(c.Setup[f.Key]) != "" {
					v["set"], v["from"] = true, "setup" // the one her setup made is in use: not "not set"
				}
			} else {
				v["value"] = saved[f.Key]
			}
			fs = append(fs, v)
		}
		out = append(out, map[string]any{"name": c.Name, "fields": fs, "test": c.Test})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	return out
}

// configAction is the plugin_config action: {"plugin": name, "values": {key: value}} for a plugin with a card.
func configAction(cards []pluginSettings, arg string) (string, error) {
	var a struct {
		Plugin string            `json:"plugin"`
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal([]byte(arg), &a); err != nil {
		return "", fmt.Errorf("plugin_config: {\"plugin\": name, \"values\": {…}}")
	}
	for _, c := range cards {
		if c.Name == a.Plugin {
			if err := savePluginConfig(c.Name, c.Fields, a.Values); err != nil {
				return "", err
			}
			return a.Plugin + "'s settings kept", nil
		}
	}
	return "", fmt.Errorf("%s has no settings here", a.Plugin)
}

// testProcess: a plugin process's own check (its MCP tool nina_plugin_test {config}: its words), with its settings as
// saved now (the person may have just saved them; the process runs with those it was started with).
func testProcess(ctx context.Context, name, url string, list []Plugin) (string, error) {
	conf := savedConfig(name, list)
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cl, err := mcp.Dial(cctx, mcp.Server{Name: name, URL: url, Bare: true})
	if err != nil {
		return "", fmt.Errorf("%s: %v", name, err)
	}
	text, isErr, err := cl.Call(cctx, registry.TestTool, map[string]any{"config": conf})
	if err == nil && isErr {
		err = fmt.Errorf("%s", text)
	}
	return text, err
}

// savedConfig is a plugin's settings as her config lists them, then as saved now (her Settings' card).
func savedConfig(name string, list []Plugin) map[string]any {
	conf := map[string]any{}
	for _, l := range list {
		if l.Name == name {
			for k, v := range l.Config {
				conf[k] = v
			}
		}
	}
	for k, v := range PluginConfig(name) {
		conf[k] = v
	}
	return conf
}

// testModule runs a module plugin's own check, its nina_plugin_test, while the module is not running: an installed
// home module waits for her next start, and its Test answered "has no test in this Nina" (Pascal, 2026-12-18:
// home-assistant on the release check). Its module is loaded from its copy (root) for the check alone, with a data
// folder of its own that is thrown away after (the Test changes nothing), and closed. ok false: not a module, or one
// without nina_plugin_test among its tools: no test of its own.
func testModule(ctx context.Context, name, root string, conf map[string]any) (said string, ok bool, err error) {
	if root == "" {
		return "", false, nil
	}
	proc, bin, isModule, err := pluginProcess(root)
	if err != nil || !isModule || proc.Wasm == "" ||
		!slices.ContainsFunc(proc.Tools, func(t wasmplug.Tool) bool { return t.Name == registry.TestTool }) {
		return "", false, nil
	}
	wasm, err := os.ReadFile(bin)
	if err != nil {
		return "", true, err
	}
	data, err := os.MkdirTemp("", "nina-test-"+name+"-")
	if err != nil {
		return "", true, err
	}
	defer os.RemoveAll(data)
	cfg, _ := json.Marshal(conf) // her Test's own bound holds (plugin_test: 30 s)
	m, err := wasmplug.Load(ctx, wasm, wasmplug.Config{Name: name, Data: data, Tools: proc.Tools,
		Env: map[string]string{"NINA_PLUGIN_NAME": name, "NINA_PLUGIN_CONFIG": string(cfg)}})
	if err != nil {
		return "", true, fmt.Errorf("%s: %v", name, err)
	}
	defer m.Close(context.Background())
	args, _ := json.Marshal(map[string]any{"config": conf})
	b, err := m.Tool(ctx, []byte(registry.TestTool), args)
	if err != nil {
		return "", true, err // its own words (a Failure's reason)
	}
	return string(b), true, nil
}

// testPlugin runs a plugin's own check (registry.Tester) with its settings as saved now (read again, since the person
// may have just saved them), whether or not it is active yet: a plugin installed but not restarted can be tested.
func testPlugin(ctx context.Context, c Config, list []Plugin, name string) (string, error) {
	p, ok := registry.Lookup(name)
	if !ok {
		return "", fmt.Errorf("%s has no test in this Nina", name)
	}
	t, ok := p.(registry.Tester)
	if !ok {
		return "", fmt.Errorf("%s has no test", name)
	}
	env := registry.Env{Name: name, Expand: expand, Logf: func(string, ...any) {}, Config: map[string]any{}}
	for _, l := range list {
		if l.Name == name {
			env.Dir = expand(l.Path)
			for k, v := range l.Config {
				env.Config[k] = v
			}
		}
	}
	for k, v := range PluginConfig(name) { // as saved now
		env.Config[k] = v
	}
	pluginEnv(&env, c)
	return t.Test(ctx, env)
}
