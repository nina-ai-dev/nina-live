package app

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-live/market"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// Plugin is one plugin of the deployment (docs/design/plugins.md): its registry name and its checkout, where
// plugin.yaml is. Until nina-lead's registry, nina.yaml lists them (plugins: [{name, path}]).
type Plugin struct {
	Name   string         `yaml:"name"`
	Path   string         `yaml:"path"`
	Config map[string]any `yaml:"config"` // its own settings, given to its Go part (plugin.Env.Config)
	// PackageSHA256: the pin of its own rules (packages.go): its marketplace listing's, kept at install, or this
	// entry's (her deployment's word, never the plugin's)
	PackageSHA256 string `yaml:"package_sha256"`
	// Shipped: it comes with her package (the user, 2026-12-19: her personality "is default into Nina and can be
	// upgraded"): its copy installed from a marketplace runs in its place when that copy's version is later, and
	// uninstalling it brings back the one she ships. Another listed plugin keeps its listed copy whatever is installed.
	Shipped bool `yaml:"shipped"`
}

// plugin is a plugin as her screens use it (docs/design/plugin-cards.md): where its web part is served and
// its cards.json (its pages, its Home cards, its tools' pages).
type plugin struct {
	Name  string          `json:"name"`
	Title string          `json:"title,omitempty"`
	Web   string          `json:"web"`   // the URL its web/ is served at: /plugins/<name>/
	Cards json.RawMessage `json:"cards"` // its cards.json as written
	// Provides: her skills it provides, as her screens use them (skills.go): agenda, media [videos photos], mail
	// [read draft], messaging [whatsapp], search; her own cards for a skill show when some plugin provides it
	Provides map[string]any `json:"provides,omitempty"`
	dir      string         // its web/ on disk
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
			Name     string   `yaml:"name"`
			Line     string   `yaml:"line"`
			Web      string   `yaml:"web"`
			Provides Provides `yaml:"provides"`
			Module   Process  `yaml:"module"`
		}
		if err := yaml.Unmarshal(b, &m); err != nil {
			warn("plugins: %s: plugin.yaml: %v", p.Name, err)
			continue
		}
		if m.Name != p.Name {
			warn("plugins: %s: its plugin.yaml names %q", p.Name, m.Name)
			continue
		}
		prov := providesView(m.Provides, m.Module)
		if m.Web == "" {
			if len(prov) > 0 { // no cards of its own, but her cards for what it provides
				out = append(out, plugin{Name: p.Name, Web: "/plugins/" + p.Name + "/", Provides: prov})
			}
			continue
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
		out = append(out, plugin{Name: p.Name, Title: c.Title, Web: "/plugins/" + p.Name + "/", Cards: cb, Provides: prov, dir: filepath.Dir(cardsPath)})
	}
	return out
}

