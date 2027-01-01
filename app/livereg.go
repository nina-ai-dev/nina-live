package app

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	stdlog "log"

	"github.com/nina-ai-dev/nina-live/market"
)

// Her plugins as they are now (subject plugin-lifecycle, step 2): what her screens show of them (their cards, their
// web part at /plugins/<name>/, their settings cards) follows the plugins installed, uninstalled, stopped or started
// while she runs, with no restart of her.
//
// Her web panel serves one folder at /plugins/ (plugins-web, beside her log): each shown plugin's web part copied into
// plugins-web/<name>, removed when it is no longer shown (its URLs then 404). The panel's static files go through an
// os.Root, which refuses a link leaving the folder, so the web parts are copied, not linked. Her screens learn of a
// change by her settings event (its plugins and its market), which her side page already reloads on.

type livePlugins struct {
	web string // the folder served at /plugins/

	mu       sync.Mutex
	listed   []Plugin
	plugins  []plugin // shown: their cards
	settings []pluginSettings
	disabled map[string]bool // stopped by the person: not shown, not started
}

func (l *livePlugins) view() any {
	l.mu.Lock()
	defer l.mu.Unlock()
	return pluginsView(l.plugins)
}

// toolCard: the card a plugin's tool brings up, as her core's guest (guests.Maker.Plugin): the plugin whose cards.json
// tools map names the tool, its web part, its title and the element to draw: its expanded slot, else its first Home
// card opened large (expanded: true), else the first card of the page the tool names. nil: no plugin's tool.
func (l *livePlugins) toolCard(tool string) map[string]any {
	l.mu.Lock()
	ps := l.plugins
	l.mu.Unlock()
	for _, p := range ps {
		if g := cardForTool(p, tool); g != nil {
			return g
		}
	}
	return nil
}

func (l *livePlugins) settingsNow() []pluginSettings {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.settings
}

func (l *livePlugins) listedNow() []Plugin {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.listed
}

// show sets what is shown: each plugin's web part copied into the served folder, the others' removed.
func (l *livePlugins) show(listed []Plugin, settings []pluginSettings, warn func(string, ...any)) []plugin {
	l.mu.Lock()
	off := map[string]bool{}
	for k, v := range l.disabled {
		off[k] = v
	}
	l.mu.Unlock()
	var shown []Plugin
	for _, p := range listed {
		if !off[p.Name] {
			shown = append(shown, p)
		}
	}
	ps := loadPlugins(shown, warn)
	keep := map[string]bool{}
	if l.web != "" {
		os.MkdirAll(l.web, 0o755)
		for _, p := range ps {
			if p.dir == "" { // no web part (her own cards for what it provides): nothing to copy, nothing to say
				continue
			}
			keep[p.Name] = true
			dst := filepath.Join(l.web, p.Name)
			tmp := dst + ".new"
			os.RemoveAll(tmp)
			if err := copyTree(p.dir, tmp); err != nil {
				warn("plugins: %s: its web part: %v", p.Name, err)
				os.RemoveAll(tmp)
				continue
			}
			os.RemoveAll(dst)
			os.Rename(tmp, dst)
		}
		if es, err := os.ReadDir(l.web); err == nil {
			for _, e := range es {
				if !keep[e.Name()] {
					os.RemoveAll(filepath.Join(l.web, e.Name()))
				}
			}
		}
	}
	l.mu.Lock()
	l.listed, l.plugins, l.settings = listed, ps, settings
	l.mu.Unlock()
	return ps
}

// copyTree copies a folder's regular files and folders (links are not followed: a plugin's web part is files).
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(out, 0o755)
		case !d.Type().IsRegular():
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, in); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	})
}

// reloadPlugins reads her plugins again (her store, their settings) and makes her match it: a plugin process newly
// installed started, one uninstalled stopped, the cards and settings shown as they are now, her screens told.
func (a *App) reloadPlugins() {
	if a.live == nil {
		return
	}
	listed, settings := pluginList(a.c)
	a.personas.reload(personaDirs(listed)) // a persona installed or taken away: who can be here, read again
	if a.procs != nil {
		runtimePlugins := listed
		if a.K != nil && a.K.Cfg.NoHome {
			runtimePlugins = nil
		}
		names := map[string]bool{}
		for _, pl := range runtimePlugins {
			names[pl.Name] = true
			if pl.Path == "" || a.procs.sup(pl.Name) != nil || a.live.isOff(pl.Name) || a.procs.root == nil {
				continue
			}
			proc, bin, ok, err := pluginProcess(expand(pl.Path))
			if !ok {
				continue
			}
			if err == nil {
				_, err = a.procs.launch(a.procs.root, pl, proc, bin)
			}
			if err != nil {
				stdlog.Printf("plugin %s: %v (not started)", pl.Name, err)
			}
		}
		for _, st := range a.procs.Status() {
			if !names[st.Name] && st.State != "stopped" {
				a.unloadPackage(st.Name)
				a.procs.StopPlugin(st.Name) // uninstalled
			}
		}
		for _, pl := range runtimePlugins { // its settings changed (her Settings' card): its process started with them
			s := a.procs.sup(pl.Name)
			if s == nil {
				continue
			}
			s.mu.Lock()
			changed := !bytes.Equal(mustJSON(s.pl.Config), mustJSON(pl.Config))
			if changed {
				s.pl.Config = pl.Config
			}
			s.mu.Unlock()
			if changed && s.status().State != "stopped" {
				stdlog.Printf("plugin %s: its settings changed: restarted with them", pl.Name)
				if err := a.procs.RestartPlugin(pl.Name); err != nil {
					stdlog.Printf("plugin %s: %v", pl.Name, err)
				}
			}
		}
	}
	a.tellTasksCan(listed)
	ps := a.live.show(listed, settings, stdlog.Printf)
	stdlog.Printf("plugins: shown %s", firstOf(pluginNames(ps), "none"))
	if a.K != nil {
		a.K.MarketChanged()
	}
}

