package market

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Categories are the branches of the tree her settings list the plugins in (the user, 2026-12-12: "divide them by
// categories … split in the tree"): persons (who stands in for her), skills (what she knows to do, by the place: home,
// office), services (what she reaches outside: google, messaging, information), management (what she runs: the home's
// devices, her machines). A category is branch or branch/group; the group is the plugin's own word (letters, digits, -).
var Categories = []string{"persons", "skills", "services", "management"}

// ValidCategory: c is one of her branches, alone or with one group.
func ValidCategory(c string) bool {
	branch, group, grouped := strings.Cut(c, "/")
	if grouped && !validName(group) {
		return false
	}
	for _, b := range Categories {
		if b == branch {
			return true
		}
	}
	return false
}

// CategoryOf is a plugin's category, the plugin's own word (the maintainer, 2026-12-12: "classification stay with plugin,
// not in the marketplace"): its plugin.yaml's, where it is loaded from (dir; "": not here). Its listing's copy only
// where its own is not known: not fetched yet, or a version from before categories. Then a persona's place. "" when none
// is valid: her screens list it under Other, never refuse it.
func CategoryOf(e Entry, dir string) string {
	var m struct {
		Category string `yaml:"category"`
	}
	if dir != "" {
		if b, err := os.ReadFile(filepath.Join(expand(dir), "plugin.yaml")); err == nil && yaml.Unmarshal(b, &m) == nil && ValidCategory(m.Category) {
			return m.Category
		}
	}
	if ValidCategory(e.Category) {
		return e.Category
	}
	if e.Kind == "persona" {
		return "persons"
	}
	return ""
}
