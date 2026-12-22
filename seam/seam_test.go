package seam

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const self = "github.com/nina-ai-dev/nina-live/"

// homeTypes is the semantic world's home domain: Home Assistant's states as the world's input. Step 2 gives the world a
// domain-neutral event and makes home one domain of it; until then the home types stay only where they are used now.
const homeTypes = "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

// homeTypesAt are the packages of the set's build that may use the home types: none since nina-split 2c
// (2026-12-22), when the world took its domain from the product (nina-live's homedomain). The list only shrinks: a
// package that stops using them is taken off it (TestTheHomeTypesAllowanceOnlyShrinks), and a new one is refused.
var homeTypesAt = map[string]bool{}

// stays names nina-live's parts that never go into nina-core, by their first directory, with why.
var stays = map[string]string{
	"app":      "her composition with the home, the plugins and the panel stays in nina-live",
	"chat":     "messaging stays in nina-live",
	"cmd":      "a binary stays with its repo",
	"market":   "the marketplace stays in nina-live",
	"mcp":      "her MCP server stays in nina-live",
	"mobile":   "the Android app stays in nina-live",
	"plugin":   "the plugin host stays in nina-live",
	"setup":    "setup and sign-in stay in nina-live",
	"signin":   "setup and sign-in stay in nina-live",
	"stage":    "the plugins' stage stays in nina-live",
	"wasmplug": "the plugin host stays in nina-live",
	"wire":     "messaging (wire/) stays in nina-live",
}

// foreign are modules the set must never be built from, by path prefix, with why.
var foreign = map[string]string{
	"go.mau.fi/":                    "messaging's modules (GPL) stay in nina-live",
	"github.com/tetratelabs/wazero": "the plugin host's runtime stays in nina-live",
}

type module struct {
	Path string
	Dir  string
	Main bool
}

type pkg struct {
	ImportPath   string
	Dir          string
	Standard     bool
	Imports      []string
	TestImports  []string // its tests' (go list without -deps gives them for the set's own packages)
	XTestImports []string
	GoFiles      []string
	CgoFiles     []string
	Module       *module
}

// deps lists the set's packages and everything they are built from (go list -deps), from the module's root.
func deps(t *testing.T) []pkg { return list(t, "-deps") }

// own lists the set's packages alone, with their tests' imports.
func own(t *testing.T) []pkg { return list(t) }

func list(t *testing.T, flags ...string) []pkg {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Fatalf("the guard needs the go command: %v", err)
	}
	args := append([]string{"list", "-json"}, flags...)
	for _, p := range Packages {
		args = append(args, "./"+p)
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = ".."
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list %v of the set: %v", flags, err)
	}
	var all []pkg
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var p pkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("go list's output: %v", err)
		}
		all = append(all, p)
	}
	if len(all) < len(Packages) {
		t.Fatalf("go list gave %d packages for a set of %d", len(all), len(Packages))
	}
	return all
}

func inSet() map[string]bool {
	s := map[string]bool{}
	for _, p := range Packages {
		s[self+p] = true
	}
	return s
}

// breaches are the set's imports that would keep it from being nina-core, and the packages that use the home types.
func breaches(pkgs []pkg, set, homeAt map[string]bool) (found []string, homeUsed map[string]bool) {
	homeUsed = map[string]bool{}
	for _, p := range pkgs {
		for _, i := range p.Imports {
			switch {
			case strings.HasPrefix(i, self):
				if set[i] {
					continue
				}
				rel := strings.TrimPrefix(i, self)
				why, ok := stays[strings.SplitN(rel, "/", 2)[0]]
				if !ok {
					why = "not in the set: add it to seam.Packages (with what it imports) or cut the import"
				}
				found = append(found, p.ImportPath+" imports "+i+": "+why)
			case i == homeTypes || strings.HasPrefix(i, homeTypes+"/"):
				homeUsed[p.ImportPath] = true
				if !homeAt[p.ImportPath] {
					found = append(found, p.ImportPath+" imports the home types ("+i+"): the set reads the world's "+
						"domain-neutral event (nina-split step 2), not Home Assistant's states")
				}
			default:
				for prefix, why := range foreign {
					if strings.HasPrefix(i, prefix) {
						found = append(found, p.ImportPath+" imports "+i+": "+why)
					}
				}
			}
		}
	}
	sort.Strings(found)
	return found, homeUsed
}

