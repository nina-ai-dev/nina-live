package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nina-ai-dev/nina-live/market"
)

// marketUI is the plugin marketplaces on her screens (the user, 2026-11-28: the tablet app needs a Go API; only a
// Home Assistant machine runs nina-plugin). Her settings page sends plugin_… actions through /api/do and reads the
// settings event's market: the marketplaces added, what they offer, what is installed, and whether a restart is
// wanted to load or let go of what changed. The same store as nina-plugin's (market.Default, or plugin_store).
type marketUI struct {
	st      *market.Store
	restart func()
	// restarting: told when a start of hers is a few seconds away (restartSoon): her voice, until then, does no deed
	// and claims none (nil: nobody told)
	restarting func()
	Changed    func()
	dir        func(name string) string // where a plugin of hers is loaded from ("": not loaded)
	has        []string                 // the deployment's (Backends.Has): the view says it, her screens match the plugins' needs
	settings   func() []pluginSettings  // the plugins' settings cards as they are now (pluginconfig.go, livereg.go)
	reload     func()                   // her plugins read again: what changed started, stopped, shown (livereg.go)
	rules      func(name string) string // a plugin installed or upgraded: its own rules loaded while she runs (packages.go packageAgain)
	disable    func(name string) error  // a plugin off while she runs, and on again
	enable     func(name string) error
	off        func(name string) bool // turned off by the person
	choice     func() string          // an installed image hers does not contain: what to do (binding.go premisesChoice; "": nothing)
	// readsNow: the names of her voice's plugin reads, as her start made them (pluginreads.go): a plugin installed or
	// turned on with a read not among them is her voice's only from a start (wireReads)
	readsNow func() map[string]bool
	// addReads: a plugin's reads given to her voice while she runs (app.go); nil, or an error: she starts again instead
	addReads func(name string, proc Process) error
	// goWired: a plugin's Go part was wired at her start; goLinked: her binary carries one for it. Off is off (the user,
	// 2026-12-20): a Go part is wired only at her start, so turning off one that runs, or on one that does not, starts
	// her again (wireGo)
	goWired, goLinked func(string) bool
	binder            func() (now, next, called string)                      // the plugin whose image she runs, and the one her next start would run ("": her own)
	test              func(ctx context.Context, name string) (string, error) // a plugin's own check (plugin_test)
	discovery         string                                                 // the last home discovery's report (home.discovery.json; "": no discovery)
	procs             func() *procs                                          // her plugins' processes (supervisor.go): one restarted alone
	// listed: the plugins her config lists by path (nina.yaml plugins:), which she runs over their installed copies at
	// her start and at every reload (withInstalled): an upgrade installs the new copy and leaves the listed one running,
	// unless it is one she ships (shipped: a later installed copy runs in its place)
	listed  map[string]string
	shipped map[string]bool

	mu      sync.Mutex
	pending bool   // installed or uninstalled since her start: a restart loads it
	last    string // the last action's outcome, in words
}

func newMarket(c Config, restart func()) *marketUI {
	if c.PluginStore == "none" {
		return nil
	}
	st := market.Default()
	if c.PluginStore != "" {
		st.Root = expand(c.PluginStore)
	}
	st.HTTP = &http.Client{Timeout: 90 * time.Second}
	listed, shipped := map[string]string{}, map[string]bool{}
	for _, p := range c.Plugins {
		if p.Path != "" {
			listed[p.Name] = expand(p.Path)
		}
		shipped[p.Name] = p.Shipped
	}
	return &marketUI{st: st, restart: restart, listed: listed, shipped: shipped}
}

// ownRestart: plugin_restart with no name is her own restart (her Backups' and her Settings' "Restart her"), which a
// Nina without a plugin store (plugin_store: none: no market) has all the same: there the action was unknown and both
// buttons did nothing, their error swallowed (R2, 2026-12-18: a restore never came back). With a market it is the
// market's (Action), as a named plugin's restart always is.
func ownRestart(m *marketUI, restart func(), action, arg string) (bool, error) {
	if m != nil || action != "plugin_restart" || strings.TrimSpace(arg) != "" {
		return false, nil
	}
	if restart == nil {
		return true, fmt.Errorf("plugin_restart: she cannot start herself again here")
	}
	go restart()
	return true, nil
}

