package app

import (
	"context"
	"fmt"
	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"google.golang.org/genai"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-core/tasks"
)

// A plugin's tools reach her tasks by its ontology.yaml: a read as it is; a deed asked of her rules first, called when
// admitted and its outcome told back, not called when refused; a value of its by-argument with no deed is a read.
// CONTROL: a tool the adapter does not name, and every tool of a plugin with no adapter, is hidden.
func TestAPluginsToolsByItsAdapter(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte(`tools:
  lamp_list: read
  lamp_set: {class: lighting, by: action, deeds: {"on": begin, "off": end}}
  lamp_readings: host
`), 0o600)
	var called, asked, done []string
	tool := func(name string) tasks.Tool {
		return tasks.Tool{Name: name, Call: func(_ context.Context, a map[string]any) (string, string) {
			called = append(called, name)
			return "ok", "done"
		}}
	}
	admit := true
	judge := func(_ context.Context, plugin, tl, deed, class string, said dialoguegate.Said) (func(bool), string) {
		asked = append(asked, strings.TrimSpace(plugin+" "+tl+" "+deed+" "+class+" "+said.Force))
		if !admit {
			return nil, "Not done: doubted"
		}
		return func(ok bool) { done = append(done, deed) }, ""
	}
	logf := func(string, ...any) {}
	ts := tied("lamp", dir, []tasks.Tool{tool("lamp_list"), tool("lamp_set"), tool("lamp_secret"), tool("lamp_readings")}, judge, nil, nil, logf)
	if len(ts) != 2 || ts[0].Name != "lamp_list" || ts[1].Name != "lamp_set" {
		t.Fatalf("CONTROL: offered %v (lamp_secret is not named, lamp_readings is her host's)", ts)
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
	// the force of the turn behind a task's call (the gate puts it on the call) goes to her rules with the deed: a
	// question's task only mentions it (2026-12-11)
	if ts[1].Call(ctx, map[string]any{"action": "on", "force": "question"}); asked[len(asked)-1] != "lamp lamp_set begin lighting question" {
		t.Fatalf("a question's deed asked as: %v", asked)
	}
	called = called[:len(called)-1]
	admit = false
	if st, text := ts[1].Call(ctx, map[string]any{"action": "off"}); st != "refused" || !strings.Contains(text, "doubted") || len(called) != 3 {
		t.Fatalf("a deed refused: %s %q, called %v", st, text, called)
	}
	if got := tied("bare", t.TempDir(), []tasks.Tool{tool("x")}, judge, nil, nil, logf); len(got) != 0 {
		t.Fatalf("CONTROL: no adapter, offered %v", got)
	}
}

