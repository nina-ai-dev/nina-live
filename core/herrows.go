package core

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// herPort: her own port's rows (nina-narratives ontology/port/her.llp, written to her.rows by ontology/ports.py): what
// her host reads of her words (again_after's spans, shows_within's, her nameless members, her values), never from her sources
// (s-30d5fdc4 X2). Read once.
type herPort struct {
	once sync.Once
	rows ontolink.Rows
	vals herValues
}

// herValues: her words' values, as her port states them (s-30d5fdc4 X3): the level she brings a quality to (fair), the
// sphere a person's word is of when it names none (here), and what a bent word says of a level (her pursuit's lacks
// and past). Her host compares with these, never with words of its own. Without her port all are empty: no level is
// then the right one, and no bent says anything.
type herValues struct {
	fair, here string
	lacks      map[string]string // bent → the level wanting it so says it is now (more → low)
	past       map[string]string // bent → the level at which it is beyond where she brings it (more → high)
	opens      map[string]bool   // her marks that say a wish's pursuit has looked already (its quality first)
}

// opposite: two levels on either side of the right one (each a level some bent lacks).
func (v herValues) opposite(a, b string) bool {
	return a != b && v.lacked(a) && v.lacked(b)
}

func (v herValues) lacked(l string) bool {
	for _, m := range v.lacks {
		if m == l && l != "" {
			return true
		}
	}
	return false
}

// toward: the bent that brings a level read as l back to the right one (high → less): the bent that lacks it.
func (v herValues) toward(l string) string {
	for b, m := range v.lacks {
		if m == l {
			return b
		}
	}
	return ""
}

// bentPast: the bent whose way goes past the right one to l (high → more).
func (v herValues) bentPast(l string) string {
	for b, m := range v.past {
		if m == l {
			return b
		}
	}
	return ""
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
		k.her.vals = valuesOf(r)
	})
	return k.her.rows
}

// herVals: her words' values (her port).
func (k *Core) herVals() herValues {
	k.herRows()
	return k.her.vals
}

func valuesOf(r ontolink.Rows) herValues {
	v := herValues{lacks: map[string]string{}, past: map[string]string{}, opens: map[string]bool{}}
	for _, x := range r.Row("opens") {
		if len(x) == 1 {
			v.opens[x[0]] = true
		}
	}
	if x := r.Row("right_level"); len(x) == 1 && len(x[0]) == 1 {
		v.fair = x[0][0]
	}
	if x := r.Row("own_sphere"); len(x) == 1 && len(x[0]) == 1 {
		v.here = x[0][0]
	}
	for _, x := range r.Row("lacks") {
		if len(x) == 2 {
			v.lacks[x[0]] = x[1]
		}
	}
	for _, x := range r.Row("past") {
		if len(x) == 2 {
			v.past[x[0]] = x[1]
		}
	}
	return v
}
