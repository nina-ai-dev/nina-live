package core

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// herPort: her own port's rows (nina-narratives ontology/port/her.llp, written to her.rows by ontology/ports.py): what
// her host reads of her words (again_after's spans, shows_within's, her nameless members), never from her sources
// (s-30d5fdc4 X2). Read once.
type herPort struct {
	once sync.Once
	rows ontolink.Rows
}

// herRows: her port's rows; none when her ontology has no such port (her host then reads none of these words).
func (k *Core) herRows() ontolink.Rows {
	k.her.once.Do(func() {
		o := ontologyOf(k.Cfg)
		if o == "" {
			return
		}
		b, err := os.ReadFile(filepath.Join(o, "port", "her.rows"))
		if err != nil {
			return
		}
		r, err := ontolink.ReadRows(string(b))
		if err != nil {
			if k.Log != nil {
				k.Log.Diagnostic(k.Cfg.Now(), "core", "her port", err.Error())
			}
			return
		}
		k.her.rows = r
	})
	return k.her.rows
}
