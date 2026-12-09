package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin's tools reach her tasks by its ontology.yaml: a read as it is; a deed asked of her rules first, called when
// admitted and its outcome told back, not called when refused; a value of its by-argument with no deed is a read.
// CONTROL: a tool the adapter does not name, and every tool of a plugin with no adapter, is hidden.
func TestAPluginsToolsByItsAdapter(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte(`tools:
  lamp_list: read
  lamp_set: {class: lighting, by: action, deeds: {"on": begin, "off": end}}
`), 0o600)
	var called, asked, done []string
	tool := func(name string) tasks.Tool {
		return tasks.Tool{Name: name, Call: func(_ context.Context, a map[string]any) (string, string) {
			called = append(called, name)
			return "ok", "done"
		}}
	}
	admit := true
	judge := func(plugin, tl, deed, class string) (func(bool), string) {
		asked = append(asked, plugin+" "+tl+" "+deed+" "+class)
		if !admit {
			return nil, "Not done: doubted"
		}
		return func(ok bool) { done = append(done, deed) }, ""
	}
	logf := func(string, ...any) {}
	ts := tied("lamp", dir, []tasks.Tool{tool("lamp_list"), tool("lamp_set"), tool("lamp_secret")}, judge, logf)
	if len(ts) != 2 || ts[0].Name != "lamp_list" || ts[1].Name != "lamp_set" {
		t.Fatalf("CONTROL: offered %v (lamp_secret is not named)", ts)
	}
	ctx := context.Background()
	ts[0].Call(ctx, nil)
	ts[1].Call(ctx, map[string]any{"action": "status"}) // no deed for it: a read
	if len(asked) != 0 || len(called) != 2 {
		t.Fatalf("reads: asked %v, called %v", asked, called)
	}
	if st, _ := ts[1].Call(ctx, map[string]any{"action": "on"}); st != "ok" || strings.Join(asked, ";") != "lamp lamp_set begin lighting" || strings.Join(done, ";") != "begin" {
		t.Fatalf("a deed admitted: %s, asked %v, done %v", st, asked, done)
	}
	admit = false
	if st, text := ts[1].Call(ctx, map[string]any{"action": "off"}); st != "refused" || !strings.Contains(text, "doubted") || len(called) != 3 {
		t.Fatalf("a deed refused: %s %q, called %v", st, text, called)
	}
	if got := tied("bare", t.TempDir(), []tasks.Tool{tool("x")}, judge, logf); len(got) != 0 {
		t.Fatalf("CONTROL: no adapter, offered %v", got)
	}
}
