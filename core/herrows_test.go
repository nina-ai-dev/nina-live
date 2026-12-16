package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// X3's values (s-30d5fdc4): the level she brings a quality to, her own sphere and what a bent word says of a level are
// her port's rows, each a member of her image's own type; her host has no word of its own for them. CONTROL: her port
// without them leaves her host deciding nothing by them (no right level, no opposite, no bent).
func TestHerValuesAreHerPortsRows(t *testing.T) {
	r := keptRig(t, filepath.Join(t.TempDir(), "nina.db"), true)
	v := r.k.herVals()
	st, err := r.k.Home.DirectorStatics()
	if err != nil {
		t.Fatal(err)
	}
	if v.fair == "" || !slices.Contains(st.Members("level"), v.fair) {
		t.Errorf("her right level %q: not one of her levels %v", v.fair, st.Members("level"))
	}
	if v.here == "" || !slices.Contains(st.Members("sphere"), v.here) {
		t.Errorf("her own sphere %q: not one of her spheres %v", v.here, st.Members("sphere"))
	}
	for _, l := range st.Members("level") {
		if l == v.fair {
			continue
		}
		b := v.toward(l)
		if b == "" || v.past[v.bentPast(l)] != l || !v.opposite(l, v.lacks[v.bentPast(l)]) {
			t.Errorf("level %s: toward %q, past by %q: her lacks and past do not cover it", l, b, v.bentPast(l))
		}
	}
	raw, err := os.ReadFile(filepath.Join(ontologyOf(r.k.Cfg), "port", "her.rows"))
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	on := false
	for _, l := range strings.Split(string(raw), "\n") {
		if f := strings.Fields(l); len(f) > 0 && (f[0] == "H" || f[0] == "E" || f[0] == "T") {
			on = len(f) == 2 && f[0] == "H" && (f[1] == "right_level" || f[1] == "own_sphere" || f[1] == "lacks" || f[1] == "past")
		}
		if !on {
			kept = append(kept, l)
		}
	}
	rows, err := ontolink.ReadRows(strings.Join(kept, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if w := valuesOf(rows); w.fair != "" || w.here != "" || w.opposite("low", "high") || w.toward("high") != "" || w.bentPast("high") != "" {
		t.Errorf("CONTROL: her port without her values, and her host still has some: %+v", w)
	}
}
