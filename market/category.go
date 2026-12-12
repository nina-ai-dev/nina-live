package market

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// The tree her settings list the plugins in (the maintainer, 2026-12-12: "the category enumeration should stay with
// marketplace, but actual tag should be in plugin"): a marketplace's listing says which categories there are
// (categories), a plugin says which is its own (its plugin.yaml's category: branch or branch/group, "skills/home").
// Nothing of either is written here.

// Category is one branch of the tree, with its groups (a group has no groups of its own).
type Category struct {
	Name        string     `json:"name"`
	Title       string     `json:"title,omitempty"`
	Description string     `json:"description,omitempty"`
	Groups      []Category `json:"groups,omitempty"`
}

// Categories are the added marketplaces' categories as one tree: the official one's first, in its order, then what the
// others add (a branch or a group of a name already there is the first's).
func (s *Store) Categories() []Category {
	known, err := s.Marketplaces()
	if err != nil {
		return nil
	}
	var first, rest []Category
	var names []string
	for n := range known {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, k := range names {
		m, err := Read(known[k].Dir)
		if err != nil {
			continue
		}
		if from, ok := gitHub(known[k].From); ok && from == Official && known[k].Ref == "" {
			first = m.Categories
		} else {
			rest = append(rest, m.Categories...)
		}
	}
	return merge(nil, append(append([]Category{}, first...), rest...))
}

func merge(to, from []Category) []Category {
next:
	for _, c := range from {
		if !validName(c.Name) {
			continue
		}
		for i := range to {
			if to[i].Name == c.Name {
				to[i].Groups = merge(to[i].Groups, c.Groups)
				continue next
			}
		}
		c.Groups = merge(nil, c.Groups)
		to = append(to, c)
	}
	return to
}

// validTag: branch or branch/group, each a name. Whether a marketplace lists it is her screens' to see (else: Other).
func validTag(c string) bool {
	branch, group, grouped := strings.Cut(c, "/")
	return validName(branch) && (!grouped || validName(group))
}

// CategoryOf is a plugin's tag: its plugin.yaml's, where it is loaded from (dir; "": not here). Its listing's copy only
// where its own is not known: not fetched yet, or a version from before categories. "": none, she lists it under Other.
func CategoryOf(e Entry, dir string) string {
	var m struct {
		Category string `yaml:"category"`
	}
	if dir != "" {
		if b, err := os.ReadFile(filepath.Join(expand(dir), "plugin.yaml")); err == nil && yaml.Unmarshal(b, &m) == nil && validTag(m.Category) {
			return m.Category
		}
	}
	if validTag(e.Category) {
		return e.Category
	}
	return ""
}
