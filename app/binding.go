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
	"strings"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/market"
	"gopkg.in/yaml.v3"
)

var errUncertifiedImage = errors.New("the image is uncertified")

// What a plugin brings beside its tools (nina-narratives methodology/PREMISES-AND-ROLES.md, "One Nina, many skills"):
// its plugin.yaml's skill: block names its composition (a whole image that contains hers, until her runtime takes a
// package of several members) and its day's data. Nothing in her config chooses among them: the widest installed
// image runs (activeBinding). binds: is the older block of the same use, read until its plugins have moved; its
// premises, role and charter words go with them, and its gate on other plugins and their tools is gone (every
// installed plugin's tools are hers: her consent rules judge deeds).
//
//	skill:
//	  composition: domains/composition.yaml   # its image
//	  day: day.yaml                           # its day's data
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
}

// configureHome selects the catalogue before discovery or opening the rule engine.
func (b *binding) configureHome(c *Config) error {
	if b == nil || b.Composition == "" {
		return nil
	}
	path := filepath.FromSlash(b.Composition)
	domains := filepath.Dir(path)
	if !filepath.IsLocal(path) || filepath.Base(path) != "composition.yaml" || filepath.Base(domains) != "domains" {
		return fmt.Errorf("%s: composition %q must name a domains/composition.yaml inside its plugin", b.Plugin, b.Composition)
	}
	path, err := filepath.Abs(filepath.Join(b.Dir, path))
	if err != nil {
		return err
	}
	root := filepath.Dir(filepath.Dir(path))
	if _, err := core.Specialists(root); err != nil {
		return fmt.Errorf("%s: %w", b.Plugin, err)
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
			return fmt.Errorf("%s: map %q leaves the plugin", b.Plugin, b.Map)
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
		stdlog.Printf("%s: its plugin carries domains/ontology: not read, her own is (%s)", b.Plugin, c.Home.Ontology)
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
		return fmt.Errorf("%s: the composition has no readable image; build it with metisc in %s", b.Plugin, domains)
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
		return fmt.Errorf("%s: build the composition: %w\n%s", b.Plugin, err, output)
	}
	image, err := dagent.ReadComposition(domains)
	if err != nil {
		return fmt.Errorf("%s: %w", b.Plugin, err)
	}
	return verify(image)
}

func (b *binding) selectComposition(ctx context.Context, c *Config) error {
	if err := b.configureHome(c); err != nil {
		return err
	}
	return b.prepareImage(ctx, *c)
}

// binding is the installed plugin whose image and day she runs with, where it is, what it says.
type binding struct {
	Plugin string
	Dir    string
	Binds
	// members: its composition's members ("" composition: none). leftOut: the other installed plugins whose image
	// hers does not contain (two images of which neither contains the other cannot run together).
	members []string
	leftOut []string
}

// charterPath is its charter's file ("" none).
func (b *binding) charterPath() string {
	if b == nil || b.Charter == "" {
		return ""
	}
	return filepath.Join(b.Dir, filepath.FromSlash(b.Charter))
}