// servePlugins serves the folder of her plugins' web parts at /plugins/ (her web panel's static folders; livereg.go
// keeps plugins-web/<name> as the plugins shown now). plugins is the dialogue config's plugins block (the web
// plugin's under "web"); without a web panel there is nothing to serve them on.
//
// /metis/ is her Metis workspace (ws: its surprises and rulings, her Surprises card's), served by her panel in every
// install, not only where a config mounts it (the house's alone did: a shipped Nina's card said nothing surprised her,
// R3's finding 1, 2026-12-18); a config's own /metis/ is replaced by her workspace, the one she drops surprises in.
// Where her panel has guests (fsttm-live web guests: a phone's hour by her QR code), /metis/ is never a guest's
// (guests.deny: the panel knows none of her routes); without a guests block the panel is as it was.
func servePlugins(blocks map[string]yaml.Node, dir, ws string, some bool) error {
	node, ok := blocks["web"]
	if !ok {
		if some {
			return fmt.Errorf("plugins: the dialogue config has no web panel to serve their cards")
		}
		return nil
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
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	static["/plugins/"] = dir
	if ws != "" {
		for _, sub := range []string{"surprises", "rulings"} { // listed empty, not missing, before the first surprise
			if err := os.MkdirAll(filepath.Join(ws, sub), 0o755); err != nil {
				return err
			}
		}
		static["/metis/"] = ws
		if g, has := web["guests"]; has {
			denyGuests(web, g, "/metis/")
		}
	}
	static["/personas/"] = filepath.Join(filepath.Dir(dir), "personas-web") // the personas' faces (personas.go)
	// a plugin's picture on her screens (wasmplug camera show: the photo just taken), her household's only
	shown := filepath.Join(filepath.Dir(dir), "plugins-shown")
	if err := os.MkdirAll(shown, 0o700); err != nil { // served only if there at her start (fsttm-live staticFiles)
		return err
	}
	static["/plugin-shown/"] = shown
	if g, has := web["guests"]; has {
		denyGuests(web, g, "/plugin-shown/")
	}
	web["static"] = static
	var out yaml.Node
	if err := out.Encode(web); err != nil {
		return err
	}
	blocks["web"] = out
	return nil
}

// denyGuests: prefix in the guests block's deny list (g, the block as decoded: a map, or nil for "guests:").
func denyGuests(web map[string]any, g any, prefix string) {
	m, _ := g.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	deny, _ := m["deny"].([]any)
	if !slices.Contains(deny, any(prefix)) {
		deny = append(deny, prefix)
	}
	m["deny"] = deny
	web["guests"] = m
}

// pluginsView: the plugins as her screens see them (the settings event's plugins).
func pluginsView(ps []plugin) []map[string]any {
	out := make([]map[string]any, 0, len(ps))
	for _, p := range ps {
		var cards any
		json.Unmarshal(p.Cards, &cards)
		v := map[string]any{"name": p.Name, "title": p.Title, "web": p.Web, "cards": cards}
		if len(p.Provides) > 0 {
			v["provides"] = p.Provides
		}
		out = append(out, v)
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
// market/), a name the deployment lists already staying the deployment's, unless its listed copy is a module without
// its .wasm (an app's own copy of its manifest and cards: Nina Pocket's google-services, 2026-12-08) and the installed
// one has it: then the installed copy, with the listed one's settings.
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
	out := append([]Plugin(nil), list...)
	for i, p := range out {
		have[p.Name] = true
		if ip, ok := in[p.Name]; ok && p.Shipped && p.Path != "" && laterVersion(ip.Version, pluginVersion(expand(p.Path))) {
			warn("plugins: %s: its upgrade %s runs (%s), in place of the one she ships (%s)", p.Name, ip.Version, ip.Path,
				firstOf(pluginVersion(expand(p.Path)), "no version"))
			out[i].Path, out[i].PackageSHA256 = ip.Path, ip.PackageSHA256
			continue
		}
		if ip, ok := in[p.Name]; ok && p.Path != "" && expand(p.Path) != ip.Path && pluginVersion(expand(p.Path)) != ip.Version {
			warn("plugins: %s: her config lists it at %s (%s), which she runs; its installed copy %s is %s", p.Name, p.Path,
				firstOf(pluginVersion(expand(p.Path)), "no version"), ip.Path, firstOf(ip.Version, "no version"))
		}
		if ip, ok := in[p.Name]; ok && p.Path != "" && moduleMissing(expand(p.Path)) && !moduleMissing(ip.Path) {
			warn("plugins: %s: %s has no module (bin/), its installed copy has: %s", p.Name, p.Path, ip.Path)
			out[i].Path = ip.Path
		}
		if ip, ok := in[p.Name]; ok && out[i].PackageSHA256 == "" && expand(out[i].Path) == ip.Path {
			out[i].PackageSHA256 = ip.PackageSHA256 // its install, its listing's pin
		}
	}
	var names []string
	for n := range in {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !have[n] {
			out = append(out, Plugin{Name: n, Path: in[n].Path, PackageSHA256: in[n].PackageSHA256})
		}
	}
	return out
}

// laterVersion: a is a later version than b, both as plugin.yaml writes them (MAJOR.MINOR.PATCH, numbers compared
// one by one, a missing part 0; a part that is not a number, or a: "", is never later).
func laterVersion(a, b string) bool {
	num := func(v string) ([]int, bool) {
		var out []int
		for _, f := range strings.Split(v, ".") {
			n, err := strconv.Atoi(f)
			if err != nil || n < 0 {
				return nil, false
			}
			out = append(out, n)
		}
		return out, v != ""
	}
	x, okA := num(a)
	y, okB := num(b)
	if !okA {
		return false
	}
	if !okB {
		return true // a version against none (or one that is not numbers): the versioned copy is later
	}
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}

// pluginVersion: the version its plugin.yaml says ("": none, or none to read).
func pluginVersion(root string) string {
	var man struct {
		Version string `yaml:"version"`
	}
	if market.Manifest(root, &man) != nil {
		return ""
	}
	return man.Version
}

// moduleMissing: the plugin at root is a module (plugin.yaml's module: wasm:) whose .wasm is not in its bin/.
func moduleMissing(root string) bool {
	proc, _, ok, err := pluginProcess(root)
	return ok && proc.Wasm != "" && err != nil
}

// activePlugins are the deployment's plugins (and the installed ones) whose Go part the binary registered
// (plugin.Register: nina-ha-integration's cmd/nina, the tablet's mobile/): the registry's (docs/design/registry.md).
// Each is given her log: its choices kept there (Last), its own events (Log). A plugin the person turned off (off) has
// none: off is off, its Go part too (the user, 2026-12-20: "Yes, off means off"; before, Google's Go part gave her
// its agenda and photos while her Plugins card said off).
func activePlugins(list []Plugin, off map[string]bool, L *nlog.Log, warn func(string, ...any)) []registry.Active {
	var ls []registry.Listed
	for _, p := range list {
		if off[p.Name] {
			continue
		}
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
	comm := false
	for i, p := range out {
		if linked[p.Name] && p.Config == nil {
			out[i].Config = legacyConfig(c, p.Name)
		}
		comm = comm || p.Name == "communication"
	}
	if c.WhatsApp.Enabled && !comm { // WhatsApp is the communication plugin's since 2026-11-29: installed first
		stdlog.Printf("whatsapp: whatsapp.enabled, but the communication plugin is not installed: install it from her Plugins card")
	}
	return out
}

// pluginList is her plugins, the deployment's and the installed ones (a linked one is off until then), each with its
// config: its own settings (her Settings' cards) over the old sections', and a key her setup made where its own
// setting for it is not set (withSetupKeys).
func pluginList(c Config) ([]Plugin, []pluginSettings) {
	listed := withLegacy(c, withInstalled(c.Plugins, c.PluginStore, stdlog.Printf))
	listed, settings := withPluginConfig(listed)
	return withSetupKeys(c, listed, settings)
}

// legacyConfig is a plugin's config from the deployment's old sections (nil: none).
func legacyConfig(c Config, name string) map[string]any {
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

// pluginEnv: what the persona gives every plugin beside its config: the deployment's MCP servers (a plugin uses those
// of its roles), its settings' folder, and the deployment's config file's sections by name (a plugin's old one).
func pluginEnv(env *registry.Env, c Config) {
	env.MCP = c.MCP
	env.ConfigDir = pluginConfigDir(env.Name)
	path := c.Path
	env.Section = func(name string) map[string]any {
		if path == "" {
			return nil
		}
		b, err := os.ReadFile(Expand(path))
		if err != nil {
			return nil
		}
		var m map[string]any
		if yaml.Unmarshal(b, &m) != nil {
			return nil
		}
		s, _ := m[name].(map[string]any)
		return s
	}
}

// providesView: what a plugin provides of her skills, as her screens read it (its module's media: and channel: read
// as provides: media and messaging; until 2026-12-09 only a process's were, so a module's channel showed no messaging).
func providesView(p Provides, proc Process) map[string]any {
	out := map[string]any{}
	if p.Agenda != nil {
		out["agenda"] = true
	}
	if m := slices.Compact(slices.Sorted(slices.Values(append(append([]string{}, p.Media...), proc.Media...)))); len(m) > 0 {
		out["media"] = m
	}
	if len(p.Mail) > 0 {
		out["mail"] = p.Mail
	}
	if p.Search {
		out["search"] = true
	}
	if len(p.Contacts) > 0 { // her People card shows when some plugin provides contacts (contacts.go)
		out["contacts"] = p.Contacts
	}
	if proc.Channel != "" {
		out["messaging"] = []string{proc.Channel}
	}
	return out
}

// workspaceOf: her Metis workspace (Config.Workspace), by default metis beside her log.
func workspaceOf(c Config) string {
	if c.Workspace != "" {
		return expand(c.Workspace)
	}
	return filepath.Join(filepath.Dir(expand(c.Log)), "metis")
}

// cardForTool: p's card for its tool (see livePlugins.toolCard), nil when its cards.json's tools map names it not.
func cardForTool(p plugin, tool string) map[string]any {
	if len(p.Cards) == 0 {
		return nil
	}
	var c struct {
		Title    string         `json:"title"`
		Modules  []string       `json:"modules"`
		Home     [][]any        `json:"home"`
		Expanded []any          `json:"expanded"`
		Tools    map[string]any `json:"tools"`
		Pages    []struct {
			Path  string  `json:"path"`
			Title string  `json:"title"`
			Cards [][]any `json:"cards"`
		} `json:"pages"`
	}
	if json.Unmarshal(p.Cards, &c) != nil {
		return nil
	}
	page, ok := c.Tools[tool].(string) // a string: the page it brings up ("home" her Home); null or an intent map: none here
	if !ok || page == "" {
		return nil
	}
	var el []any
	switch {
	case len(c.Expanded) >= 1:
		el = c.Expanded
	case len(c.Home) > 0 && len(c.Home[0]) >= 1:
		el = c.Home[0]
	default:
		for _, pg := range c.Pages {
			if pg.Path == page && len(pg.Cards) > 0 && len(pg.Cards[0]) >= 1 {
				el = pg.Cards[0]
			}
		}
	}
	if len(el) == 0 {
		return nil
	}
	tag, _ := el[0].(string)
	conf := map[string]any{}
	if len(el) > 1 {
		if m, ok := el[1].(map[string]any); ok {
			for k, v := range m {
				conf[k] = v
			}
		}
	}
	conf["expanded"] = true
	if tag == "" {
		return nil
	}
	mods := make([]any, len(c.Modules))
	for i, m := range c.Modules {
		mods[i] = p.Web + m
	}
	title := c.Title
	if title == "" {
		title = p.Name
	}
	return map[string]any{"plugin": p.Name, "title": title, "sub": "", "scene": "info", "tag": tag, "conf": conf, "modules": mods}
}
