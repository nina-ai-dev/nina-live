package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
)

// fakeImage: an image directory as metisc writes one (domains/build/<name>.image.v-<hash>), whose lock records the
// given ontology units with their keys (and one unit of its own, not the ontology's).
func fakeImage(t *testing.T, domains, name, hash string, units map[string]string) *dagent.Composition {
	t.Helper()
	dir := filepath.Join(domains, "build", name+".image.v-"+hash)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var includes []map[string]string
	for u, k := range units {
		includes = append(includes, map[string]string{"name": u, "path": "/build/x/ontology/" + u, "key": k})
	}
	includes = append(includes, map[string]string{"name": "own.llp", "path": "/build/x/" + name + "/own.llp", "key": "own-" + hash})
	lock, _ := json.Marshal(map[string]any{"members": map[string]any{"director": map[string]any{"includes": includes}}})
	img, _ := json.Marshal(map[string]any{"format": "metis-image/1", "name": name, "members": []any{}})
	for f, b := range map[string][]byte{"image.lock": lock, "image.json": img} {
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := dagent.ReadComposition(domains)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A PREMISES' IMAGE RUNS HER ONTOLOGY (the user, 2026-12-15: the office's own copy of the ontology is a bug). Its image
// ships built (no compiler where nina-core runs), so it is checked unit for unit against her own image's ontology,
// and certified per nina-core (image.golden: "<hash> nina-core <version>", one line for each). CONTROL: the same image
// with one ontology unit changed (a stale copy) is refused, naming the unit.
func TestAPremisesImageMustRunHerOntology(t *testing.T) {
	units := map[string]string{"ontology.llp": "k1", "behavior/agency/agency.llp": "k2", "behavior/agency/facts.llp": "k3"}
	catalog := t.TempDir()
	fakeImage(t, filepath.Join(catalog, "domains"), "home", "aaa", units)

	t.Run("her ontology", func(t *testing.T) {
		office := fakeImage(t, t.TempDir(), "office", "bbb", units)
		if err := sameOntology(office, catalog); err != nil {
			t.Fatalf("an image of her own ontology refused: %v", err)
		}
	})
	t.Run("CONTROL: a stale copy", func(t *testing.T) {
		stale := map[string]string{"ontology.llp": "k1", "behavior/agency/agency.llp": "OLD", "behavior/agency/facts.llp": "k3"}
		err := sameOntology(fakeImage(t, t.TempDir(), "office", "ccc", stale), catalog)
		if err == nil || !strings.Contains(err.Error(), "behavior/agency/agency.llp") {
			t.Fatalf("an image built with another ontology was taken, or the unit not named: %v", err)
		}
	})
	// the phone names her catalog from her home, ~/catalog (mobile/nina.yaml): the Fire, Pocket 176, refused every
	// premises' image with "~/catalog/domains: no image.json", her own never found. CONTROL: no catalog there.
	t.Run("her catalog named from her home", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		fakeImage(t, filepath.Join(home, "catalog", "domains"), "home", "hhh", units)
		if err := sameOntology(fakeImage(t, t.TempDir(), "office", "iii", units), "~/catalog"); err != nil {
			t.Fatalf("her catalog at ~/catalog not found: %v", err)
		}
		if err := sameOntology(fakeImage(t, t.TempDir(), "office", "jjj", units), "~/elsewhere"); err == nil {
			t.Fatal("CONTROL: no catalog at ~/elsewhere, yet a pass")
		}
	})
	t.Run("a unit she has not", func(t *testing.T) {
		more := map[string]string{"ontology.llp": "k1", "behavior/agency/agency.llp": "k2", "behavior/agency/facts.llp": "k3", "behavior/extra.llp": "k4"}
		if err := sameOntology(fakeImage(t, t.TempDir(), "office", "ddd", more), catalog); err == nil {
			t.Fatal("an image with an ontology unit she has not was taken")
		}
	})
	t.Run("no ontology to check", func(t *testing.T) {
		if err := sameOntology(fakeImage(t, t.TempDir(), "office", "eee", nil), catalog); err == nil {
			t.Fatal("an image recording no ontology was taken")
		}
		bare := t.TempDir()
		fakeImage(t, filepath.Join(bare, "domains"), "home", "fff", nil)
		if err := sameOntology(fakeImage(t, t.TempDir(), "office", "ggg", units), bare); err == nil {
			t.Fatal("checked against her image that records no ontology: a pass")
		}
	})
	t.Run("certified per nina-core", func(t *testing.T) {
		golden := "# the office's images, one for each nina-core\nbbb nina-core 0.6.4\n\nccc nina-core 0.6.5\n"
		if as, ok := certifiedAs(golden, "ccc"); !ok || as != "ccc nina-core 0.6.5" {
			t.Errorf("ccc: %q %v", as, ok)
		}
		if _, ok := certifiedAs("bbb\n", "bbb"); !ok {
			t.Error("a golden of one bare hash (0.4.x) no longer certifies")
		}
		for _, h := range []string{"zzz", "#", "nina-core", ""} {
			if as, ok := certifiedAs(golden, h); ok {
				t.Errorf("%q certified as %q", h, as)
			}
		}
	})
}

// A bound premises' plugin that still carries domains/ontology: hers is read, never its copy. CONTROL (before):
// configureHome took the plugin's domains/ontology.
func TestABoundPremisesReadsHerOntologyNotItsCopy(t *testing.T) {
	house, plugin := t.TempDir(), t.TempDir()
	for dir, files := range map[string]map[string]string{
		filepath.Join(house, "domains", "ontology"):  {"ontology.llp": "% hers\n"},
		filepath.Join(plugin, "domains"):             {"composition.yaml": "name: office\nspecialists: [devices]\n"},
		filepath.Join(plugin, "domains", "devices"):  {"devices.llp": "% a member\n"},
		filepath.Join(plugin, "domains", "ontology"): {"ontology.llp": "% a stale copy\n"},
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for f, s := range files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	var c Config
	c.Home.Root = house
	b := &binding{Dir: plugin}
	b.Premises, b.Composition = "office", "domains/composition.yaml"
	if err := b.configureHome(&c); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(house, "domains", "ontology"); c.Home.Ontology != want {
		t.Fatalf("a bound premises reads the ontology at %s, not hers at %s", c.Home.Ontology, want)
	}
	// her house named from her home, as the phone names it (mobile/nina.yaml: root: ~/catalog): hers is found there
	// (Pocket 177 on the emulator: "no ontology for the catalog's cards ... nor beside the catalog's domains", and she
	// did not start). CONTROL: a house that is not there gives none.
	t.Setenv("HOME", filepath.Dir(house))
	var p Config
	p.Home.Root = "~/" + filepath.Base(house)
	if err := b.configureHome(&p); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(house, "domains", "ontology"); p.Home.Ontology != want {
		t.Fatalf("her house at %s: her ontology %q, want %s", p.Home.Root, p.Home.Ontology, want)
	}
	var q Config
	q.Home.Root = "~/no-such-house"
	if err := b.configureHome(&q); err != nil {
		t.Fatal(err)
	}
	if q.Home.Ontology != "" && strings.HasPrefix(q.Home.Ontology, house) {
		t.Fatalf("CONTROL: no house at ~/no-such-house, yet her ontology %q", q.Home.Ontology)
	}
}
