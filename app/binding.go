package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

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
//	  tasks: {plugins: [home-assistant, google-services, communication, tuya]}   # whose tools her tasks see
//	  # to come (work 4b, 5, 6): composition, principals, day, initiative, escalate
type Binds struct {
	Premises string `yaml:"premises"`
	Role     string `yaml:"role"`
	Called   string `yaml:"called"`
	Charter  string `yaml:"charter"`
	Map      string `yaml:"map"`
	Tasks    struct {
		Plugins []string `yaml:"plugins"`
	} `yaml:"tasks"`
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
