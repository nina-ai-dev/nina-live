package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdlog "log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/market"
	"github.com/nina-ai-dev/nina-live/tasks"
	"gopkg.in/yaml.v3"
)

var errUncertifiedImage = errors.New("the premises image is uncertified")

// A plugin binds her to premises (subject premises-binding; design PREMISES-AND-ROLES.md): its plugin.yaml's binds:
// block says what place and role it gives her and where its parts are. One premises per machine in this release: the
// config's role: (house, office) names it; with no role, the only installed plugin that binds; with none, she is
// premise-free (her own defaults, prompts/premises.md).
//
//	binds:
//	  premises: house                 # what she is bound to (the config's role:)
//	  role: housekeeper               # her own rules' and charter's word for it (office: community-organizer)
//	  called: housekeeper             # the word to people (office: communication assistant)
//	  charter: charter/house.md       # the slots of her core charter (app/charter.go), for both persona and voice
//	  map: discover                   # discover: the plugin's process finds it; a file: fixed (world/office.map.json)
//	  fallback_map: world/office.map.json   # with discover, until one is discovered ("": its only world/*.map.json)
//	  composition: domains/composition.yaml   # the binding's complete runtime catalogue
//	  tasks: {plugins: [home-assistant, google-services, communication, tuya]}   # whose tools her tasks see
//	  tasks: {plugins: [google-services, tuya], refuse: [tuya_control]}           # an admitted plugin's tool kept from her
type Binds struct {
	Premises string `yaml:"premises"`
	Role     string `yaml:"role"`
	Called   string `yaml:"called"`
	// Principals: who asks on these premises and with what standing (principals.yaml); Day: its day (day.yaml).
	// Files of the plugin, read by premisesOf.
	Principals string `yaml:"principals"`
	Day        string `yaml:"day"`
	Charter    string `yaml:"charter"`
	Map        string `yaml:"map"`
	// FallbackMap: with map: discover, the plugin's map read until her home's providers have discovered one (a file
	// of the plugin); "" its only world/*.map.json
	FallbackMap string `yaml:"fallback_map"`
	Composition string `yaml:"composition"`
	Tasks       struct {
		Plugins []string `yaml:"plugins"`
		// Refuse: tools, by name, these premises keep from her though their plugin is admitted (the office: tuya's
		// readings are hers, its tuya_control, a light's or a switch's deed, is not), wherever a plugin's tools reach
		// her: her voice's and her tasks' (Backends.Tools, TaskTools), her plugins' processes and modules (the MCP Nina
		// serves for a module), the raw MCP servers. Her home's own (nina_home_*: her rules', never her tasks') are not
		// tools of hers and are not touched.
		Refuse []string `yaml:"refuse"`
	} `yaml:"tasks"`
}

// configureHome selects the catalogue before discovery or opening the rule engine.
func (b *binding) configureHome(c *Config) error {
	if b == nil || b.Composition == "" {
		return nil
	}
	path := filepath.FromSlash(b.Composition)
	domains := filepath.Dir(path)
	if !filepath.IsLocal(path) || filepath.Base(path) != "composition.yaml" || filepath.Base(domains) != "domains" {
		return fmt.Errorf("premises %s: composition %q must name a domains/composition.yaml inside its plugin", b.Premises, b.Composition)
	}
	path, err := filepath.Abs(filepath.Join(b.Dir, path))
	if err != nil {
		return err
	}
	root := filepath.Dir(filepath.Dir(path))
	if _, err := core.Specialists(root); err != nil {
		return fmt.Errorf("premises %s: %w", b.Premises, err)
	}
	if c.Home.Catalog == "" {
		c.Home.Catalog = c.Home.Root
	}
	c.Home.Root = root
	c.Home.Composed = true
	c.Home.Packages = nil    // the composition defines the package set
	if b.Map == "discover" { // on top of the home: its providers find the map, as in a house
		c.Home.Map, c.Home.Discover = "", true
		fallback, err := b.ownMap(c)
		if err != nil {
			return err
		}
		c.Home.Fallback = fallback
	} else if b.Map != "" {
		p := filepath.FromSlash(b.Map)
		if !filepath.IsLocal(p) {
			return fmt.Errorf("premises %s: map %q leaves the plugin", b.Premises, b.Map)
		}
		c.Home.Map, c.Home.Discover = filepath.Join(b.Dir, p), false
	}
	// her ontology is hers: the house catalog's, never a copy a premises' plugin carries (the user, 2026-12-15: "office's
	// ontology copy - eliminated, treated as bug"; office-worker 0.4.8's copy lacked A12's agency, and every yes in the
	// office was refused by her director). The premises' image is checked against it (prepareImage: sameOntology).
	if c.Home.Ontology == "" {
		c.Home.Ontology = core.OntologyOf(c.Home.Catalog)
	}
	if st, err := os.Stat(filepath.Join(root, "domains", "ontology")); err == nil && st.IsDir() {
		stdlog.Printf("premises %s: its plugin carries domains/ontology: not read, her own is (%s)", b.Premises, c.Home.Ontology)
	}
	return nil
}