// Action is a plugin_… action ("": not the market's).
//
//	plugin_market_add FROM   (owner/repo, a git URL, a path)   plugin_market_remove NAME   plugin_market_update [NAME]
//	plugin_install NAME[@MARKET]   plugin_uninstall NAME   plugin_restart [NAME]   plugin_refresh
//	plugin_disable NAME   plugin_enable NAME   plugin_upgrade NAME   plugin_rollback NAME
//
// plugin_restart NAME restarts that plugin's process alone (her and the others go on); with no name, all of her.
func (m *marketUI) Action(action, arg string) (bool, error) {
	if m == nil || !strings.HasPrefix(action, "plugin_") {
		return false, nil
	}
	arg = strings.TrimSpace(arg)
	var said string
	var err error
	switch action {
	case "plugin_market_add":
		var mk market.Marketplace
		if mk, err = m.st.AddMarketplace(arg); err == nil {
			said = fmt.Sprintf("%s added: %d plugins from %s", mk.Name, len(mk.Plugins), mk.Owner.Name)
		}
	case "plugin_market_remove":
		if err = m.st.RemoveMarketplace(arg); err == nil {
			said = arg + " removed"
		}
	case "plugin_market_update":
		err = m.official()
		known, _ := m.st.Marketplaces()
		names := []string{arg}
		if arg == "" {
			names = names[:0]
			for n := range known {
				names = append(names, n)
			}
		}
		for _, n := range names {
			if err == nil {
				_, err = m.st.UpdateMarketplace(n)
			}
		}
		if err == nil {
			said = "marketplaces up to date"
		}
	case "plugin_install":
		if err = m.official(); err == nil {
			if said, err = m.install(arg); err == nil {
				said += m.bring(arg)   // what its listing asks for (a device plugin: the household's rules)
				said += m.takePlace()  // its image is the widest now: she takes it by herself
				said += m.choiceSaid() // an image hers does not contain: said with the install, not only in her log
			}
		}
	case "plugin_switch": // name@marketplace: the installed plugin from another marketplace listing it (its card's choice)
		name, mk, _ := strings.Cut(arg, "@")
		all, _ := m.st.Installed()
		in, ok := all[name]
		switch {
		case mk == "":
			err = fmt.Errorf("%s: which marketplace (name@marketplace)", arg)
		case !ok:
			if err = m.official(); err == nil {
				said, err = m.install(arg)
			}
		case in.Marketplace == mk:
			said = fmt.Sprintf("%s is installed from %s already", name, mk)
		default:
			if err = m.st.Uninstall(name); err != nil {
				break
			}
			if said, err = m.install(arg); err != nil { // the one it had, back
				if _, back := m.install(name + "@" + in.Marketplace); back != nil {
					err = fmt.Errorf("%w; and %s from %s again: %v", err, name, in.Marketplace, back)
				} else {
					err = fmt.Errorf("%w (%s from %s kept)", err, name, in.Marketplace)
				}
			}
		}
	case "plugin_uninstall":
		if err = m.st.Uninstall(arg); err == nil && m.shipped[arg] && m.listed[arg] != "" {
			// the upgrade of a plugin she ships: the one she ships is hers again from her start
			when := "her next start"
			if m.restart != nil {
				m.restartSoon()
				when = "a start in a few seconds"
			}
			said = fmt.Sprintf("%s uninstalled; she runs the one she ships again, from %s", arg, when)
		} else if err == nil {
			said = arg + " uninstalled"
			place := m.takePlace() // one plugin left that binds her: her place is chosen, as by turning the other off
			switch {
			case m.reload != nil:
				m.reload() // its process stopped, its cards gone
			case !strings.Contains(place, "she starts again"):
				said += ": restart to let it go"
				m.mu.Lock()
				m.pending = true
				m.mu.Unlock()
			}
			said += place
		}
	case "plugin_upgrade": // its marketplace read again, its version there installed (an upgrade in place)
		all, _ := m.st.Installed()
		in, ok := all[arg]
		if !ok {
			err = fmt.Errorf("%s is not installed", arg)
			break
		}
		if _, err = m.st.UpdateMarketplace(in.Marketplace); err == nil {
			said, err = m.install(arg + "@" + in.Marketplace)
		}
	case "plugin_rollback":
		said, err = m.rollback(arg)
	case "plugin_disable", "plugin_enable":
		f, on := m.disable, action == "plugin_enable"
		if on {
			f = m.enable
		}
		if f == nil {
			err = fmt.Errorf("%s: not while she runs here", action)
		} else if err = f(arg); err == nil {
			said = arg + map[string]string{"plugin_disable": " off", "plugin_enable": " on"}[action]
			if w := m.wireGo(arg, on); w != "" {
				said += w
			} else if p := m.procsNow(); action == "plugin_enable" && p != nil && p.sup(arg) != nil {
				w := m.wireHome(arg, p.sup(arg).proc.Home) // off at her start: not in her home (its skills: found at each use)
				if w == "" {
					w = m.wireReads(arg, p.sup(arg).proc, true)
				}
				said += w
			}
			said += m.takePlace() // the widest image among those on changed: she takes it by herself
			if action == "plugin_enable" {
				said += m.choiceSaid()
			}
		}
	case "plugin_config": // a plugin's settings card saved: that plugin started again with them, she goes on
		if said, err = configAction(m.settingsNow(), arg); err == nil {
			said += m.configured(arg)
		}
	case "plugin_test": // her Settings' Test: the plugin's own check with what was saved, changing nothing
		if !m.ownTest(arg) { // none of its own: what her host knows of it (plugintest.go)
			said = m.health(arg)
			break
		}
		if m.test == nil {
			err = fmt.Errorf("no test here")
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		said, err = m.test(ctx, arg)
		cancel()
	case "plugin_restart":
		if arg != "" {
			var p *procs
			if m.procs != nil {
				p = m.procs()
			}
			if p == nil || p.sup(arg) == nil {
				err = fmt.Errorf("%s: no plugin of that name running", arg)
				break
			}
			if err = p.RestartPlugin(arg); err == nil {
				said = arg + " restarted (generation " + fmt.Sprint(p.sup(arg).status().Generation) + ")"
			}
			break
		}
		if m.restart != nil {
			go m.restart()
		}
		return true, nil
	case "plugin_refresh":
		err = m.official()
	default:
		return true, fmt.Errorf("no action %s", action)
	}
	m.mu.Lock()
	if err != nil {
		m.last = err.Error()
	} else {
		m.last = said
	}
	m.mu.Unlock()
	if m.Changed != nil {
		m.Changed()
	}
	return true, err
}

// configured: a plugin's settings just saved (plugin_config's arg) in use: her plugins read again (a changed config
// starts it again), and the plugin started again when that did not (a secret changed: its token, its key), so what was
// saved is what it runs with; no restart of hers (the user, 2026-12-09: only an API key restarts her). What is said.
func (m *marketUI) configured(arg string) string {
	var a struct {
		Plugin string `json:"plugin"`
	}
	json.Unmarshal([]byte(arg), &a)
	p := m.procsNow()
	if m.reload == nil || p == nil || p.sup(a.Plugin) == nil {
		m.mu.Lock()
		m.pending = true
		m.mu.Unlock()
		return ": restart to use them"
	}
	s := p.sup(a.Plugin)
	before := s.status()
	m.reload()
	switch now := s.status(); {
	case now.State == "stopped":
		return " (it is off: on again, it starts with them)"
	case now.Generation == before.Generation:
		if err := p.RestartPlugin(a.Plugin); err != nil {
			return "; it did not start again with them: " + err.Error()
		}
	}
	return "; it started again with them"
}

// seed: the build's marketplaces (plugin_markets:) added to a fresh install's store, so her settings show their plugins
// from the first start (the user, 2026-12-19, G4: the release's marketplace comes added; the tester just picks plugins).
// Only an untouched store: what the person added, removed or replaced stays as they left it. One that cannot be reached
// now (no network yet) is not added: her next start tries again, and an install adds the official one as before.
func (m *marketUI) seed(markets []string) {
	if len(markets) == 0 || !m.st.Untouched() {
		return
	}
	added := 0
	for _, from := range markets {
		mk, err := m.st.AddMarketplace(from)
		if err != nil {
			log.Printf("plugins: marketplace %s not added at the first start: %v", from, err)
			continue
		}
		added++
		log.Printf("plugins: marketplace %s added at the first start (%s: %d plugins)", mk.Name, from, len(mk.Plugins))
	}
	if added > 0 && m.Changed != nil {
		m.Changed()
	}
}

// official: the official marketplace is known from the first use on.
func (m *marketUI) official() error {
	known, err := m.st.Marketplaces()
	if err != nil || len(known) > 0 {
		return err
	}
	_, err = m.st.AddMarketplace(market.Official)
	return err
}

func (m *marketUI) procsNow() *procs {
	if m.procs == nil {
		return nil
	}
	return m.procs()
}

func (m *marketUI) settingsNow() []pluginSettings {
	if m.settings == nil {
		return nil
	}
	return m.settings()
}

// bring: what the listing of a plugin just installed brings along (market.Entry.Brings: a device plugin asks for
// household), each from the same marketplace, when neither installed nor in her config. What is said ("" nothing).
func (m *marketUI) bring(spec string) string {
	name, _, _ := strings.Cut(spec, "@")
	in, err := m.st.Installed()
	if err != nil || in[name].Marketplace == "" {
		return ""
	}
	mk := in[name].Marketplace
	_, all, err := m.st.Available()
	if err != nil {
		return ""
	}
	var said []string
	for _, b := range all[name+"@"+mk].Brings {
		if _, there := in[b]; there || m.listed[b] != "" || b == name {
			continue
		}
		if _, err := m.install(b + "@" + mk); err != nil {
			said = append(said, fmt.Sprintf("%s, which it asks for, not installed: %v", b, err))
			continue
		}
		said = append(said, fmt.Sprintf("with %s, which it asks for", b))
	}
	if len(said) == 0 {
		return ""
	}
	return "; " + strings.Join(said, "; ")
}

// install installs a plugin, or a new version of one: one whose process runs is upgraded in place (the new version
// staged, swapped in, its process started; not ready: the old one back), the rest shown with no restart of her; its
// own rules (package:) loaded into her running gate (packageAgain). Only rules in her composition (its domains,
// binds) wait for her next start.
func (m *marketUI) install(spec string) (string, error) {
	name, _, _ := strings.Cut(spec, "@")
	if at := m.listedElsewhere(name); at != "" && m.shipped[name] {
		// a plugin she ships (her personality): its later version installed runs in its place from her start (plugins.go
		// withInstalled), so she starts again now; the same or an earlier one waits beside it
		in, err := m.st.Install(spec)
		if err != nil {
			return "", err
		}
		mine := firstOf(pluginVersion(at), "no version")
		if !laterVersion(in.Version, pluginVersion(at)) {
			return fmt.Sprintf("%s %s installed from %s; she keeps the one she ships (%s), as new", in.Name, in.Version, in.Identity(), mine), nil
		}
		when := "she runs it from her next start"
		if m.restart != nil {
			m.restartSoon()
			when = "she starts again in a few seconds, with it"
		}
		return fmt.Sprintf("%s %s installed from %s, in place of the one she ships (%s); %s", in.Name, in.Version, in.Identity(), mine, when), nil
	}
	if at := m.listedElsewhere(name); at != "" {
		// her config lists it at another copy: that copy is hers at her start and at every reload, so swapping the
		// running module for the installed one would last only until she starts again (Pascal, 2026-12-12: google-services
		// 0.14.2 upgraded, its 17 tools, then 16 and no calendar remove after a restart, from the config's checkout)
		in, err := m.st.Install(spec)
		if err != nil {
			return "", err
		}
		if m.reload != nil {
			m.reload()
		}
		return fmt.Sprintf("%s %s installed from %s; she runs the copy her config lists, %s (%s), as at her start: update it there, "+
			"or take it out of her config's plugins: to run this one", in.Name, in.Version, in.Identity(), at, firstOf(pluginVersion(at), "no version")), nil
	}
	var p *procs
	if m.procs != nil {
		p = m.procs()
	}
	var in market.Installed
	if p != nil && p.sup(name) != nil {
		g, err := m.st.Stage(spec)
		if err != nil {
			return "", err
		}
		err = p.UpgradePlugin(name, g.In.Path, g.Swap, g.Back)
		if err != nil {
			g.Discard()
			if m.reload != nil {
				m.reload()
			}
			return "", err
		}
		in = g.In
	} else {
		var err error
		if in, err = m.st.Install(spec); err != nil {
			return "", err
		}
	}
	said := fmt.Sprintf("%s %s installed from %s", in.Name, in.Version, in.Identity())
	if m.reload == nil {
		m.mu.Lock()
		m.pending = true
		m.mu.Unlock()
		return said + ": restart to load it", nil
	}
	m.reload()
	if m.rules != nil { // its own rules (package:) into the running gate: no new start
		said += m.rules(in.Name)
	}
	proc, _, ok, _ := pluginProcess(expand(in.Path))
	if w := m.wireHome(in.Name, ok && proc.Home); w != "" {
		return said + w, nil // her start wires its skills too
	}
	if w := m.wireReads(in.Name, proc, ok); w != "" {
		return said + w, nil
	}
	return said, nil // its skills: found among her running plugins at each use (skills.go liveSkill), no restart
}

// listedElsewhere: where her config lists a plugin, when that is not its installed copy in the store ("": it does
// not, or it lists that copy).
func (m *marketUI) listedElsewhere(name string) string {
	at := m.listed[name]
	if at == "" || m.st == nil {
		return ""
	}
	if root := filepath.Clean(m.st.Root); at == root || strings.HasPrefix(filepath.Clean(at), root+string(filepath.Separator)) {
		return ""
	}
	return at
}

// choiceSaid: after a plugin came in (installed, turned on), the choice between the plugins that bind her, if there
// is one now ("": none).
func (m *marketUI) choiceSaid() string {
	if m.choice == nil {
		return ""
	}
	if c := m.choice(); c != "" {
		return ". " + c
	}
	return ""
}

// takePlace: the plugins installed and on changed, and the widest image among them is no longer the one she runs
// (binding.go activeBinding): she starts again by herself a few seconds on, as wireHome does, and runs it, without
// the person starting her (nina-controller, 2026-12-12; any change of the installed set since 2026-12-19: nothing in
// her config chooses). What is said; "" when her image stays as it is. Without a way to restart here, the person is
// told. (A start is still a start: taking an image inside her running process is work to come.)
func (m *marketUI) takePlace() string {
	if m.binder == nil {
		return ""
	}
	now, next, _ := m.binder()
	if next == now {
		return ""
	}
	whose := "her own rules"
	if next != "" {
		whose = next + "'s rules"
	}
	if m.restart == nil {
		return fmt.Sprintf("; she runs %s at her next start", whose)
	}
	m.restartSoon()
	return fmt.Sprintf("; she starts again in a few seconds, with %s", whose)
}

// HomeRestartAfter: her screens told before she starts again to wire her home (setup.RestartAfter's reason).
var HomeRestartAfter = 4 * time.Second

// restartSoon: she starts again in HomeRestartAfter, her voice told so first (restarting): the turn said meanwhile
// meets a voice whose tools are about to change (metis-releaser's kitchen trial, Pocket 190: "put oat milk and two
// lemons on the shopping list" in that window, no call made, and she said "I've added…").
func (m *marketUI) restartSoon() {
	if m.restarting != nil {
		m.restarting()
	}
	go func() { time.Sleep(HomeRestartAfter); m.restart() }()
}

// wireGo: a plugin turned off whose Go part runs, or turned on whose Go part her binary carries but her start did not
// wire: a Go part is wired only at her start (activePlugins), so she starts again by herself, a few seconds on (the
// user, 2026-12-20: "Yes, off means off"). What is said; "" when its Go part is as the switch says already.
func (m *marketUI) wireGo(name string, on bool) string {
	if m.goWired == nil || m.goLinked == nil || !m.goLinked(name) || m.goWired(name) == on {
		return ""
	}
	switch {
	case m.restart == nil && on:
		return "; its Go part is wired at her next start"
	case m.restart == nil:
		return "; its Go part stops at her next start"
	}
	m.restartSoon()
	if on {
		return "; she starts again in a few seconds, to wire its Go part"
	}
	return "; she starts again in a few seconds, to stop its Go part too"
}

// wireHome: a provider of her home (plugin.yaml's home: true) installed, upgraded or turned on while she runs, and
// not wired into it: her home is put together at her start (startRemoteHome: its map, its devices, its readings
// into her world), so she starts again by herself, a few seconds on. Until then its readings were refused (the user,
// 2026-12-10: the host plugin installed on a running Pi, "home_event: not a plugin's action" until a restart). What is
// said; "" when nothing is to wire. Without a way to restart here, the person is told.
func (m *marketUI) wireHome(name string, home bool) string {
	if !home || m.procsNow().homeWired(name) {
		return ""
	}
	if m.restart == nil {
		return "; her home is wired at her next start"
	}
	m.restartSoon()
	return "; she starts again in a few seconds to wire her home"
}

// wireReads: a plugin installed, upgraded or turned on while she runs whose reads (read: true, pluginreads.go) are not
// her voice's yet: her voice's tools are declared from her start, so she starts again by herself, a few seconds on, as
// wireHome does (baseline T1, 2026-12-19: kitchen installed on a running Nina, her pantry question still handed to her
// tasks and left). What is said; "" when its reads are hers already, or it has none. A facility of hers it provides
// (news, mail, contacts) starts nothing: those tools are declared from her start and offered while a plugin provides
// them, and her voice's session follows what is offered at its next turn (fsttm-live Voice.Offer; the user,
// 2026-12-20: the tablet started again at Google's install).
func (m *marketUI) wireReads(name string, proc Process, ok bool) string {
	if !ok {
		return ""
	}
	missing := false
	if m.readsNow != nil {
		have := m.readsNow()
		for _, t := range proc.Tools {
			if (t.Read || t.Voice) && !have[t.Name] {
				missing = true
				break
			}
		}
	}
	if !missing {
		return ""
	}
	if m.addReads != nil { // given to her voice while she runs, from its next turn (app.go addReads): no start
		err := m.addReads(name, proc)
		if err == nil {
			return "; its reads are her voice's from her next turn"
		}
		log.Printf("plugins: %s's reads not given to her voice while she runs (%v): she starts again", name, err)
	}
	if m.restart == nil {
		return "; its reads are her voice's at her next start"
	}
	m.restartSoon()
	return "; she starts again in a few seconds, to take its reads"
}

// rollback puts a plugin's previous version back (its process, if it runs, started at it; not ready: the newer one
// again).
func (m *marketUI) rollback(name string) (string, error) {
	r, err := m.st.RollbackOf(name)
	if err != nil {
		return "", err
	}
	var p *procs
	if m.procs != nil {
		p = m.procs()
	}
	if p != nil && p.sup(name) != nil {
		err = p.UpgradePlugin(name, r.Path(), r.Swap, r.Back)
	} else {
		err = r.Swap()
	}
	if m.reload != nil {
		m.reload()
	}
	if err != nil {
		return "", err
	}
	all, _ := m.st.Installed()
	return fmt.Sprintf("%s rolled back to %s (%s)", name, all[name].Version, all[name].Identity()), nil
}

// dirOf: where the plugin's own plugin.yaml is: the one she loaded (her deployment's, the app's own), else installed.
func (m *marketUI) dirOf(name, installed string) string {
	if m.dir != nil {
		if d := m.dir(name); d != "" {
			return d
		}
	}
	return installed
}

// listing: one plugin on her Plugins card, whichever marketplaces list it.
type listing struct {
	name, pick string   // its name; the marketplace its card shows (installed from, else the official, else the first)
	from       []string // every marketplace listing it, sorted
}

// onePerName: each plugin name once (the user's Pixel, 2026-12-18: a test marketplace listing the same plugins made
// every plugin two cards). ids are name@marketplace, sorted. Installed from a marketplace that no longer lists it: no
// card (as before: its install from another would be refused).
func onePerName(ids []string, installed map[string]market.Installed, official func(string) bool) []listing {
	var out []listing
	for _, id := range ids {
		name, mk, _ := strings.Cut(id, "@")
		if len(out) == 0 || out[len(out)-1].name != name {
			out = append(out, listing{name: name})
		}
		l := &out[len(out)-1]
		l.from = append(l.from, mk)
	}
	kept := out[:0]
	for _, l := range out {
		in, ok := installed[l.name]
		switch {
		case ok:
			if !slices.Contains(l.from, in.Marketplace) {
				continue
			}
			l.pick = in.Marketplace
		default:
			l.pick = l.from[0]
			for _, mk := range l.from {
				if official(mk) {
					l.pick = mk
					break
				}
			}
		}
		kept = append(kept, l)
	}
	return kept
}

// View is the settings event's market.
func (m *marketUI) View() map[string]any {
	if m == nil {
		return nil
	}
	known, _ := m.st.Marketplaces()
	installed, _ := m.st.Installed()
	var mks []map[string]any
	for _, n := range sortedKeys(known) {
		mks = append(mks, map[string]any{"name": n, "from": known[n].From, "ref": known[n].Ref, "official": known[n].From == market.Official && known[n].Ref == "",
			"commit": shortCommit(known[n].Commit)})
	}
	states := map[string]PluginStatus{}
	if m.procs != nil {
		for _, st := range m.procs().Status() {
			states[st.Name] = st
		}
	}
	var ins []map[string]any
	for _, n := range sortedKeys(installed) {
		i := installed[n]
		in := map[string]any{"name": n, "marketplace": i.Marketplace, "version": i.Version, "commit": shortCommit(i.Commit), "ref": i.Ref,
			"identity": i.Identity()}
		if i.Previous != nil {
			in["previous"] = i.Previous.Version
		}
		if m.off != nil && m.off(n) {
			in["off"] = true
		}
		if st, ok := states[n]; ok { // its process (supervisor.go)
			in["state"], in["generation"] = st.State, st.Generation
			if st.Error != "" {
				in["error"] = st.Error
			}
		}
		ins = append(ins, in)
	}
	ids, all, _ := m.st.Available()
	var av []map[string]any
	for _, g := range onePerName(ids, installed, func(mk string) bool { return known[mk].From == market.Official && known[mk].Ref == "" }) {
		id := g.name + "@" + g.pick
		e := all[id]
		i, ok := installed[g.name]
		a := map[string]any{"id": id, "name": g.name, "marketplace": g.pick, "kind": e.Kind, "category": market.CategoryOf(e, m.dirOf(g.name, i.Path)), "version": e.Version,
			"description": e.Description, "builtin": e.Source.Kind == "builtin", "installed": ok && i.Marketplace == g.pick, "needs": e.Needs, "targets": market.TargetsOf(e, m.dirOf(g.name, i.Path)),
			"upgradable": e.Source.Kind == "builtin" && e.Source.Repo != ""} // a builtin whose data part installs from here
		if m.shipped[g.name] { // she ships it (her personality): installed with her, Off but no Uninstall; the store's is its upgrade
			a["shipped"], a["shipped_version"] = true, pluginVersion(m.listedElsewhere(g.name))
			if m.off != nil && m.off(g.name) {
				a["off"] = true
			}
		}
		if len(g.from) > 1 { // listed by several marketplaces: the others a choice on its card (plugin_install, or plugin_switch)
			var src []map[string]any
			for _, mk := range g.from {
				src = append(src, map[string]any{"marketplace": mk, "version": all[g.name+"@"+mk].Version,
					"official": known[mk].From == market.Official && known[mk].Ref == "", "installed": ok && i.Marketplace == mk})
			}
			a["sources"] = src
		}
		av = append(av, a)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v := map[string]any{"marketplaces": mks, "installed": ins, "available": av, "categories": m.st.Categories(), "restart": m.pending, "last": m.last, "has": m.has, "target": m.st.Target,
		"settings": settingsView(m.settingsNow())}
	if m.choice != nil {
		if c := m.choice(); c != "" {
			v["premises"] = c // several plugins bind her, none chosen: her Plugins card says it and how to choose
		}
	}
	if m.discovery != "" {
		if h := homeView(m.discovery); h != nil {
			v["home"] = h // the home's candidates for "what Nina may control" (the home-assistant plugin's exclude)
		}
	}
	return v
}

func sortedKeys[V any](mp map[string]V) []string {
	var out []string
	for k := range mp {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// follow: her plugins follow her (the user, 2026-12-19: "when we release pinned runtime and new version for Nina, the
// plugins should be upgraded automatically"). At her start, once her marketplaces are read again: each plugin installed
// from one moves to the version its listing offers for her ontology (market fit.go), and a retired one is replaced by
// what its listing names, then uninstalled. Each step is her store's own (Action): its old copy kept for a rollback, a
// failed one leaving what is installed, an image change starting her again. Nothing to change: nothing done, no restart.
func (m *marketUI) follow() []string {
	if m == nil || m.st == nil {
		return nil
	}
	installed, err := m.st.Installed()
	if err != nil || len(installed) == 0 {
		return nil
	}
	read := map[string]bool{}
	var done []string
	rerun := false
	for _, name := range sortedKeys(installed) {
		in := installed[name]
		if in.Marketplace == "" {
			continue
		}
		if !read[in.Marketplace] {
			read[in.Marketplace] = true
			if _, err := m.st.UpdateMarketplace(in.Marketplace); err != nil {
				log.Printf("plugins: follow: marketplace %s not read again (%v): her plugins as installed", in.Marketplace, err)
			}
		}
		e, ok := m.st.Listed(name, in.Marketplace)
		if !ok {
			continue
		}
		if e.Retired() {
			for _, r := range e.ReplacedBy {
				if _, here := installed[r]; here {
					continue
				}
				if _, err := m.Action("plugin_install", r+"@"+in.Marketplace); err != nil {
					log.Printf("plugins: follow: %s (in %s's place): %v", r, name, err)
				} else {
					done = append(done, "installed "+r)
				}
			}
			if _, err := m.Action("plugin_uninstall", name); err != nil {
				log.Printf("plugins: follow: %s retired, not uninstalled: %v", name, err)
			} else {
				done = append(done, "uninstalled "+name+" (retired)")
			}
			continue
		}
		fit, ok := e.For(m.st.Ontology)
		if !ok {
			log.Printf("plugins: follow: %s %s stays: no version listed for her ontology (%s)", name, in.Version, m.st.Ontology)
			continue
		}
		// what its listing pins for her, its version or its commit, is not what is installed (neither pinned: nothing to follow)
		moved := fit.Version != "" && fit.Version != in.Version
		if sha := fit.Source.SHA; sha != "" && (len(in.Commit) < len(sha) || in.Commit[:len(sha)] != sha) {
			moved = true
		}
		if !moved {
			continue
		}
		if _, err := m.Action("plugin_install", name+"@"+in.Marketplace); err != nil {
			log.Printf("plugins: follow: %s %s → %s: %v (the installed one stays)", name, in.Version, fit.Version, err)
			continue
		}
		now, _ := m.st.Installed()
		done = append(done, fmt.Sprintf("%s %s (%s) → %s (%s)", name, in.Version, shortCommit(in.Commit), now[name].Version, shortCommit(now[name].Commit)))
		if m.binder != nil {
			if running, _, _ := m.binder(); running == name {
				rerun = true // the image she runs moved (its commit, if not its version): an install of another keeps it
			}
		}
	}
	if len(done) > 0 {
		log.Printf("plugins: followed her: %s", strings.Join(done, "; "))
	}
	if rerun && m.restart != nil {
		log.Printf("plugins: the image she runs moved: she starts again, with it")
		m.restartSoon()
	}
	return done
}
