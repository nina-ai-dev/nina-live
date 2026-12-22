package adhoc

import (
	"encoding/json"
	"flag"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
	"testing"
)

// testdata/adhoc.allow: "ROW<tab>path | func | shape | expression", one site each, ROW the ledger row that moves it
// (s-30d5fdc4 ledger.md). A ratchet: a site not in the list fails (give it a row, or move it to her rules), an entry
// whose site is gone fails (take it out: the list only shrinks), and an entry with no row ("?") fails. A changed
// expression is a new site. -write-allow rewrites the list from the tree, each kept site with its row and a new one
// with "?" (its diff is reviewed: it must not grow). -adhoc-json FILE writes the sites with their lines.

var (
	writeAllow = flag.Bool("write-allow", false, "rewrite testdata/adhoc.allow from the tree")
	jsonOut    = flag.String("adhoc-json", "", "write every site, with its line, to this file")
)

const allowFile = "testdata/adhoc.allow"

const allowHead = `# The ad hoc decisions still in nina-live's Go (scripts/adhoc, TestAdhocRatchet): a ratchet that only shrinks.
# "ROW<tab>path | func | shape | expression": ROW is the ledger row that moves the site to her rules
# (s-30d5fdc4 ledger.md). A new site fails until it has a row; a row moved takes its entries out.
`

func TestAdhocRatchet(t *testing.T) {
	sites, err := Scan("../..", coreDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(sites, "", " ")
		if err := os.WriteFile(*jsonOut, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rows := readAllow(t)
	if *writeAllow {
		var lines []string
		for _, s := range sites {
			k := s.Key()
			row := "?"
			if q := rows[k]; len(q) > 0 {
				row, rows[k] = q[0], q[1:]
			}
			lines = append(lines, row+"\t"+k)
		}
		if err := os.WriteFile(allowFile, []byte(allowHead+strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	var added, unrowed []string
	for _, s := range sites {
		k := s.Key()
		q := rows[k]
		if len(q) == 0 {
			added = append(added, s.Path+":"+itoa(s.Line)+": "+k)
			continue
		}
		if q[0] == "?" || q[0] == "" {
			unrowed = append(unrowed, s.Path+":"+itoa(s.Line)+": "+k)
		}
		rows[k] = q[1:]
	}
	var gone []string
	for k, q := range rows {
		for _, r := range q {
			gone = append(gone, r+"\t"+k)
		}
	}
	sort.Strings(gone)
	for _, l := range added {
		t.Errorf("a new ad hoc site, in no ledger row: %s", l)
	}
	for _, l := range unrowed {
		t.Errorf("a site with no ledger row (\"?\"): %s", l)
	}
	if len(gone) > 0 {
		t.Errorf("%s: %d entries no longer found, take them out (the list only shrinks):\n%s", allowFile, len(gone), strings.Join(gone, "\n"))
	}
	if len(added) > 0 {
		t.Logf("%d new: move each to her rules (a rule, a fact, a span, a mark), or give it a ledger row with nina-controller", len(added))
	}
}

// readAllow: the rows of each key, in the list's order (a key may be listed more than once: one site each)
func readAllow(t *testing.T) map[string][]string {
	b, err := os.ReadFile(allowFile)
	if err != nil {
		if os.IsNotExist(err) && *writeAllow {
			return map[string][]string{}
		}
		t.Fatal(err)
	}
	rows := map[string][]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		row, k, ok := strings.Cut(l, "\t")
		if !ok {
			t.Fatalf("%s: no tab after the row: %q", allowFile, l)
		}
		rows[k] = append(rows[k], row)
	}
	return rows
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The shapes are found where they are, and nothing else is: a planted HasPrefix on an atom is a site (the CONTROL the
// ratchet is checked with), and so is each other shape; plumbing is not.
func TestAdhocShapes(t *testing.T) {
	const code = `package p

import (
	"regexp"
	"strings"
	"time"
)

var words = []string{"stale", "stuffy", "close"}
var re = regexp.MustCompile("^I ")

func f(atom, line string, n int, d time.Duration) string {
	if strings.HasPrefix(atom, "x(") {
		return ""
	}
	if atom == "why" || atom == "" {
		return ""
	}
	if n > 3 || n > 1 || d > 90*time.Second {
		return ""
	}
	switch atom {
	case "begin":
	}
	line += " (on a person's word)"
	return strings.ReplaceAll(line, "ask the person", "read on") + line + ", "
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", code, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range scanFile(fset, "p.go", f) {
		got = append(got, s.Shape+" "+s.Expr)
	}
	want := []string{
		`list []string{"stale", "stuffy", "close"}`,
		`list regexp.MustCompile("^I ")`,
		`test strings.HasPrefix(atom, "x(")`,
		`test atom == "why"`,
		`limit n > 3`,
		`limit 90 * time.Second`,
		`switch switch atom`,
		`edit line += " (on a person's word)"`,
		`edit strings.ReplaceAll(line, "ask the person", "read on")`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("sites:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The trees read are nina-live's and nina-core's: every directory named is in one of them (a renamed one would be read
// as empty).
func TestAdhocDirs(t *testing.T) {
	core := coreDir(t)
	for _, d := range Dirs {
		if Where(d, "../..", core) == "" {
			t.Errorf("Dirs names %s: in neither nina-live nor nina-core (%s)", d, core)
		}
	}
}

func coreDir(t *testing.T) string {
	t.Helper()
	d, err := CoreDir("../..")
	if err != nil {
		t.Fatal(err)
	}
	return d
}
