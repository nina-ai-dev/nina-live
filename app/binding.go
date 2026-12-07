package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	"github.com/nina-ai-dev/nina-live/core"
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
//	  composition: domains/composition.yaml   # the binding's complete runtime catalogue
//	  tasks: {plugins: [home-assistant, google-services, communication, tuya]}   # whose tools her tasks see
type Binds struct {
	Premises string `yaml:"premises"`
	Role     string `yaml:"role"`
	Called   string `yaml:"called"`
	// Everybody: the role a person asks as on these premises when nothing says who they are (owner | member | guest;
	// "": owner). An office names member: nobody owns it, and who says they are its administrator is taken at their word.
	Everybody string `yaml:"everybody"`
	// Greets: on these premises somebody coming in after nobody was there this long ("10m") is greeted, when her
	// rules say so (core/greet.go). "": nobody is.
	Greets      string `yaml:"greets"`
	Charter     string `yaml:"charter"`
	Map         string `yaml:"map"`
	Composition string `yaml:"composition"`
	Tasks       struct {
		Plugins []string `yaml:"plugins"`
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
	c.Home.Root = root
	c.Home.Composed = true
	c.Home.Packages = nil // the composition defines the package set
	if b.Map != "" && b.Map != "discover" {
		p := filepath.FromSlash(b.Map)
		if !filepath.IsLocal(p) {
			return fmt.Errorf("premises %s: map %q leaves the plugin", b.Premises, b.Map)
		}
		c.Home.Map, c.Home.Discover = filepath.Join(b.Dir, p), false
	}
	{
		p := filepath.Join(c.Home.Root, "domains", "ontology")
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			c.Home.Ontology = p
		}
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
		if hash := strings.TrimSpace(string(want)); hash == "" || image.Hash != hash {
			return fmt.Errorf("%w: image %s differs from the plugin's certified image %s", errUncertifiedImage, image.Hash, hash)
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
	cmd.Env = append(os.Environ(), "METIS_HOME="+domains)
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
	return b == nil || b.Composition == "" || b.Tasks.Plugins == nil || name == b.Plugin || slices.Contains(b.Tasks.Plugins, name)
}

func (b *binding) runtimePlugins(list []Plugin) []Plugin {
	return slices.DeleteFunc(slices.Clone(list), func(p Plugin) bool { return !b.allowsPlugin(p.Name) })
}

// binding is the active premises: the plugin that binds her, where it is, what it says.
type binding struct {
	Plugin string
	Dir    string
	Binds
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
	b, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return nil, err
	}
	var m struct {
		Binds *Binds `yaml:"binds"`
	}
	if err := yaml.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m.Binds != nil && m.Binds.Premises == "" {
		return nil, fmt.Errorf("binds: without premises")
	}
	if m.Binds != nil {
		switch m.Binds.Everybody {
		case "", "owner", "member", "guest":
		default:
			return nil, fmt.Errorf("binds: everybody %q is no person's role (owner, member, guest)", m.Binds.Everybody)
		}
	}
	if m.Binds != nil && m.Binds.Greets != "" {
		if d, err := time.ParseDuration(m.Binds.Greets); err != nil || d <= 0 {
			return nil, fmt.Errorf("binds: greets %q is no length of time", m.Binds.Greets)
		}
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
	for _, p := range listed {
		if p.Path == "" || off[p.Name] {
			continue
		}
		b, err := bindsOf(expand(p.Path))
		if err != nil {
			warn("plugins: %s: %v", p.Name, err)
			continue
		}
		if b != nil {
			all = append(all, binding{Plugin: p.Name, Dir: expand(p.Path), Binds: *b})
		}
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
	return nil, fmt.Errorf("several plugins bind her (%s): say which with role:", strings.Join(names, ", "))
}

// everybodyOf: the role a person asks as on the bound premises ("": the core's default, owner).
func everybodyOf(b *binding) string {
	if b == nil {
		return ""
	}
	return b.Everybody
}

// greetsOf: how long the bound premises must have been empty for an arrival to be greeted (0: nobody is).
func greetsOf(b *binding) time.Duration {
	if b == nil || b.Greets == "" {
		return 0
	}
	d, _ := time.ParseDuration(b.Greets)
	return d
}