// gplText is a GPL, LGPL or AGPL licence's title (in capitals, with its version), its notice ("as published by the Free
// Software Foundation") or an SPDX identifier. Not the licence's name alone: other licences name it (MPL-2.0's
// "Secondary License" does, in modernc.org/sqlite's third-party file).
var gplText = regexp.MustCompile(`GNU\s+(AFFERO\s+|LESSER\s+|LIBRARY\s+)?GENERAL\s+PUBLIC\s+LICEN[CS]E\s+Version\s+\d|` +
	`as\s+published\s+by\s+the\s+Free\s+Software\s+Foundation|SPDX-License-Identifier:\s*\(?\s*[AL]?GPL`)

// gpl tells whether a licence text, or a file's header, is a GPL, LGPL or AGPL.
func gpl(text string) bool { return gplText.MatchString(text) }

var licenceName = regexp.MustCompile(`(?i)^(licen[cs]e|copying)([.-].*)?$`)

// licenceFiles are a module's licence texts: LICENSE*, LICENCE*, COPYING* at its root and the files in LICENSES/.
func licenceFiles(dir string) []string {
	var files []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		switch {
		case !e.IsDir() && licenceName.MatchString(e.Name()):
			files = append(files, filepath.Join(dir, e.Name()))
		case e.IsDir() && strings.EqualFold(e.Name(), "LICENSES"):
			sub, _ := os.ReadDir(filepath.Join(dir, e.Name()))
			for _, s := range sub {
				if !s.IsDir() {
					files = append(files, filepath.Join(dir, e.Name(), s.Name()))
				}
			}
		}
	}
	return files
}

// header is a source file's first lines, where a licence identifier sits.
func header(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var b strings.Builder
	sc := bufio.NewScanner(f)
	for n := 0; n < 40 && sc.Scan(); n++ {
		b.WriteString(sc.Text())
		b.WriteByte('\n')
	}
	return b.String()
}

func TestTheCommonSetStaysClosedAndFreeOfHomePluginsPanelAndMessaging(t *testing.T) {
	found, _ := breaches(deps(t), inSet(), homeTypesAt)
	for _, f := range found {
		t.Error(f)
	}
}

// testBreaches are the set's tests' imports of nina-live's packages outside the set (nina-split step 3): its tests go
// to nina-core with it, where nina-live is not. The home types are allowed in a test (a test brings its own home:
// core's testHome); messaging and the plugin runtime are not.
func testBreaches(pkgs []pkg, set map[string]bool) (found []string) {
	for _, p := range pkgs {
		if !set[p.ImportPath] {
			continue
		}
		for _, i := range append(append([]string(nil), p.TestImports...), p.XTestImports...) {
			switch {
			case strings.HasPrefix(i, self) && !set[i]:
				found = append(found, p.ImportPath+"'s tests import "+i+": not in the set, and not in nina-core")
			default:
				for prefix, why := range foreign {
					if strings.HasPrefix(i, prefix) {
						found = append(found, p.ImportPath+"'s tests import "+i+": "+why)
					}
				}
			}
		}
	}
	sort.Strings(found)
	return found
}

func TestTheSetsTestsImportOnlyTheSet(t *testing.T) {
	for _, f := range testBreaches(own(t), inSet()) {
		t.Error(f)
	}
}

func TestATestImportingAProductPackageIsRefusedAndTheHomeTypesAreNot(t *testing.T) {
	set := map[string]bool{self + "core": true, self + "world": true}
	pkgs := []pkg{{ImportPath: self + "core", TestImports: []string{self + "world", self + "homedomain", homeTypes, "testing"},
		XTestImports: []string{self + "app"}}}
	found := testBreaches(pkgs, set)
	if len(found) != 2 || !strings.Contains(found[0], self+"app") || !strings.Contains(found[1], self+"homedomain") {
		t.Fatalf("found %q, want the tests' imports of app and homedomain", found)
	}
}

func TestTheHomeTypesAllowanceOnlyShrinks(t *testing.T) {
	_, used := breaches(deps(t), inSet(), homeTypesAt)
	for p := range homeTypesAt {
		if !used[p] {
			t.Errorf("%s no longer uses the home types: take it off homeTypesAt", p)
		}
	}
}