// A plugin's own class (classes: {NAME: PARENT}, the kinds of its own devices) is asked of her rules as its parent,
// which they know, on the tool's class and on a value's own; the planner's steps see it so too. CONTROL: a class of
// hers is asked as it is.
func TestAPluginsOwnClassIsAskedAsItsParent(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte(`classes: {scenting: function, misting: scenting}
tools:
  diffuser: {class: scenting, by: action, deeds: {"on": begin, mist: {deed: set, class: misting}, light: {deed: begin, class: lighting}}}
`), 0o600)
	var asked []string
	judge := func(_ context.Context, plugin, tl, deed, class string, said dialoguegate.Said) (func(bool), string) {
		asked = append(asked, deed+" "+class)
		return func(bool) {}, ""
	}
	ts := tied("aroma", dir, []tasks.Tool{{Name: "diffuser", Call: func(context.Context, map[string]any) (string, string) { return "ok", "" }}}, judge, nil, nil, func(string, ...any) {})
	for _, a := range []string{"on", "mist", "light"} {
		ts[0].Call(context.Background(), map[string]any{"action": a})
	}
	if got := strings.Join(asked, "; "); got != "begin function; set function; begin lighting" {
		t.Fatalf("asked as %q", got)
	}
	steps := stepTools([]Plugin{{Name: "aroma", Path: dir}}, nil, nil)
	if _, own := steps["begin scenting"]; own || len(steps["begin function"]) == 0 {
		t.Fatalf("the planner's steps: %v", steps)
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
	judge := func(_ context.Context, plugin, tl, deed, class string, said dialoguegate.Said) (func(bool), string) {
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

// What a plugin lets her hold: its adapter's watch: section (nina-travel-plugin's, as it is written), by
// provider/class. CONTROLS: an entry not whole is left out and said; a disabled plugin's is not read.
func TestWhatAPluginLetsHerHold(t *testing.T) {
	dir, off := t.TempDir(), t.TempDir()
	travel := `tools: {travel_journeys: read}
watch:
  journey:
    hold: "from_id, to_id, at, trips"
    read: travel_journeys
    time: at
    before: [60, 30, 10]
    again: held.changes
    until: held.arrives
    yes_when: held.disrupted
    words: held.disruption
    who: source
    variable: disrupted
    edge: "ahead(disruption, outside)"
    going: leg
  parcel: {read: travel_journeys, time: at}
`
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte(travel), 0o600)
	os.WriteFile(filepath.Join(off, "ontology.yaml"), []byte(travel), 0o600)
	var said []string
	hs := holdsOf([]Plugin{{Name: "travel", Path: dir}, {Name: "off", Path: off}}, map[string]bool{"off": true},
		func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
	s, ok := hs["travel/journey"]
	if len(hs) != 1 || !ok || s.Yes != "held.disrupted" || s.Provider != "travel" || s.Class != "journey" || len(s.Before) != 3 || s.Going != "leg" {
		t.Fatalf("held: %+v", hs)
	}
	if len(said) != 1 || !strings.Contains(said[0], "watch parcel: no edge, variable, yes_when") {
		t.Fatalf("CONTROL: said %v", said)
	}
}

// Her planner's steps as her plugins' tools: an adapter's deed on a class names the tool, a by-value tool each of its
// values; CONTROLS: a read is no deed, a plugin switched off or with no adapter gives none.
func TestThePluginsToolsAPlansStepsAre(t *testing.T) {
	mk := func(body string) string {
		dir := t.TempDir()
		if body != "" {
			os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte(body), 0o600)
		}
		return dir
	}
	ps := []Plugin{
		{Name: "kitchen", Path: mk("tools:\n  kitchen_lists: read\n  kitchen_add: {deed: add, class: entry}\n")},
		{Name: "lamp", Path: mk("tools:\n  lamp_set: {class: lighting, by: action, deeds: {\"on\": begin, \"off\": end}}\n")},
		{Name: "off", Path: mk("tools:\n  off_add: {deed: add, class: entry}\n")},
		{Name: "bare", Path: mk("")},
	}
	got := stepTools(ps, map[string]bool{"off": true}, map[string]string{"android": mk("tools:\n  android: {class: play, by: intent, deeds: {clock_timer: {deed: begin, class: timer}}}\n")})
	want := map[string]string{"add entry": "kitchen_add (kitchen)", "begin lighting": "lamp_set (lamp, action on)",
		"end lighting": "lamp_set (lamp, action off)", "begin timer": "android (android, intent clock_timer)"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if len(got[k]) != 1 || got[k][0] != v {
			t.Errorf("%s: %v, want %s", k, got[k], v)
		}
	}
}

// The supplies her plugins read the stock of: each adapter's stock: entries, read and short named. CONTROLS: a plugin
// switched off gives none; an entry without its list is left out and said.
func TestThePluginsStockEntries(t *testing.T) {
	dir, off := t.TempDir(), t.TempDir()
	body := "stock:\n  food: {read: kitchen_stock, short: short}\n  cleaner: {read: kitchen_stock}\n"
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte(body), 0o600)
	os.WriteFile(filepath.Join(off, "ontology.yaml"), []byte(body), 0o600)
	var said []string
	ss := stocksOf([]Plugin{{Name: "kitchen", Path: dir}, {Name: "off", Path: off}}, func(n string) bool { return n == "off" },
		func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
	if len(ss) != 1 || ss[0] != (core.StockSpec{Provider: "kitchen", Class: "food", Read: "kitchen_stock", Short: "short"}) {
		t.Fatalf("stock: %+v", ss)
	}
	if len(said) != 1 || !strings.Contains(said[0], "cleaner needs read and short") {
		t.Fatalf("CONTROL: said %v", said)
	}
}

// What her tasks can read and do, told her voice in delegate's words (nina-controller, 2026-12-10: a plugin's reads
// were her tasks' only, and her voice, not knowing it, answered from the web): from each plugin's adapter, by class,
// in the ontology's words: read where a read names the class ({read: CLASS}), its deeds by their names; a plugin whose
// reads name no class, its provides: classes as read. A {read: CLASS} tool is a read for her tasks (not judged).
// CONTROLS: a plugin stopped, its classes leave the line; a host tool says nothing; none: delegate's words as before.
func TestHerTasksCanByTheAdapters(t *testing.T) {
	put := func(adapter string) string {
		d := t.TempDir()
		os.WriteFile(filepath.Join(d, "ontology.yaml"), []byte(adapter), 0o600)
		return d
	}
	desk := put(`tools:
  docs_find: {read: document}
  doc_read: {read: document}
  doc_write: {deed: add, class: record}
  doc_change: {deed: revise, class: document}
  doc_share: {deed: publish, class: record}
  invite: {deed: invite, class: person}
  readings_tool: host
provides: {desk: [calendar, document]}
`)
	feeds := put(`tools:
  feeds_list: read
  feeds_follow: {deed: add, class: feed}
  feeds_unfollow: {deed: remove, class: feed}
provides: {desk: [feed, statement]}
`)
	ps := []Plugin{{Name: "google", Path: desk}, {Name: "feeds", Path: feeds}, {Name: "none", Path: t.TempDir()}}
	got := strings.Join(tasksCan(ps, nil), "; ")
	if got != "document: read, revise; feed: read, add, remove; person: invite; record: add, publish; statement: read" {
		t.Errorf("her tasks can: %q", got)
	}
	if got := strings.Join(tasksCan(ps, map[string]bool{"feeds": true}), "; "); strings.Contains(got, "feed") || strings.Contains(got, "statement") ||
		!strings.Contains(got, "document: read, revise") {
		t.Errorf("CONTROL: feeds stopped, its classes stay: %q", got)
	}
	if strings.Contains(got, "calendar") {
		t.Errorf("a plugin with class reads: its provides: read as well: %q", got)
	}
	if d := delegateWords(tasksCan(ps, nil)); !strings.Contains(d, "by kind of thing") || !strings.Contains(d, "document: read, revise; feed: read") {
		t.Errorf("delegate's words: %q", d)
	}
	if d := delegateWords(nil); strings.Contains(d, "kind of thing") || !strings.HasSuffix(d, "a home tool does by itself.") {
		t.Errorf("CONTROL: no plugin, delegate's words as before: %q", d)
	}
	// the services by the person's names: each plugin's own line (plugin.yaml line:), after the classes (Pascal,
	// 2026-12-11: asked for her Google Drive documents, her voice searched the web: "document: read" named no Drive)
	os.WriteFile(filepath.Join(desk, "plugin.yaml"), []byte("name: google\nline: \"Google: your Gmail, Drive and Calendar\"\n"), 0o600)
	if d := delegateWords(tasksCan(ps, nil)); !strings.Contains(d, "statement: read; through Google: your Gmail, Drive and Calendar. A single question") {
		t.Errorf("delegate's words, with the plugin's line: %q", d)
	}
	if got := strings.Join(tasksCan(ps, map[string]bool{"google": true}), "; "); strings.Contains(got, "Drive") {
		t.Errorf("CONTROL: google stopped, its line leaves: %q", got)
	}
	var asked []string
	judge := func(_ context.Context, plugin, tl, deed, class string, said dialoguegate.Said) (func(bool), string) {
		asked = append(asked, tl)
		return func(bool) {}, ""
	}
	ts := tied("google", desk, []tasks.Tool{{Name: "docs_find", Call: func(context.Context, map[string]any) (string, string) { return "ok", "" }}}, judge, nil, nil, func(string, ...any) {})
	if len(ts) != 1 {
		t.Fatalf("a {read: CLASS} tool hidden: %v", ts)
	}
	if ts[0].Call(context.Background(), nil); len(asked) != 0 {
		t.Errorf("a {read: CLASS} tool judged as a deed: %v", asked)
	}
	if _, err := readAdapter(put("tools:\n  x: {read: \"\"}\n")); err == nil {
		t.Error("CONTROL: {read: } with no class read")
	}
}

// The news is her tasks' when they read the feeds the person follows (the user, 2026-12-13, Pascal: "what is the news
// today" went to web_search, whose words claim news, and "follow the BBC News world feed" was answered "I don't have
// a way"): delegate's words name the news in the person's words, and web_search's leave their own news to her tasks.
// CONTROLS: feeds stopped, neither changes; no plugin, delegate's words as before; another tool is left as it is.
func TestTheNewsIsHerTasksWhenTheyReadTheFeeds(t *testing.T) {
	feeds := t.TempDir()
	os.WriteFile(filepath.Join(feeds, "ontology.yaml"), []byte(`tools:
  feeds_list: read
  feeds_latest: {read: feed}
  feeds_follow: {deed: add, class: feed}
  feeds_unfollow: {deed: remove, class: feed}
provides: {desk: [feed, statement]}
`), 0o600)
	ps := []Plugin{{Name: "feeds", Path: feeds}}
	search := tasks.Tool{Name: "web_search", Description: "Search the web (Google) for what you don't know: news and current events."}
	other := tasks.Tool{Name: "weather", Description: "The forecast."}

	can := tasksCan(ps, nil)
	if d := delegateWords(can); !strings.Contains(d, `In the person's words: the news ("what's the news"`) ||
		!strings.Contains(d, "following or unfollowing one: a task too, handed over first") {
		t.Errorf("delegate's words: %q", d)
	}
	got := newsToTasks([]tasks.Tool{search, other}, can)
	if !strings.HasSuffix(got[0].Description, "is your tasks' first (delegate): search the web for news only for what their feeds do not cover.") {
		t.Errorf("web_search's words: %q", got[0].Description)
	}
	if got[1].Description != other.Description || search.Description != "Search the web (Google) for what you don't know: news and current events." {
		t.Errorf("CONTROL: another tool, or the tool given, changed: %q %q", got[1].Description, search.Description)
	}

	off := tasksCan(ps, map[string]bool{"feeds": true})
	if d := delegateWords(off); strings.Contains(d, "the news") {
		t.Errorf("CONTROL: feeds stopped, delegate still names the news: %q", d)
	}
	if got := newsToTasks([]tasks.Tool{search}, off); got[0].Description != search.Description {
		t.Errorf("CONTROL: feeds stopped, web_search's words changed: %q", got[0].Description)
	}
	if d := delegateWords(nil); strings.Contains(d, "person's words") {
		t.Errorf("CONTROL: no plugin: %q", d)
	}
}

// The escalate card, where it takes delegate's place (Pascal: her voice hands goals over with home_escalate), says what
// her tasks can read and do, the news in the person's words with it. CONTROL: another card is left as it is.
func TestTheEscalateCardSaysWhatHerTasksCan(t *testing.T) {
	esc := &genai.FunctionDeclaration{Name: "home_escalate", Description: "Hand a goal to her tasks."}
	music := &genai.FunctionDeclaration{Name: "home_music", Description: "Music."}
	tools := escalateCan(dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{esc, music}}}},
		[]string{"feed: read, add, remove"}, false)
	d := tools.Decls[0].FunctionDeclarations
	if !strings.HasPrefix(d[0].Description, "Hand a goal to her tasks. Her tasks can also read and do") ||
		!strings.Contains(d[0].Description, `In the person's words: the news ("what's the news"`) {
		t.Errorf("the escalate card's words: %q", d[0].Description)
	}
	if d[1].Description != "Music." {
		t.Errorf("CONTROL: another card: %q", d[1].Description)
	}
	// G5, Pocket 184: the news, a question, was handed to escalate and refused; her news read never called. Her own
	// reads are named on the card: a question one of them answers is never handed over.
	read := escalateCan(dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{{Name: "home_escalate", Description: "x"}}}}},
		nil, true, "news", "weather")
	if w := read.Decls[0].FunctionDeclarations[0].Description; !strings.Contains(w, "Never hand over a question one of your own reads answers (they change nothing: news, weather)") {
		t.Errorf("her reads on the escalate card: %q", w)
	}
	if got := escalateCan(dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{{Name: "home_escalate", Description: "x"}}}}}, nil, false); got.Decls[0].FunctionDeclarations[0].Description != "x" {
		t.Errorf("CONTROL: her tasks can nothing of her plugins': %q", got.Decls[0].FunctionDeclarations[0].Description)
	}
}

