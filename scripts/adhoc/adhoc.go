// Package adhoc finds the shapes of an ad hoc decision in nina-live's Go: what her rules should say, decided in code
// instead (s-30d5fdc4, the adhoc-to-rules ledger; wave-c-triage.md "What else is overlooked"). Its test is a ratchet:
// every site is in testdata/adhoc.allow under the ledger row that moves it, a new site fails until it has a row, and
// the list only shrinks.
//
// The shapes, read from the syntax tree of the non-test code:
//
//	test   a string test on an atom or a word: strings.HasPrefix, Contains, Cut… or == / != with a non-empty string
//	list   a word list (a literal with three or more strings) or a regexp
//	limit  a duration or a count that decides: a number times a time unit, or a comparison with a number past 1
//	switch a switch whose cases are names (a kind, a class, a tool)
//	edit   text appended to or cut from a sentence: a literal joined to, or replaced in, a line, a text or a sentence
//
// A site is keyed by its file, its function, its shape and its expression, never its line, so code that moves keeps
// its entry and only changed code is a new site.
package adhoc

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Dirs are the directories read: her decisions and the hosts of her cards (the audit's sweep, cfa1788), and the
// places like them. Not the plumbing (wasm host, wire, set-up, sign-in, mobile, logs, the market, the commands).
var Dirs = []string{"agenda", "app", "chat", "cognition", "core", "dialoguegate", "escalate", "explain", "habits", "held", "homedomain",
	"music", "narration", "persona", "plugin", "port", "routines", "stage", "strain", "sun", "taste", "tasks", "timers",
	"view", "websearch", "world"}

// Site is one place of one shape.
type Site struct {
	Path, Func, Shape, Expr string
	Line                    int
}

// Key is how the allow-list names a site: no line.
func (s Site) Key() string { return s.Path + " | " + s.Func + " | " + s.Shape + " | " + s.Expr }

var strTests = map[string]bool{"HasPrefix": true, "HasSuffix": true, "Contains": true, "ContainsAny": true,
	"TrimPrefix": true, "TrimSuffix": true, "Cut": true, "CutPrefix": true, "CutSuffix": true, "Index": true,
	"EqualFold": true, "Count": true, "TrimRight": true, "TrimLeft": true, "Trim": true, "Replace": true,
	"ReplaceAll": true, "Split": true, "SplitN": true, "LastIndex": true}

var timeUnits = map[string]bool{"Nanosecond": true, "Microsecond": true, "Millisecond": true, "Second": true,
	"Minute": true, "Hour": true}

// sentence: a name that holds words said or to be said
var sentence = regexp.MustCompile(`(?i)(^|[a-z])(line|lines|text|texts|sentence|words|said|doc|note|reply|answer|why)$`)

// CoreDir is nina-core's source, as nina-live's go.mod pins it (the module cache's copy), from nina-live's ROOT: the
// common set's directories are read there since nina-split step 6 (2026-12-22), under the same paths.
func CoreDir(root string) (string, error) {
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/nina-ai-dev/nina-core")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("nina-core's source: go list -m: %v", err)
	}
	d := strings.TrimSpace(string(out))
	if d == "" {
		return "", fmt.Errorf("nina-core's source is not in the module cache (go mod download github.com/nina-ai-dev/nina-core)")
	}
	return d, nil
}

// Where is the root of ROOTS that has the directory D ("": none).
func Where(d string, roots ...string) string {
	for _, r := range roots {
		if st, err := os.Stat(filepath.Join(r, d)); err == nil && st.IsDir() {
			return r
		}
	}
	return ""
}