// bindsOf reads what a plugin brings: its skill: block, else its older binds: (nil: neither).
func bindsOf(dir string) (*Binds, error) {
	var m struct {
		Binds *Binds `yaml:"binds"`
		Skill *struct {
			Composition string `yaml:"composition"`
			Day         string `yaml:"day"`
		} `yaml:"skill"`
	}
	if err := market.Manifest(dir, &m); err != nil {
		return nil, err
	}
	if m.Skill != nil {
		// its home is the one her providers find (Home Assistant, Tuya, Prana): a skill carries no map of a place
		return &Binds{Composition: m.Skill.Composition, Day: m.Skill.Day, Map: "discover"}, nil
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

// activeBinding is the installed plugin (not turned off) whose image she runs: of those that bring a composition,
// the widest, the one whose members contain every other's (the office's skills contain the household's, which
// contain hers); nothing in her config chooses. Two images of which neither contains the other cannot run together:
// the one with more members runs (the first by name when equal) and the others are its leftOut, said on her Plugins
// card. With no image among them: the first by name of those that bring only data; with none, nil (her own image).
func activeBinding(listed []Plugin, off map[string]bool, warn func(string, ...any)) (*binding, error) {
	var images, plain []binding
	for _, p := range listed {
		if p.Path == "" || off[p.Name] {
			continue
		}
		b, err := bindsOf(expand(p.Path))
		if err != nil {
			warn("plugins: %s: %v", p.Name, err)
			continue
		}
		if b == nil {
			continue
		}
		one := binding{Plugin: p.Name, Dir: expand(p.Path), Binds: *b}
		if b.Composition == "" {
			plain = append(plain, one)
			continue
		}
		root := filepath.Dir(filepath.Dir(filepath.Join(one.Dir, filepath.FromSlash(b.Composition))))
		if one.members, err = core.Specialists(root); err != nil {
			// kept, with no member known: beside a readable image it is never the widest; alone it is the one she
			// would run, and her start says its image cannot be taken (New: home controls off, never another's rules
			// in its place unsaid)
			warn("plugins: %s: %v", p.Name, err)
		}
		images = append(images, one)
	}
	byName := func(a, b binding) int { return strings.Compare(a.Plugin, b.Plugin) }
	if len(images) == 0 {
		if len(plain) == 0 {
			return nil, nil
		}
		slices.SortFunc(plain, byName)
		return &plain[0], nil
	}
	slices.SortFunc(images, func(a, b binding) int {
		if d := len(b.members) - len(a.members); d != 0 {
			return d
		}
		return byName(a, b)
	})
	widest := images[0]
	for _, o := range images[1:] {
		if slices.ContainsFunc(o.members, func(m string) bool { return !slices.Contains(widest.members, m) }) {
			widest.leftOut = append(widest.leftOut, o.Plugin)
		}
	}
	return &widest, nil
}

// fallbackBinding: when the widest installed image cannot be taken (uncertified: another nina-core's, another
// ontology; missing or unreadable), the next widest that can, with her config as it set it; nil: none, her own image
// runs. A plugin an update left behind (office-worker 0.4.8 beside personality, 2026-12-19: the Pocket's radio refused)
// costs its own rules only, never hers and every other skill's.
// unusable: the plugins whose image was tried and could not be taken (her store's next-image check passes them by).
func fallbackBinding(ctx context.Context, c Config, listed []Plugin, off map[string]bool, failed string) (b *binding, set Config, unusable map[string]bool) {
	unusable = map[string]bool{failed: true}
	skip := map[string]bool{failed: true}
	for name, v := range off {
		skip[name] = v
	}
	for {
		b, err := activeBinding(listed, skip, func(string, ...any) {})
		if err != nil || b == nil || b.Composition == "" {
			return nil, c, unusable
		}
		try := c
		err = b.selectComposition(ctx, &try)
		if err == nil {
			return b, try, unusable
		}
		stdlog.Printf("%s: %v", b.Plugin, err)
		skip[b.Plugin], unusable[b.Plugin] = true, true
	}
}

// premisesChoice: what her screens say when two installed plugins each bring an image and neither contains the
// other's: which one she runs, and that the other's rules are left out until it is the one left on. "": nothing to say.
func premisesChoice(listed []Plugin, off map[string]bool) string {
	b, _ := activeBinding(listed, off, func(string, ...any) {})
	if b == nil || len(b.leftOut) == 0 {
		return ""
	}
	return fmt.Sprintf("%s and %s each bring a whole set of rules, and neither contains the other's: she runs %s's. Turn %s off to run another's.",
		b.Plugin, strings.Join(b.leftOut, ", "), b.Plugin, b.Plugin)
}

// premisesChoiceNow: premisesChoice as her next start would find her plugins: what is listed and installed now, less
// what the person turned off.
func premisesChoiceNow(c Config) string {
	now, _ := pluginList(c)
	off := map[string]bool{}
	if st := storeOf(c); st != nil {
		off, _ = st.Disabled()
	}
	return premisesChoice(now, off)
}

// nextBinding: the plugin whose image her next start would run, as her plugins are now, and what it is called there
// (its older premises word, else its own name); "", "": none. unusable: images her start could not take.
func nextBinding(c Config, unusable map[string]bool) (plugin, premises string) {
	now, _ := pluginList(c)
	off := map[string]bool{}
	if st := storeOf(c); st != nil {
		off, _ = st.Disabled()
	}
	if off == nil {
		off = map[string]bool{}
	}
	for name := range unusable { // an image her start could not take: not her next either, unless it changes
		off[name] = true
	}
	b, err := activeBinding(now, off, func(string, ...any) {})
	if err != nil || b == nil {
		return "", ""
	}
	return b.Plugin, firstOf(b.Premises, b.Plugin)
}

// Premises is what the bound plugin's own files say of who asks there and of its day, as far as she reads them.
type Premises struct {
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
	// its principals (who asks, with what standing) are not read: the person speaking is the authority (the maintainer,
	// 2026-12-19; nina-narratives methodology/PREMISES-AND-ROLES.md)
	var err error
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

// ownMap is a premises' map until her home's providers have discovered one (the maintainer, 2026-12-13: a home's map
// is the household's, an office's is the office's): the one its binding names (fallback_map), else the plugin's only
// world/*.map.json. With none, or several and none named, an empty map beside her log, said in the log: no rooms and
// no devices until they are discovered, never the house's.
func (b *binding) ownMap(c *Config) (string, error) {
	if b.FallbackMap != "" {
		p := filepath.FromSlash(b.FallbackMap)
		if !filepath.IsLocal(p) {
			return "", fmt.Errorf("%s: fallback_map %q leaves the plugin", b.Plugin, b.FallbackMap)
		}
		p = filepath.Join(b.Dir, p)
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s: fallback_map: %w", b.Plugin, err)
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
	stdlog.Printf("%s: %s: no map until her home's providers discover one", b.Plugin, why)
	return empty, nil
}
