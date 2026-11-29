package app

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/market"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// Plugin is one plugin of the deployment (docs/design/plugins.md): its registry name and its checkout, where
// plugin.yaml is. Until nina-lead's registry, nina.yaml lists them (plugins: [{name, path}]).
type Plugin struct {
	Name   string         `yaml:"name"`
	Path   string         `yaml:"path"`
	Config map[string]any `yaml:"config"` // its own settings, given to its Go part (plugin.Env.Config)
}

// plugin is a plugin as her screens use it (docs/design/plugin-cards.md): where its web part is served and
// its cards.json (its pages, its Home cards, its tools' pages).
type plugin struct {
	Name  string          `json:"name"`
	Title string          `json:"title,omitempty"`
	Web   string          `json:"web"`   // the URL its web/ is served at: /plugins/<name>/
	Cards json.RawMessage `json:"cards"` // its cards.json as written
	dir   string          // its web/ on disk
}

// loadPlugins reads each plugin's plugin.yaml (its name must be the one listed) and, where it names a web part
// (web: web/cards.json), that cards.json. A plugin without a web part brings no cards; one that cannot be read
// is reported and left out, the rest load.
func loadPlugins(list []Plugin, warn func(string, ...any)) []plugin {
	var out []plugin
	for _, p := range list {
		if p.Path == "" {
			continue // linked into the binary, no checkout listed: its Go part only, no cards
		}
		root := expand(p.Path)
		b, err := os.ReadFile(filepath.Join(root, "plugin.yaml"))
		if err != nil {
			warn("plugins: %s: %v", p.Name, err)
			continue
		}
		var m struct {
			Name string `yaml:"name"`
			Line string `yaml:"line"`
			Web  string `yaml:"web"`
		}
		if err := yaml.Unmarshal(b, &m); err != nil {
			warn("plugins: %s: plugin.yaml: %v", p.Name, err)
			continue
		}
		if m.Name != p.Name {
			warn("plugins: %s: its plugin.yaml names %q", p.Name, m.Name)
			continue
		}
		if m.Web == "" {
			continue // no cards of its own
		}
		cardsPath := filepath.Join(root, filepath.FromSlash(m.Web))
		cb, err := os.ReadFile(cardsPath)
		if err != nil || !json.Valid(cb) {
			warn("plugins: %s: %s: not read (%v) or not JSON", p.Name, m.Web, err)
			continue
		}
		var c struct {
			Title string `json:"title"`
		}
		json.Unmarshal(cb, &c)
		out = append(out, plugin{Name: p.Name, Title: c.Title, Web: "/plugins/" + p.Name + "/", Cards: cb, dir: filepath.Dir(cardsPath)})
	}
	return out
}

// servePlugins adds each plugin's web part to the web panel's static folders (her panel serves it at
// /plugins/<name>/). plugins is the dialogue config's plugins block (the web plugin's under "web").
func servePlugins(blocks map[string]yaml.Node, ps []plugin) error {
	if len(ps) == 0 {
		return nil
	}
	node, ok := blocks["web"]
	if !ok {
		return fmt.Errorf("plugins: the dialogue config has no web panel to serve their cards")
	}
	var web map[string]any
	if err := node.Decode(&web); err != nil {
		return fmt.Errorf("plugins: the web panel's config: %w", err)
	}
	if web == nil {
		web = map[string]any{}
	}
	static, _ := web["static"].(map[string]any)
	if static == nil {
		static = map[string]any{}
	}
	for _, p := range ps {
		static[p.Web] = p.dir
	}
	web["static"] = static
	var out yaml.Node
	if err := out.Encode(web); err != nil {
		return err
	}
	blocks["web"] = out
	return nil
}

// pluginsView: the plugins as her screens see them (the settings event's plugins).
func pluginsView(ps []plugin) []map[string]any {
	out := make([]map[string]any, 0, len(ps))
	for _, p := range ps {
		var cards any
		json.Unmarshal(p.Cards, &cards)
		out = append(out, map[string]any{"name": p.Name, "title": p.Title, "web": p.Web, "cards": cards})
	}
	return out
}

func pluginNames(ps []plugin) string {
	var n []string
	for _, p := range ps {
		n = append(n, p.Name)
	}
	return strings.Join(n, ", ")
}