func (l *livePlugins) disabledSnapshot() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]bool{}
	for k, v := range l.disabled {
		out[k] = v
	}
	return out
}

func (l *livePlugins) isOff(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.disabled[name]
}

// disabledAtStart: the plugins the person turned off (her store's disabled_plugins.json), kept across her restarts.
func disabledAtStart(c Config) map[string]bool {
	st := storeOf(c)
	if st == nil {
		return map[string]bool{}
	}
	d, err := st.Disabled()
	if err != nil {
		stdlog.Printf("plugins: those turned off: %v", err)
	}
	if len(d) > 0 {
		stdlog.Printf("plugins: off: %v", keysOf(d))
	}
	return d
}

func keysOf(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// storeOf: her plugin store (nil: none, plugin_store: none).
func storeOf(c Config) *market.Store {
	if c.PluginStore == "none" {
		return nil
	}
	st := market.Default()
	if c.PluginStore != "" {
		st.Root = expand(c.PluginStore)
	}
	return st
}

// keepOff: being off kept in her store (across her restarts).
func (a *App) keepOff(name string, off bool) {
	if st := storeOf(a.c); st != nil {
		if err := st.SetDisabled(name, off); err != nil {
			stdlog.Printf("plugins: %s off kept: %v", name, err)
		}
	}
}

// DisablePlugin: a plugin off while she runs (its process stopped, its cards gone); EnablePlugin: on again.
func (a *App) DisablePlugin(name string) error {
	if a.live == nil {
		return fmt.Errorf("no plugins")
	}
	if !a.isListed(name) {
		return fmt.Errorf("%s is not one of her plugins", name)
	}
	a.live.mu.Lock()
	if a.live.disabled == nil {
		a.live.disabled = map[string]bool{}
	}
	a.live.disabled[name] = true
	a.live.mu.Unlock()
	a.keepOff(name, true)
	a.unloadPackage(name) // its own rules taken away, not only at her restart (packages.go)
	if a.procs != nil && a.procs.sup(name) != nil {
		a.procs.StopPlugin(name)
	}
	a.reloadPlugins()
	return nil
}

func (a *App) EnablePlugin(name string) error {
	if a.live == nil {
		return fmt.Errorf("no plugins")
	}
	if !a.isListed(name) {
		return fmt.Errorf("%s is not one of her plugins", name)
	}
	a.live.mu.Lock()
	delete(a.live.disabled, name)
	a.live.mu.Unlock()
	a.keepOff(name, false)
	var err error
	if a.procs != nil && a.procs.sup(name) != nil && a.procs.sup(name).status().State == "stopped" {
		err = a.procs.StartPlugin(name)
	}
	a.reloadPlugins() // a process not started before (installed while off): started there
	a.loadPackage(a.listedPlugin(name))
	return err
}

func (a *App) isListed(name string) bool {
	for _, p := range a.live.listedNow() {
		if p.Name == name {
			return true
		}
	}
	return false
}

// tellTasksCan: her plugins changed: what her tasks can read and do now (tasksCan), logged and told her voice as a
// keyed line when it changed (delegate's own words are her Live session's, set at her start: a declaration is not
// changed under a session that may be connecting).
func (a *App) tellTasksCan(listed []Plugin) {
	if a.K == nil || a.K.Cfg.NoHome { // no plugins of hers run (reloadPlugins)
		return
	}
	line := strings.Join(tasksCan(listed, a.live.disabledSnapshot()), "; ")
	a.canMu.Lock()
	same := line == a.canSaid
	a.canSaid = line
	a.canMu.Unlock()
	if same {
		return
	}
	stdlog.Printf("her tasks can: %s", firstOf(line, "nothing of her plugins'"))
	if v := a.K.Voice(); v != nil {
		if line == "" {
			v.Context("tasks_can", "your tasks can read and do nothing of your plugins' now")
		} else {
			said := "what your tasks can read and do now, by kind of thing (delegate it; a question as a question): " + line
			if asked := askedWords(strings.Split(line, "; ")); len(asked) > 0 {
				said += ". In the person's words: " + strings.Join(asked, "; ") + ": delegate it, before any web search"
			}
			v.Context("tasks_can", said)
		}
	}
}