func TestNoModuleOfTheCommonSetIsUnderTheGPL(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range deps(t) {
		if p.Standard || p.Module == nil {
			continue
		}
		for _, f := range append(append([]string{}, p.GoFiles...), p.CgoFiles...) {
			if gpl(header(filepath.Join(p.Dir, f))) {
				t.Errorf("%s/%s says it is under the GPL", p.ImportPath, f)
			}
		}
		m := p.Module
		if m.Main || seen[m.Path] {
			continue // nina-live's own licence is the user's to give the set: it goes out as nina-core, Apache-2.0
		}
		seen[m.Path] = true
		files := licenceFiles(m.Dir)
		if len(files) == 0 {
			t.Errorf("module %s (%s) has no licence file: what it may be used under is unknown", m.Path, m.Dir)
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Errorf("module %s: %v", m.Path, err)
			} else if gpl(string(b)) {
				t.Errorf("module %s is under the GPL (%s): nina-core is Apache-2.0", m.Path, f)
			}
		}
	}
	if len(seen) == 0 {
		t.Fatal("no module was checked")
	}
}

func TestTheSetsDirectoriesAreThere(t *testing.T) {
	for _, d := range append(append([]string{}, Packages...), Data...) {
		if fi, err := os.Stat(filepath.Join("..", d)); err != nil || !fi.IsDir() {
			t.Errorf("%s is in the set but is not a directory of nina-live", d)
		}
	}
}

// The checks themselves, on made-up packages: each refuses what it is for, and lets the rest through.

func TestASetImportingMessagingOrThePluginHostIsRefused(t *testing.T) {
	set := map[string]bool{self + "core": true}
	pkgs := []pkg{{ImportPath: self + "core", Imports: []string{self + "wire/kv", self + "wasmplug", "go.mau.fi/libsignal", "fmt"}}}
	found, _ := breaches(pkgs, set, nil)
	want := []string{"wasmplug", "wire/kv", "go.mau.fi/libsignal"}
	if len(found) != len(want) {
		t.Fatalf("found %q, want one breach each for %q", found, want)
	}
	for _, w := range want {
		if !strings.Contains(strings.Join(found, "\n"), w) {
			t.Errorf("no breach for %s in %q", w, found)
		}
	}
}

func TestAPackageOutsideTheSetIsRefusedAndOneInsideIsNot(t *testing.T) {
	set := map[string]bool{self + "core": true, self + "log": true}
	pkgs := []pkg{{ImportPath: self + "core", Imports: []string{self + "log", self + "sun"}}}
	found, _ := breaches(pkgs, set, nil)
	if len(found) != 1 || !strings.Contains(found[0], self+"sun") {
		t.Fatalf("found %q, want only the import of sun", found)
	}
}

func TestANewUseOfTheHomeTypesIsRefusedAndAnAllowedOneIsNot(t *testing.T) {
	set := map[string]bool{self + "core": true, self + "dialoguegate": true}
	pkgs := []pkg{
		{ImportPath: self + "core", Imports: []string{homeTypes}},
		{ImportPath: self + "dialoguegate", Imports: []string{homeTypes}},
	}
	found, used := breaches(pkgs, set, map[string]bool{self + "core": true})
	if len(found) != 1 || !strings.Contains(found[0], self+"dialoguegate") {
		t.Fatalf("found %q, want only dialoguegate's use", found)
	}
	if !used[self+"core"] || !used[self+"dialoguegate"] {
		t.Errorf("uses %v, want core and dialoguegate", used)
	}
}

func TestAGPLLicenceIsToldFromPermissiveOnes(t *testing.T) {
	for _, text := range []string{
		"GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007",
		"GNU LESSER GENERAL PUBLIC LICENSE\nVersion 2.1",
		"GNU AFFERO GENERAL PUBLIC LICENSE\n                       Version 3, 19 November 2007",
		"under the terms of the GNU General Public License as published by the Free Software Foundation",
		"// SPDX-License-Identifier: GPL-2.0-only",
		"// SPDX-License-Identifier: LGPL-3.0-or-later",
	} {
		if !gpl(text) {
			t.Errorf("%q was not told as a GPL", text)
		}
	}
	for _, text := range []string{
		"Apache License\nVersion 2.0, January 2004",
		"MIT License\n\nPermission is hereby granted, free of charge",
		"Redistribution and use in source and binary forms, with or without modification",
		"// SPDX-License-Identifier: Apache-2.0",
		"means either the GNU General Public License, Version 2.0, the GNU Lesser General Public License, Version 2.1",
	} {
		if gpl(text) {
			t.Errorf("%q was told as a GPL", text)
		}
	}
}