// Scan reads each of Dirs under the first of ROOTS that has it (nina-live's, then nina-core's) and returns every
// site, its path relative to that root, in path and line order.
func Scan(roots ...string) ([]Site, error) {
	var out []Site
	fset := token.NewFileSet()
	for _, d := range Dirs {
		root := Where(d, roots...)
		if root == "" {
			continue
		}
		err := filepath.WalkDir(filepath.Join(root, d), func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return filepath.SkipDir
				}
				return err
			}
			if e.IsDir() && (e.Name() == "testdata" || strings.HasPrefix(e.Name(), ".")) {
				return filepath.SkipDir
			}
			if e.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			out = append(out, scanFile(fset, filepath.ToSlash(rel), f)...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}

func scanFile(fset *token.FileSet, path string, f *ast.File) []Site {
	var out []Site
	fn := "-"
	add := func(n ast.Node, shape string) {
		out = append(out, Site{Path: path, Func: fn, Shape: shape, Expr: src(fset, n), Line: fset.Position(n.Pos()).Line})
	}
	// a node already counted under a wider shape (a test inside a sentence edit) is not counted twice
	done := map[ast.Node]bool{}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		if n == nil || done[n] {
			return false
		}
		switch x := n.(type) {
		case *ast.FuncDecl:
			fn = funcName(x)
			if x.Body != nil {
				ast.Inspect(x.Body, visit)
			}
			fn = "-"
			return false
		case *ast.CallExpr:
			pkg, name := callee(x)
			switch {
			case pkg == "regexp" && (name == "MustCompile" || name == "Compile" || name == "MatchString"):
				add(x, "list")
			case pkg == "strings" && strTests[name] && hasWordLit(x.Args):
				if len(x.Args) > 0 && sentence.MatchString(lastName(x.Args[0])) &&
					(name == "ReplaceAll" || name == "Replace" || name == "TrimSuffix" || name == "TrimRight" || name == "TrimPrefix" || name == "Cut") {
					add(x, "edit")
				} else {
					add(x, "test")
				}
			case pkg == "slices" && name == "Contains" && hasWordLit(x.Args):
				add(x, "test")
			case pkg == "time" && name == "Duration" && len(x.Args) == 1 && isNum(x.Args[0]):
				add(x, "limit")
			}
		case *ast.BinaryExpr:
			switch x.Op {
			case token.EQL, token.NEQ:
				if isWord(x.X) || isWord(x.Y) {
					add(x, "test")
				} else if (bigNum(x.X) || bigNum(x.Y)) && !isLen(x.X) && !isLen(x.Y) {
					add(x, "limit") // not len(x) == 3: an atom's arity is how it is read, not a decision
				}
			case token.LSS, token.GTR, token.LEQ, token.GEQ:
				if bigNum(x.X) || bigNum(x.Y) {
					add(x, "limit")
				}
			case token.MUL:
				if isNum(x.X) && timeUnit(x.Y) || isNum(x.Y) && timeUnit(x.X) {
					add(x, "limit")
					return false
				}
			case token.ADD:
				if isWord(x.X) && sentence.MatchString(lastName(x.Y)) || isWord(x.Y) && sentence.MatchString(lastName(x.X)) {
					add(x, "edit")
					markAll(x, done)
					return false
				}
			}
		case *ast.AssignStmt:
			if x.Tok == token.ADD_ASSIGN && len(x.Lhs) == 1 && sentence.MatchString(lastName(x.Lhs[0])) && containsWord(x.Rhs[0]) {
				add(x, "edit")
				markAll(x, done)
				return false
			}
		case *ast.CompositeLit:
			if words(x) >= 3 {
				add(x, "list")
				return false
			}
		case *ast.SwitchStmt:
			if caseWords(x.Body) {
				add(&ast.SwitchStmt{Switch: x.Switch, Tag: x.Tag, Body: &ast.BlockStmt{}}, "switch")
			}
		}
		return true
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			visit(d)
		case *ast.GenDecl:
			fn = "-"
			ast.Inspect(d, visit)
		}
	}
	return out
}

func markAll(n ast.Node, done map[ast.Node]bool) {
	ast.Inspect(n, func(m ast.Node) bool {
		if m != nil {
			done[m] = true
		}
		return true
	})
}

func funcName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if ix, ok := t.(*ast.IndexExpr); ok {
		t = ix.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + d.Name.Name
	}
	return d.Name.Name
}

func callee(c *ast.CallExpr) (pkg, name string) {
	if s, ok := c.Fun.(*ast.SelectorExpr); ok {
		if id, ok := s.X.(*ast.Ident); ok {
			return id.Name, s.Sel.Name
		}
	}
	return "", ""
}

// lastName: the name an expression ends in (k.loop.text → text), "" none
func lastName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.IndexExpr:
		return lastName(x.X)
	case *ast.CallExpr:
		return lastName(x.Fun)
	}
	return ""
}

// isWord: a string literal with a letter in it (not "", " ", ", ", "\n")
func isWord(e ast.Expr) bool {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return false
	}
	s, err := strconv.Unquote(b.Value)
	return err == nil && strings.ContainsFunc(s, func(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' })
}

func hasWordLit(args []ast.Expr) bool {
	for _, a := range args {
		if isWord(a) {
			return true
		}
	}
	return false
}

func containsWord(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if x, ok := n.(ast.Expr); ok && isWord(x) {
			found = true
		}
		return !found
	})
	return found
}

func isNum(e ast.Expr) bool {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.SUB {
		e = u.X
	}
	b, ok := e.(*ast.BasicLit)
	return ok && (b.Kind == token.INT || b.Kind == token.FLOAT)
}

// bigNum: a number literal other than 0, 1 and -1 (an empty or a first: never a decision)
func bigNum(e ast.Expr) bool {
	if !isNum(e) {
		return false
	}
	if u, ok := e.(*ast.UnaryExpr); ok {
		e = u.X
	}
	v, err := strconv.ParseFloat(e.(*ast.BasicLit).Value, 64)
	return err != nil || v != 0 && v != 1
}

func isLen(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := c.Fun.(*ast.Ident)
	return ok && id.Name == "len"
}

func timeUnit(e ast.Expr) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == "time" && timeUnits[s.Sel.Name]
}

// words: the string literals with a letter among a composite literal's values, nested ones apart. Keys alone are
// field names (a log's or a result's payload), not words: a table of words has words for values.
func words(c *ast.CompositeLit) int {
	n := 0
	for _, e := range c.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			e = kv.Value
		}
		if isWord(e) {
			n++
		}
	}
	return n
}

func caseWords(b *ast.BlockStmt) bool {
	for _, s := range b.List {
		if cc, ok := s.(*ast.CaseClause); ok {
			for _, e := range cc.List {
				if isWord(e) {
					return true
				}
			}
		}
	}
	return false
}

var space = regexp.MustCompile(`\s+`)

// src: the expression as written, on one line, at most 160 bytes (a switch: its head)
func src(fset *token.FileSet, n ast.Node) string {
	var b strings.Builder
	if s, ok := n.(*ast.SwitchStmt); ok {
		b.WriteString("switch ")
		if s.Tag != nil {
			printer.Fprint(&b, fset, s.Tag)
		}
	} else {
		printer.Fprint(&b, fset, n)
	}
	t := space.ReplaceAllString(b.String(), " ")
	t = strings.ReplaceAll(t, " | ", " ¦ ") // the key's separator stays the key's
	if r := []rune(t); len(r) > 160 {
		t = string(r[:160]) + "…"
	}
	return t
}