// B: a deed her rules doubt, with a hold (core.HoldDoubted), answers pending with the hold's words, and the call is
// made only when the hold carries it (the person's yes). CONTROL: a hold that asks nothing leaves the refusal.
func TestADoubtedDeedIsHeldOnHerCardNotRefused(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  cal_remove: {class: appointment, deed: remove}\n"), 0o600)
	called := 0
	ts := []tasks.Tool{{Name: "cal_remove", Call: func(context.Context, map[string]any) (string, string) { called++; return "done", "removed" }}}
	judge := func(_ context.Context, _, _, _, _ string, _ dialoguegate.Said) (func(bool), string) {
		return nil, "Not done yet: shall I?"
	}
	var carry func() metishome.Outcome
	asks := true
	hold := func(_ context.Context, _, _, _, _ string, _ map[string]any, c func() metishome.Outcome) (string, bool) {
		carry = c
		return "Shall I remove it? Her screens show it as a card.", asks
	}
	held := tied("cal", dir, ts, judge, nil, nil, func(string, ...any) {}, hold)
	if st, text := held[0].Call(context.Background(), map[string]any{"summary": "x"}); st != "pending" || !strings.Contains(text, "card") || called != 0 {
		t.Fatalf("held: %s %q, called %d", st, text, called)
	}
	if o := carry(); o.Failed() || called != 1 {
		t.Fatalf("the yes: %v, called %d", o, called)
	}
	asks = false
	if st, text := held[0].Call(context.Background(), map[string]any{"summary": "x"}); st != "refused" || text != "Not done yet: shall I?" {
		t.Fatalf("CONTROL: %s %q", st, text)
	}
}