// certifiedAs: the line of a premises' image.golden that certifies the image hash ("<hash>" or "<hash> nina-core
// <version>": the nina-core whose ontology it was built and certified with; one line for each, the user's "pin per
// nina-core", 2026-12-15), and whether one does. Blank lines and # comments are no certificate.
func certifiedAs(golden, hash string) (string, bool) {
	for _, l := range strings.Split(golden, "\n") {
		l = strings.TrimSpace(l)
		if f := strings.Fields(l); len(f) > 0 && !strings.HasPrefix(l, "#") && f[0] == hash {
			return l, true
		}
	}
	return "", false
}

// ontologyKeys: the key of each ontology unit an image's lock records (metisc's unit_key: the unit's text as parsed,
// whatever its path), by its path under ontology/.
func ontologyKeys(imageDir string) (map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(imageDir, "image.lock"))
	if err != nil {
		return nil, err
	}
	var lock struct {
		Members map[string]struct {
			Includes []struct {
				Path string `json:"path"`
				Key  string `json:"key"`
			} `json:"includes"`
		} `json:"members"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("%s/image.lock: %w", imageDir, err)
	}
	out := map[string]string{}
	for _, m := range lock.Members {
		for _, inc := range m.Includes {
			if i := strings.LastIndex(inc.Path, "/ontology/"); i >= 0 {
				out[inc.Path[i+len("/ontology/"):]] = inc.Key
			}
		}
	}
	return out, nil
}

// sameOntology: nil when every ontology unit of a premises' image is hers, unit for unit, as her own catalog's image
// has it. A machine running nina-core has no compiler, so the premises' image ships built; this is what keeps it
// from running rules of another ontology than hers (a stale copy). Her image with no ontology recorded, or none: an
// error, never a pass.
func sameOntology(premises *dagent.Composition, catalog string) error {
	mine, err := dagent.ReadComposition(filepath.Join(catalog, "domains"))
	if err != nil {
		return fmt.Errorf("her own image, to check the premises' ontology against: %w", err)
	}
	hers, err := ontologyKeys(mine.Dir)
	if err != nil || len(hers) == 0 {
		return fmt.Errorf("her own image %s records no ontology to check the premises' against (%v)", mine.Hash, err)
	}
	theirs, err := ontologyKeys(premises.Dir)
	if err != nil {
		return err
	}
	if len(theirs) == 0 {
		return fmt.Errorf("image %s records no ontology", premises.Hash)
	}
	var differ []string
	for unit, key := range theirs {
		if hers[unit] != key {
			differ = append(differ, unit)
		}
	}
	if len(differ) > 0 {
		slices.Sort(differ)
		if len(differ) > 4 {
			differ = append(differ[:4], fmt.Sprintf("and %d more", len(differ)-4))
		}
		return fmt.Errorf("image %s was built with another ontology than hers (%s)", premises.Hash, strings.Join(differ, ", "))
	}
	return nil
}

func (b *binding) prepareImage(ctx context.Context, c Config) error {
	if b == nil || b.Composition == "" {
		return nil
	}
	domains := filepath.Join(c.Home.Root, "domains")
	verify := func(image *dagent.Composition) error {
		want, err := os.ReadFile(filepath.Join(domains, "image.golden"))
		if err != nil {
			return fmt.Errorf("%w: %w", errUncertifiedImage, err)
		}
		as, ok := certifiedAs(string(want), image.Hash)
		if !ok {
			return fmt.Errorf("%w: image %s differs from the plugin's certified images (%s)", errUncertifiedImage, image.Hash,
				strings.Join(strings.Fields(strings.ReplaceAll(string(want), "\n", ";")), " "))
		}
		if err := sameOntology(image, c.Home.Catalog); err != nil {
			return fmt.Errorf("%w: %w; it is certified as %q: this plugin is for that nina-core", errUncertifiedImage, err, as)
		}
		return nil
	}
	if image, err := dagent.ReadComposition(domains); err == nil {
		return verify(image)
	}
	compiler := firstOf(expand(c.Home.Metisc), os.Getenv("METISC"))
	if compiler == "" {
		return fmt.Errorf("premises %s: the composition has no readable image; build it with metisc in %s", b.Premises, domains)
	}
	cmd := exec.CommandContext(ctx, compiler, "build", ".")
	cmd.Dir = domains
	// its rules include her ontology as ontology/ontology.llp, found under METIS_HOME: hers, never a copy of its own
	home := domains
	if c.Home.Ontology != "" {
		home = filepath.Dir(c.Home.Ontology)
	}
	cmd.Env = append(os.Environ(), "METIS_HOME="+home)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("premises %s: build the composition: %w\n%s", b.Premises, err, output)
	}
	image, err := dagent.ReadComposition(domains)
	if err != nil {
		return fmt.Errorf("premises %s: %w", b.Premises, err)
	}
	return verify(image)
}

func (b *binding) selectComposition(ctx context.Context, c *Config) error {
	if err := b.configureHome(c); err != nil {
		return err
	}
	return b.prepareImage(ctx, *c)
}

func (b *binding) allowsPlugin(name string) bool {
	return b == nil || b.Composition == "" || b.Tasks.Plugins == nil || name == b.Plugin || slices.Contains(b.Tasks.Plugins, name) ||
		b.onHome && slices.Contains(b.homes, name) || slices.Contains(b.personas, name)
}

func (b *binding) runtimePlugins(list []Plugin) []Plugin {
	return slices.DeleteFunc(slices.Clone(list), func(p Plugin) bool { return !b.allowsPlugin(p.Name) })
}

// refused names the installed plugins its premises do not admit (its tasks.plugins), so the log says why each is not
// started (pero, 2026-12-08: the office's tuya plugin vanished from the log once office-worker bound her there).
func (b *binding) refused(list []Plugin) []string {
	var out []string
	for _, p := range list {
		if !b.allowsPlugin(p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}

// refusesTool: a tool, by name, its premises keep from her (binds: tasks: refuse), whichever plugin gives it.
func (b *binding) refusesTool(name string) bool {
	return b != nil && slices.Contains(b.Tasks.Refuse, name)
}

// admitsTool: a deployment's or a linked plugin's tool reaches her here: its plugin (its Domain) admitted and the tool
// not refused.
func (b *binding) admitsTool(t tasks.Tool) bool {
	return b.allowsPlugin(t.Domain) && !b.refusesTool(t.Name)
}

// admitted: the tools of a list that are not refused here (her voice's and tasks' tools, her plugins' processes' and
// modules' (whose Domain is not their plugin's name), the raw MCP servers').
func (b *binding) admitted(ts []tasks.Tool) []tasks.Tool {
	return slices.DeleteFunc(slices.Clone(ts), func(t tasks.Tool) bool { return b.refusesTool(t.Name) })
}

// taskCatalog: her plugins' tools for a task starting now, as her premises admit them (plugin, then tool).
func (b *binding) taskCatalog(p *procs) []tasks.Tool {
	return b.admitted(append(p.toolsFor(b.allowsPlugin), p.chatTools()...)) // chat_read: her channels' (channels.go)
}

// refusedTools says each tool its premises refuse, once at her start, with the admitted plugins whose plugin.yaml
// declares it (a module's tools; a process lists its own only when it runs): her log's line beside a plugin's "not
// started", so a tool missing from her tasks is never a mystery.
func (b *binding) refusedTools(listed []Plugin) []string {
	if b == nil {
		return nil
	}
	var out []string
	for _, name := range b.Tasks.Refuse {
		var by []string
		for _, p := range listed {
			if p.Path == "" || !b.allowsPlugin(p.Name) {
				continue
			}
			proc, _, ok, _ := pluginProcess(expand(p.Path))
			if !ok {
				continue
			}
			for _, t := range proc.Tools {
				if t.Name == name {
					by = append(by, p.Name)
				}
			}
		}
		of := "no admitted plugin declares it"
		if len(by) > 0 {
			of = "plugin " + strings.Join(by, ", ")
		}
		out = append(out, fmt.Sprintf("tool %s (%s): not given to her: the premises %s (%s) refuse it (its binds: tasks: refuse)", name, of, b.Premises, b.Plugin))
	}
	return out
}

// binding is the active premises: the plugin that binds her, where it is, what it says.
type binding struct {
	Plugin string
	Dir    string
	Binds
	// onHome: its composition sits on top of the home (the maintainer, 2026-12-09: Office Worker on top of Home, the
	// two orthogonal): it includes the home's interface (iface/home.llp), so sensing and devices are the home's skills
	// there as in a house. homes: the installed plugins that provide her home (home: true). Such premises admit them
	// whatever their tasks.plugins says: the home's providers are the home's, not the role's to list.
	onHome bool
	homes  []string
	// personas: the installed plugins that are a persona (kind: persona): who she is to the people there, a look, a
	// voice and a manner, no tool and no device. Any premises admit them (the maintainer, 2026-12-10: pero's office
	// turned Juliette and Teodor away, not being among its tasks' plugins).
	personas []string
}

// compositionOnHome: a binding's composition includes the home's interface.
func compositionOnHome(dir, composition string) bool {
	if composition == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(composition)))
	if err != nil {
		return false
	}
	var c struct {
		Interfaces []string `yaml:"interfaces"`
	}
	return yaml.Unmarshal(raw, &c) == nil && slices.Contains(c.Interfaces, "iface/home.llp")
}

// charterPath is its charter's file ("" none).
func (b *binding) charterPath() string {
	if b == nil || b.Charter == "" {
		return ""
	}
	return filepath.Join(b.Dir, filepath.FromSlash(b.Charter))
}

// bindsOf reads a plugin's binds: (nil: it binds her to nothing).
func bindsOf(dir string) (*Binds, error) {
	var m struct {
		Binds *Binds `yaml:"binds"`
	}
	if err := market.Manifest(dir, &m); err != nil {
		return nil, err
	}
	if m.Binds != nil && m.Binds.Premises == "" {
		return nil, fmt.Errorf("binds: without premises")
	}
	if m.Binds != nil && m.Binds.Charter != "" {
		if c := filepath.Clean(filepath.FromSlash(m.Binds.Charter)); filepath.IsAbs(c) || strings.HasPrefix(c, "..") {
			return nil, fmt.Errorf("binds: charter %q leaves the plugin", m.Binds.Charter)
		}
	}
	return m.Binds, nil
}

// activeBinding is her premises: the listed plugin (not turned off) binding the config's role; with no role, the only
// one that binds. nil: premise-free. A role no plugin binds is an error (the machine says what it is).
func activeBinding(role string, listed []Plugin, off map[string]bool, warn func(string, ...any)) (*binding, error) {
	var all []binding
	var homes, personas []string
	for _, p := range listed {
		if p.Path == "" || off[p.Name] {
			continue
		}
		if proc, _, ok, _ := pluginProcess(expand(p.Path)); ok && proc.Home {
			homes = append(homes, p.Name)
		}
		if pluginKind(expand(p.Path)) == "persona" {
			personas = append(personas, p.Name)
		}
		b, err := bindsOf(expand(p.Path))
		if err != nil {
			warn("plugins: %s: %v", p.Name, err)
			continue
		}
		if b != nil {
			all = append(all, binding{Plugin: p.Name, Dir: expand(p.Path), Binds: *b, onHome: compositionOnHome(expand(p.Path), b.Composition)})
		}
	}
	for i := range all {
		all[i].homes, all[i].personas = homes, personas
	}
	if role != "" {
		for i := range all {
			if all[i].Premises == role {
				return &all[i], nil
			}
		}
		return nil, fmt.Errorf("role %s: no plugin binds her to it (installed and on)", role)
	}
	switch len(all) {
	case 0:
		return nil, nil
	case 1:
		return &all[0], nil
	}
	var names []string
	for _, b := range all {
		names = append(names, b.Plugin+" ("+b.Premises+")")
	}
	sort.Strings(names)
	return nil, &severalBind{names: names}
}

// severalBind: more than one plugin binds her and her config names no role, so she is bound to none of them.
type severalBind struct{ names []string } // each "plugin (premises)"

func (e *severalBind) Error() string {
	return fmt.Sprintf("several plugins bind her (%s): say which with role:", strings.Join(e.names, ", "))
}

// premisesChoice: what her screens say when several plugins bind her and none is chosen. She runs premise-free then,
// and only her log said so (Nina Pocket with household and office-worker both installed, 2026-12-12: "the install
// says nothing"): which they are, and how to choose, in a way the person has on every machine (a plugin turned off
// binds nothing; a deployment may name the role in her config instead). "": nothing to choose.
func premisesChoice(role string, listed []Plugin, off map[string]bool) string {
	_, err := activeBinding(role, listed, off, func(string, ...any) {})
	var s *severalBind
	if !errors.As(err, &s) {
		return ""
	}
	names := strings.Join(s.names[:len(s.names)-1], ", ") + " and " + s.names[len(s.names)-1]
	return names + " each bind her to a place, so she is bound to none of them. Turn off the ones that are not her place: she takes the one left at her next start."
}

// premisesChoiceNow: premisesChoice as her next start would find her plugins: what is listed and installed now, less
// what the person turned off.
func premisesChoiceNow(c Config) string {
	now, _ := pluginList(c)
	off := map[string]bool{}
	if st := storeOf(c); st != nil {
		off, _ = st.Disabled()
	}
	return premisesChoice(c.Role, now, off)
}

// nextBinding: the plugin that binds her at her next start and the premises it binds her to, as her plugins are now
// ("", "": none would, or several and none chosen).
func nextBinding(c Config) (plugin, premises string) {
	now, _ := pluginList(c)
	off := map[string]bool{}
	if st := storeOf(c); st != nil {
		off, _ = st.Disabled()
	}
	b, err := activeBinding(c.Role, now, off, func(string, ...any) {})
	if err != nil || b == nil {
		return "", ""
	}
	return b.Plugin, b.Premises
}

// Premises is what the bound plugin's own files say of who asks there and of its day, as far as she reads them.
type Premises struct {
	// Everybody: the standing of a person nothing identifies ("": the owner's, as at home).
	Everybody string
	// Trusted: the standing of a person who says they have the role taken on trust ("": no role is).
	Trusted string
	// GreetAfter: somebody coming in after nobody was there this long is greeted (0: nobody is).
	GreetAfter time.Duration
	// SmallTalkAfter: somebody greeted who is still here this long later, nobody speaking, may hear a remark (0: no).
	SmallTalkAfter time.Duration
	// QuietFrom, QuietTo: quiet is asked between these times of day ("HH:MM"; "": never).
	QuietFrom, QuietTo string
}

// premisesOf reads the binding's principals and day. A file it does not name, or a key a file does not have, leaves
// her default; a file it names and cannot be read, or a value that makes no sense, is an error.
//
//	principals.yaml   roles: {NAME: {standing: owner|member|guest}}
//	                  unidentified: NAME     the role of a person nothing identifies
//	                  on_trust: NAME         the role a person has by saying so ("I am the administrator")
//	day.yaml          arrivals: {greet_after: 10m, small_talk_after: 2m}
//	                  quiet: {from: T, to: T}    T: "HH:MM", or a name under routines:
func premisesOf(b *binding) (Premises, error) {
	var out Premises
	if b == nil {
		return out, nil
	}
	read := func(rel string, into any) error {
		if rel == "" {
			return nil
		}
		c := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(c) || strings.HasPrefix(c, "..") {
			return fmt.Errorf("binds: %q leaves the plugin", rel)
		}
		raw, err := os.ReadFile(filepath.Join(b.Dir, c))
		if err != nil {
			return err
		}
		return yaml.Unmarshal(raw, into)
	}
	var who struct {
		Roles map[string]struct {
			Standing string `yaml:"standing"`
		} `yaml:"roles"`
		Unidentified string `yaml:"unidentified"`
		OnTrust      string `yaml:"on_trust"`
	}
	if err := read(b.Principals, &who); err != nil {
		return out, fmt.Errorf("principals: %w", err)
	}
	standing := func(key, role string) (string, error) {
		if role == "" {
			return "", nil
		}
		switch s := who.Roles[role].Standing; s {
		case "owner", "member", "guest":
			return s, nil
		default:
			return "", fmt.Errorf("principals: %s: %s has no standing of a person (owner, member, guest)", key, role)
		}
	}
	var err error
	if out.Everybody, err = standing("unidentified", who.Unidentified); err != nil {
		return out, err
	}
	if out.Trusted, err = standing("on_trust", who.OnTrust); err != nil {
		return out, err
	}
	var day struct {
		Routines map[string]string `yaml:"routines"`
		Arrivals yaml.Node         `yaml:"arrivals"`
		Quiet    yaml.Node         `yaml:"quiet"`
	}
	if err := read(b.Day, &day); err != nil {
		return out, fmt.Errorf("day: %w", err)
	}
	var arrivals struct {
		GreetAfter     string `yaml:"greet_after"`
		SmallTalkAfter string `yaml:"small_talk_after"`
	}
	if day.Arrivals.Kind == yaml.MappingNode {
		if err := day.Arrivals.Decode(&arrivals); err != nil {
			return out, fmt.Errorf("day: arrivals: %w", err)
		}
	}
	if arrivals.GreetAfter != "" {
		if out.GreetAfter, err = time.ParseDuration(arrivals.GreetAfter); err != nil || out.GreetAfter <= 0 {
			return out, fmt.Errorf("day: arrivals: greet_after %q is no length of time", arrivals.GreetAfter)
		}
	}
	if arrivals.SmallTalkAfter != "" {
		if out.SmallTalkAfter, err = time.ParseDuration(arrivals.SmallTalkAfter); err != nil || out.SmallTalkAfter <= 0 {
			return out, fmt.Errorf("day: arrivals: small_talk_after %q is no length of time", arrivals.SmallTalkAfter)
		}
	}
	var quiet struct{ From, To string }
	if day.Quiet.Kind == yaml.MappingNode {
		if err := day.Quiet.Decode(&quiet); err != nil {
			return out, fmt.Errorf("day: quiet: %w", err)
		}
	}
	at := func(t string) (string, error) {
		if r, ok := day.Routines[t]; ok {
			t = r
		}
		if _, err := time.Parse("15:04", t); err != nil {
			return "", fmt.Errorf("day: quiet: %q is no time of day", t)
		}
		return t, nil
	}
	if quiet.From != "" || quiet.To != "" {
		if out.QuietFrom, err = at(quiet.From); err != nil {
			return out, err
		}
		if out.QuietTo, err = at(quiet.To); err != nil {
			return out, err
		}
	}
	return out, nil
}

// quietAt: is NOW (the world's time) inside the day's quiet hours (which may pass midnight).
func (p Premises) quietAt(now float64) bool {
	if p.QuietFrom == "" {
		return false
	}
	t := time.Unix(int64(now), 0).Format("15:04")
	if p.QuietFrom <= p.QuietTo {
		return t >= p.QuietFrom && t < p.QuietTo
	}
	return t >= p.QuietFrom || t < p.QuietTo
}

// pluginKind: the kind its plugin.yaml says ("" when it cannot be read).
func pluginKind(root string) string {
	var m struct {
		Kind string `yaml:"kind"`
	}
	if market.Manifest(root, &m) != nil {
		return ""
	}
	return strings.TrimSpace(m.Kind)
}

// ownMap is a premises' map until her home's providers have discovered one (the maintainer, 2026-12-13: a home's map
// is the household's, an office's is the office's): the one its binding names (fallback_map), else the plugin's only
// world/*.map.json. With none, or several and none named, an empty map beside her log, said in the log: no rooms and
// no devices until they are discovered, never the house's.
func (b *binding) ownMap(c *Config) (string, error) {
	if b.FallbackMap != "" {
		p := filepath.FromSlash(b.FallbackMap)
		if !filepath.IsLocal(p) {
			return "", fmt.Errorf("premises %s: fallback_map %q leaves the plugin", b.Premises, b.FallbackMap)
		}
		p = filepath.Join(b.Dir, p)
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("premises %s: fallback_map: %w", b.Premises, err)
		}
		return p, nil
	}
	maps, _ := filepath.Glob(filepath.Join(b.Dir, "world", "*.map.json"))
	if len(maps) == 1 {
		return maps[0], nil
	}
	why := "its plugin ships no map (world/*.map.json)"
	if len(maps) > 1 {
		why = fmt.Sprintf("its plugin ships %d maps (world/*.map.json) and its binds: names none (fallback_map)", len(maps))
	}
	empty := filepath.Join(filepath.Dir(Expand(c.Log)), "premises.empty.map.json")
	if err := os.MkdirAll(filepath.Dir(empty), 0o755); err != nil {
		return "", err
	}
	if err := writeIfChanged(empty, []byte("{}\n")); err != nil {
		return "", err
	}
	stdlog.Printf("premises %s: %s: no map until her home's providers discover one", b.Premises, why)
	return empty, nil
}
