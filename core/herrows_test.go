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

// X3's marks (s-30d5fdc4): the marks that say a wish's pursuit has looked are her port's opens, each a predicate of her
// image. CONTROL: her port without them, and no mark opens a wish.
func TestTheMarksThatOpenAWishAreHerPorts(t *testing.T) {
	r := keptRig(t, filepath.Join(t.TempDir(), "nina.db"), true)
	v := r.k.herVals()
	if len(v.opens) < 2 {
		t.Fatalf("her port states %d marks that open a wish", len(v.opens))
	}
	for m := range v.opens {
		if !r.k.gate.L.T.Preds[m] {
			t.Errorf("%s: her port says it opens a wish, and her image has no such predicate", m)
		}
	}
	if valuesOf(ontolink.Rows{}).opens["wayless"] {
		t.Errorf("CONTROL: no port, and a mark opens a wish")
	}
}

// X3's contract (s-30d5fdc4): the names her host acts on are the ones her port states, both ways, and each is hers
// (a predicate of her image, or one of her aims). CONTROL: a name her host would act on that her port does not state,
// and one her port states that no host handles, are each found.
func TestTheHostContractIsHerPorts(t *testing.T) {
	r := keptRig(t, filepath.Join(t.TempDir(), "nina.db"), true)
	her := r.k.herRows()
	if unstated, unhandled := contractGaps(her, hostContract); len(unstated)+len(unhandled) > 0 {
		t.Errorf("the host contract does not hold: her port does not state %v; no host handles %v", unstated, unhandled)
	}
	st, err := r.k.Home.DirectorStatics()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range hostContract {
		if !r.k.gate.L.T.Preds[n] && !slices.Contains(st.Members("aim"), n) {
			t.Errorf("%s: in the host contract, and neither a predicate of her image nor one of her aims", n)
		}
	}
	// CONTROLs on her port itself, one per direction: (a) her port without one of its host_reads rows; (b) her port
	// declaring one more of her predicates (beyond: hers, read by no host) as read by her host
	raw, err := os.ReadFile(filepath.Join(ontologyOf(r.k.Cfg), "port", "her.rows"))
	if err != nil {
		t.Fatal(err)
	}
	edited := func(drop, add string) ontolink.Rows {
		var out []string
		on := false
		for _, l := range strings.Split(string(raw), "\n") {
			f := strings.Fields(l)
			if len(f) > 0 && f[0] != "h" {
				on = len(f) == 2 && f[0] == "H" && f[1] == "host_reads"
			}
			if on && len(f) == 2 && f[0] == "h" && f[1] == drop {
				continue
			}
			out = append(out, l)
			if on && len(f) == 2 && f[0] == "H" && add != "" {
				out = append(out, "h "+add)
			}
		}
		rows, err := ontolink.ReadRows(strings.Join(out, "\n"))
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if !r.k.gate.L.T.Preds["beyond"] || slices.Contains(hostContract, "beyond") {
		t.Fatalf("CONTROL (b) needs beyond: a predicate of hers that no host handles")
	}
	if unstated, unhandled := contractGaps(edited("doing", ""), hostContract); !slices.Equal(unstated, []string{"doing"}) || len(unhandled) != 0 {
		t.Errorf("CONTROL (a): her port without host_reads(doing), and the check holds: unstated %v, unhandled %v", unstated, unhandled)
	}
	if unstated, unhandled := contractGaps(edited("", "beyond"), hostContract); !slices.Equal(unhandled, []string{"beyond"}) || len(unstated) != 0 {
		t.Errorf("CONTROL (b): her port declares host_reads(beyond), which no host handles, and the check holds: unstated %v, unhandled %v", unstated, unhandled)
	}
	if unstated, unhandled := contractGaps(edited("", ""), hostContract); len(unstated)+len(unhandled) != 0 {
		t.Errorf("her port as it is, re-read: %v %v", unstated, unhandled)
	}
}