// withInstalled is the deployment's plugins and, after them, the ones installed from marketplaces (nina-plugin:
// market/), a name the deployment lists already staying the deployment's.
func withInstalled(list []Plugin, store string, warn func(string, ...any)) []Plugin {
	if store == "none" {
		return list
	}
	st := market.Default()
	if store != "" {
		st.Root = expand(store)
	}
	in, err := st.Installed()
	if err != nil {
		warn("plugins: the installed ones (%s): %v", st.Root, err)
		return list
	}
	have := map[string]bool{}
	for _, p := range list {
		have[p.Name] = true
	}
	out := append([]Plugin(nil), list...)
	var names []string
	for n := range in {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !have[n] {
			out = append(out, Plugin{Name: n, Path: in[n].Path})
		}
	}
	return out
}

// activePlugins are the deployment's plugins (and the installed ones) whose Go part the binary registered
// (plugin.Register: nina-ha-integration's cmd/nina, the tablet's mobile/): the registry's (docs/design/registry.md).
// Each is given her log: its choices kept there (Last), its own events (Log).
func activePlugins(list []Plugin, L *nlog.Log, warn func(string, ...any)) []registry.Active {
	var ls []registry.Listed
	for _, p := range list {
		ls = append(ls, registry.Listed{Name: p.Name, Dir: expand(p.Path), Config: p.Config})
	}
	act := registry.Activate(ls, expand, warn)
	for i := range act {
		if L != nil {
			act[i].Env.Last = func(stream, kind string) map[string]any { return lastOf(L, stream, kind) }
			act[i].Env.Log = func(stream, kind, key string, data map[string]any) { L.Append(now(), stream, kind, key, "", data, 1) }
		}
	}
	return act
}

// lastOf is the newest event of a kind in her log (its data; nil: none).
func lastOf(L *nlog.Log, stream, kind string) map[string]any {
	var last map[string]any
	L.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == kind {
			var d map[string]any
			if json.Unmarshal(e.Data, &d) == nil {
				last = d
			}
		}
		return nil
	}, stream)
	return last
}

// wirePlugins: the active plugins' backends over the deployment's (a part a plugin brings is the plugin's: Google's
// agenda over Home Assistant's, as her direct services were), and their tools added; w is what they brought (their
// lists and lines go to Direct, their agenda's handles to the agenda host).
func wirePlugins(ctx context.Context, b Backends, active []registry.Active, warn func(string, ...any)) (Backends, registry.Wiring) {
	var w registry.Wiring
	for _, err := range registry.Wire(ctx, active, &w) {
		warn("plugins: %v", err)
	}
	if w.Agenda != nil {
		b.Agenda = w.Agenda
	}
	if w.Albums != nil {
		b.Albums = w.Albums
	}
	if w.Photos != nil {
		b.Photos = w.Photos
	}
	if w.Reader != nil {
		b.Reader = w.Reader
	}
	b.Tools = append(b.Tools, w.Tools...)
	return b, w
}

// withLegacy gives each plugin in the list (the deployment's and the installed ones) whose Go part this binary carries
// its config from the old sections where the deployment gives none (google-services: services: and youtube:, so a
// machine's config stays as it was). A plugin linked into the binary but neither listed nor installed is off: the
// binary carries its code, the marketplace turns it on (the user, 2026-11-29: "why Google Services is built-in? Only
// the Android plugin should be built in"); only the app's own plugin comes with it.
func withLegacy(c Config, list []Plugin) []Plugin {
	linked := map[string]bool{}
	for _, n := range registry.Names() {
		linked[n] = true
	}
	out := append([]Plugin(nil), list...)
	comm, home := false, false
	for i, p := range out {
		if linked[p.Name] && p.Config == nil {
			out[i].Config = legacyConfig(c, p.Name)
		}
		comm = comm || p.Name == "communication"
		home = home || p.Name == "home-assistant"
	}
	if c.Hass.URL != "" && c.Hass.Via != "mcp" && !home && linked["home-assistant"] { // the home is the plugin's since 2026-11-29
		stdlog.Printf("home: hass: is set, but the home-assistant plugin is not installed: no home (install it from her Plugins card)")
	}
	if c.WhatsApp.Enabled && !comm { // WhatsApp is the communication plugin's since 2026-11-29: installed first
		stdlog.Printf("whatsapp: whatsapp.enabled, but the communication plugin is not installed: install it from her Plugins card")
	}
	return out
}

