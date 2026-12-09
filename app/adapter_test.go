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

// One tool's values may be deeds on different classes (nina-android's android: the audiobook's play paused, the
// Clock's timer begun); a builtin plugin's tools (the app's own) are tied by the ontology.yaml in its folder, the
// others left as they are. CONTROLS: a value with no deed is a read; a builtin with no adapter keeps its tools.
func TestABuiltinsToolTiedValueByValue(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte(`tools:
  android: {class: play, by: intent, deeds: {book_pause: pause, clock_timer: {deed: begin, class: timer}}}
`), 0o600)
	var asked, called []string
	judge := func(plugin, tl, deed, class string) (func(bool), string) {
		asked = append(asked, plugin+" "+tl+" "+deed+" "+class)
		return func(bool) {}, ""
	}
	tool := func(name string) tasks.Tool {
		return tasks.Tool{Name: name, Call: func(_ context.Context, a map[string]any) (string, string) {
			called = append(called, name)
			return "done", ""
		}}
	}
	ts := tiedBuiltins([]tasks.Tool{tool("recall"), tool("android")}, map[string]string{"nina-android": dir}, judge, func(string, ...any) {})
	if len(ts) != 2 || ts[0].Name != "recall" || ts[1].Name != "android" {
		t.Fatalf("offered: %v", ts)
	}
	ctx := context.Background()
	ts[1].Call(ctx, map[string]any{"intent": "open_url"})
	ts[1].Call(ctx, map[string]any{"intent": "book_pause"})
	ts[1].Call(ctx, map[string]any{"intent": "clock_timer"})
	ts[0].Call(ctx, nil)
	if strings.Join(asked, ";") != "nina-android android pause play;nina-android android begin timer" || len(called) != 4 {
		t.Fatalf("asked %v, called %v", asked, called)
	}
	var said []string
	if got := tiedBuiltins([]tasks.Tool{tool("android")}, map[string]string{"nina-android": t.TempDir()}, judge,
		func(f string, a ...any) { said = append(said, f) }); len(got) != 1 || len(said) != 1 {
		t.Fatalf("CONTROL: no adapter: %v %v", got, said)
	}
}
