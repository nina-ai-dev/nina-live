package core

// Where a unit of her ontology is (nina-narratives ontology/units.py): at the ontology's root (classes: the tree her
// image compiles) or one group down (behavior/qualities, behavior/plan, policy/security), found by its own
// NAME/NAME.llp. An ontology laid out before the groups (a plugin's copy, an older checkout) is read the same way.

import (
	"os"
	"path/filepath"
)

// unitDir: the unit's directory (the root's NAME when there is no such unit, as before).
func unitDir(ontology, name string) string {
	at := filepath.Join(ontology, name)
	if _, err := os.Stat(filepath.Join(at, name+".llp")); err == nil {
		return at
	}
	if hits, _ := filepath.Glob(filepath.Join(ontology, "*", name, name+".llp")); len(hits) > 0 {
		return filepath.Dir(hits[0])
	}
	return at
}