// pluginList is her plugins, the deployment's and the installed ones (a linked one is off until then), each with its
// config: its own settings (her Settings' cards) over the old sections'.
func pluginList(c Config) ([]Plugin, []pluginSettings) {
	listed := withLegacy(c, withInstalled(c.Plugins, c.PluginStore, stdlog.Printf))
	listed, settings := withPluginConfig(listed)
	for i, p := range listed {
		if p.Name == "home-assistant" {
			listed[i].Config = hassConfig(listed[i].Config, c)
		}
	}
	return listed, settings
}

// hassConfig: Home Assistant's address and token, its plugin's (the user, 2026-11-29: Home Assistant is a plugin on
// every installation, the integration too; the integration is only her pages in it). The address: its settings', else
// the deployment's default (nina.yaml hass.url: the local socket, http://127.0.0.1:8123), else that. The token: its
// settings' only (its secret file), never nina.yaml's: she asks the person to make one (her Settings: Home Assistant).
func hassConfig(cfg map[string]any, c Config) map[string]any {
	out := map[string]any{}
	for k, v := range cfg {
		out[k] = v
	}
	delete(out, "token")
	u := PluginConfig("home-assistant")["url"]
	if u == "" {
		u = c.Hass.URL
	}
	if u == "" {
		u = "http://127.0.0.1:8123"
	}
	out["url"] = u
	if f := PluginSecretFile("home-assistant", "token"); f != "" {
		out["token"] = f
	}
	return out
}

// hassTokenFile is where her Home Assistant token is kept: the plugin's secret (her Settings' card and her setup save it).
func hassTokenFile() string { return filepath.Join(pluginConfigDir("home-assistant"), "token") }

// legacyConfig is a plugin's config from the deployment's old sections (nil: none).
func legacyConfig(c Config, name string) map[string]any {
	if name == "home-assistant" { // what the home did before the plugin where hass: is set (its persona sensor, the
		// Echo's glow, the radar, the photo albums); its address and token are the plugin's (hassConfig)
		if c.Hass.URL == "" || c.Hass.Via == "mcp" {
			return nil
		}
		return map[string]any{"persona_sensor": "sensor.nina_persona", "glow_script": "alexa_quiet",
			"radar": "sensor.nina_viewer", "albums": true}
	}
	if name == "communication" { // WhatsApp: whatsapp: as it was (not enabled there: the plugin's own defaults, installed is on)
		w := c.WhatsApp
		if !w.Enabled {
			if w.Store != "" { // its store's place still the deployment's (a SITL's own: never the machine's real one)
				return map[string]any{"store": w.Store}
			}
			return nil
		}
		// answer: the old default (named) kept explicit, since the plugin's own default is self (a fresh install answers
		// only in the person's own chat)
		m := map[string]any{"enabled": w.Enabled, "store": w.Store, "answer": firstOf(w.Answer, "named"), "per_hour": w.PerHour}
		if w.MinGap > 0 {
			m["min_gap"] = w.MinGap.String()
		}
		for k, v := range map[string][]string{"names": w.Names, "show": w.Show, "keep": w.Keep} {
			if len(v) > 0 {
				m[k] = v
			}
		}
		return m
	}
	if name != "google-services" {
		return nil
	}
	s := c.Services
	m := map[string]any{"agenda": s.Agenda, "photos": s.Photos, "token": s.Google.Token, "endpoint": s.Google.Endpoint,
		"youtube_key": c.YouTube.Key}
	if len(s.Google.Calendars) > 0 {
		m["calendars"] = s.Google.Calendars
	}
	if len(c.YouTube.Playlists) > 0 {
		m["playlists"] = c.YouTube.Playlists
	}
	return m
}

func activeNames(a []registry.Active) string {
	var n []string
	for _, x := range a {
		n = append(n, x.Name())
	}
	return strings.Join(n, ", ")
}
