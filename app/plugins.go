package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-live/market"
)

// Plugin is one plugin of the deployment (docs/design/plugins.md): its registry name and its checkout, where
// plugin.yaml is. Until nina-lead's registry, nina.yaml lists them (plugins: [{name, path}]).
type Plugin struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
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
