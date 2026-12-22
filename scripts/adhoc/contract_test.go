package adhoc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The host contract (s-30d5fdc4 X3): a site under the row CONTRACT acts on her names by name, and only on the names
// core/contract.go's hostContract lists (her port states the same ones: core's TestTheHostContractIsHerPorts). So the
// row is never debt cleared under another name: a CONTRACT site that compares any other word fails here.
// CONTROL: a word that is not in the contract is found.
func TestAdhocContract(t *testing.T) {
	contract := hostContract(t)
	if len(contract) == 0 {
		t.Fatal("core/contract.go: no hostContract")
	}
	sites, err := Scan("../..", coreDir(t))
	if err != nil {
		t.Fatal(err)
	}
	rows := readAllow(t)
	n := 0
	for _, s := range sites {
		q := rows[s.Key()]
		if len(q) == 0 {
			continue
		}
		rows[s.Key()] = q[1:] // one site each, in the list's order
		if q[0] != "CONTRACT" {
			continue
		}
		n++
		words := siteWords(t, s)
		if len(words) == 0 {
			t.Errorf("%s:%d: CONTRACT, and it names no word of hers: %s", s.Path, s.Line, s.Key())
		}
		for _, w := range words {
			if !contract[w] {
				t.Errorf("%s:%d: CONTRACT, and %q is not in the host contract: %s", s.Path, s.Line, w, s.Key())
			}
		}
	}
	t.Logf("%d sites act on the host contract (%d names)", n, len(contract))
	if contract["pondering"] || !contract[strings.TrimSuffix(firstWord(`n == "doing"`), "")] {
		t.Errorf("CONTROL: the contract's words are not told apart")
	}
}

var wordRe = regexp.MustCompile(`"([a-z_]+)`)

func firstWord(expr string) string {
	if m := wordRe.FindStringSubmatch(expr); m != nil {
		return m[1]
	}
	return ""
}

// siteWords: the words a site compares: its expression's, or for a switch its cases'.
func siteWords(t *testing.T, s Site) []string {
	var out []string
	for _, m := range wordRe.FindAllStringSubmatch(s.Expr, -1) {
		out = append(out, m[1])
	}
	if s.Shape != "switch" && s.Shape != "list" && !strings.HasSuffix(s.Expr, "…") {
		return out
	}
	out = nil // read whole from the source: a switch's cases, a list's words, an expression the key cuts short
	fset := token.NewFileSet()
	dir, _, _ := strings.Cut(s.Path, "/")
	f, err := parser.ParseFile(fset, filepath.Join(Where(dir, "../..", coreDir(t)), s.Path), nil, 0) // nina-live's or nina-core's
	if err != nil {
		t.Fatal(err)
	}
	lit := func(e ast.Expr) {
		if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING {
			w, _ := strconv.Unquote(l.Value)
			if m := wordRe.FindStringSubmatch(strconv.Quote(w)); m != nil {
				out = append(out, m[1])
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil || fset.Position(n.Pos()).Line != s.Line {
			return true
		}
		switch x := n.(type) {
		case *ast.SwitchStmt:
			if s.Shape != "switch" {
				return true
			}
			for _, c := range x.Body.List {
				for _, e := range c.(*ast.CaseClause).List {
					lit(e)
				}
			}
			return false
		case *ast.CompositeLit:
			for _, e := range x.Elts {
				lit(e)
			}
			return false
		case *ast.BinaryExpr:
			lit(x.X)
			lit(x.Y)
		}
		return true
	})
	return out
}

// hostContract: the names core/contract.go's hostContract lists.
func hostContract(t *testing.T) map[string]bool {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(coreDir(t), "core", "contract.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		v, ok := n.(*ast.ValueSpec)
		if !ok || len(v.Names) != 1 || v.Names[0].Name != "hostContract" || len(v.Values) != 1 {
			return true
		}
		for _, e := range v.Values[0].(*ast.CompositeLit).Elts {
			if l, ok := e.(*ast.BasicLit); ok {
				w, _ := strconv.Unquote(l.Value)
				out[w] = true
			}
		}
		return false
	})
	return out
}
