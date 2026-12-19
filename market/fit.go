package market

// Which of a plugin's versions fits this Nina (the user, 2026-12-19: "if somebody installs older version, it will not
// be compatible with the pinned runtime ... when we release pinned runtime and new version for Nina, the plugins should
// be upgraded automatically").
//
// A plugin's rules image runs on a Nina exactly when its ontology units are hers, unit for unit (nina-live app/binding.go
// sameOntology). So what a listing names for each version is the ontology it was certified with: the digest of its
// image's ontology units (OntologyDigest), the same on every deployment of that ontology (a house's catalog, nina-core's,
// the Pocket's). A version that names none (a device plugin, which brings no image) fits any Nina.
//
// The listing keeps what an older Nina reads (an entry's own version and source: it knows no versions) and gives a newer
// one its versions, newest first; a newer Nina takes the first whose ontologies name hers. replaced_by retires an entry
// for a Nina that reads it: not installed again, and replaced where it is installed (app/market.go follow).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Version is one version of a plugin as its listing offers it, with the ontologies it is certified with.
type Version struct {
	Version string `json:"version"`
	Source  Source `json:"source"`
	// Ontologies: the digests (OntologyDigest, 12 hex) of the ontologies its image is certified with; none: any Nina
	Ontologies    []string `json:"ontologies,omitempty"`
	PackageSHA256 string   `json:"package_sha256,omitempty"`
	Certificate   string   `json:"certificate,omitempty"`
}

// fits: whether this version runs on a Nina of that ontology ("" not known: only a version that names none).
func (v Version) fits(ontology string) bool {
	if len(v.Ontologies) == 0 {
		return true
	}
	for _, o := range v.Ontologies {
		if o != "" && ontology != "" && (strings.HasPrefix(ontology, o) || strings.HasPrefix(o, ontology)) {
			return true
		}
	}
	return false
}

// For is the entry as a Nina of that ontology installs it: its first version that fits her (its version, source and
// pins in the entry's place), or the entry itself when it lists no versions. false: it lists versions and none fits.
func (e Entry) For(ontology string) (Entry, bool) {
	if len(e.Versions) == 0 {
		return e, true
	}
	for _, v := range e.Versions {
		if !v.fits(ontology) {
			continue
		}
		out := e
		out.Version, out.Source = v.Version, v.Source
		out.PackageSHA256, out.Certificate = v.PackageSHA256, v.Certificate
		return out, true
	}
	return e, false
}

// Retired: an entry another replaces (replaced_by), for a Nina that reads it.
func (e Entry) Retired() bool { return len(e.ReplacedBy) > 0 }

// unfit is why no version of an entry is for a Nina of that ontology.
func unfit(e Entry, ontology string) error {
	var named []string
	for _, v := range e.Versions {
		named = append(named, v.Version+" ("+strings.Join(v.Ontologies, ", ")+")")
	}
	if ontology == "" { // nina-plugin with neither -catalog nor -ontology: her store knows hers, this does not
		return fmt.Errorf("%s's listing offers a version per ontology (%s), and hers is not known here: give her catalog (-catalog, nina.yaml home.root) or -ontology", e.Name, strings.Join(named, "; "))
	}
	return fmt.Errorf("no version of %s is certified with her ontology (%s): its listing offers %s", e.Name,
		ontology, strings.Join(named, "; "))
}

// OntologyKeys reads the ontology units an image was built with, from its image.lock: unit (its path under
// ontology/) → its key.
func OntologyKeys(imageDir string) (map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(imageDir, "image.lock"))
	if err != nil {
		return nil, err
	}
	var lock struct {
		Members map[string]struct {
			Includes []struct {
				Path string `json:"path"`
				Key  string `json:"key"`
			} `json:"includes"`
		} `json:"members"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("%s/image.lock: %w", imageDir, err)
	}
	out := map[string]string{}
	for _, m := range lock.Members {
		for _, inc := range m.Includes {
			if i := strings.LastIndex(inc.Path, "/ontology/"); i >= 0 {
				out[inc.Path[i+len("/ontology/"):]] = inc.Key
			}
		}
	}
	return out, nil
}

// OntologyDigest is an ontology's name in a listing: the first 12 hex of the SHA-256 of its units, "unit=key\n" in
// order ("": no units).
func OntologyDigest(keys map[string]string) string {
	if len(keys) == 0 {
		return ""
	}
	units := make([]string, 0, len(keys))
	for u := range keys {
		units = append(units, u)
	}
	sort.Strings(units)
	h := sha256.New()
	for _, u := range units {
		fmt.Fprintf(h, "%s=%s\n", u, keys[u])
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// ImageDirs: the built images under a plugin's or a catalog's folder (the folder itself, domains/build, image/domains/build).
func ImageDirs(dir string) []string {
	if _, err := os.Stat(filepath.Join(dir, "image.lock")); err == nil {
		return []string{dir}
	}
	var out []string
	for _, pat := range []string{"domains/build/*.image.v-*", "image/domains/build/*.image.v-*", "build/*.image.v-*"} {
		m, _ := filepath.Glob(filepath.Join(dir, pat))
		out = append(out, m...)
	}
	sort.Strings(out)
	return out
}
