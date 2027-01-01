package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"

	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"github.com/nina-ai-dev/nina-core/tasks"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// fakeModule: a plugin folder with its plugin.yaml and a module file (never run here).
func fakeModule(t *testing.T, name, tools string) Plugin {
	t.Helper()
	d := t.TempDir()
	y := "name: " + name + "\nkind: endpoints\nversion: 0.1.0\nmodule:\n  wasm: " + name + ".wasm\n  mcp: true\n  tools:\n" + tools
	if err := os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(d, "bin"), 0o755)
	os.WriteFile(filepath.Join(d, "bin", name+".wasm"), []byte("\x00asm"), 0o644)
	return Plugin{Name: name, Path: d}
}

// A question needing a plugin's tool reaches it as her voice's own read (T1): a tool marked read is hers, Bound, by
// its name; CONTROL: an unmarked tool and a name she has already are not.
func TestAPluginsReadIsHerVoicesOwn(t *testing.T) {
	host := fakeModule(t, "host", "    - {name: host_temperature, description: \"How warm the machine is.\", read: true, input_schema: {type: object, properties: {}}}\n    - {name: host_reboot, description: \"Restart it.\"}\n")
	dup := fakeModule(t, "feeds", "    - {name: news, description: \"Taken.\", read: true}\n")
	got := pluginReads([]Plugin{host, dup}, func() *procs { return nil }, func(n string) bool { return n == "news" }, nil)
	if len(got) != 1 || got[0].Name != "host_temperature" || !got[0].Bound || got[0].Domain != "host" {
		t.Fatalf("reads: %+v", got)
	}
	if !strings.HasPrefix(got[0].Description, "How warm the machine is.") || got[0].Parameters["type"] != "object" {
		t.Fatalf("its card: %q %v", got[0].Description, got[0].Parameters)
	}
	// her plugin not running: said, not a hang or a crash
	ps := &procs{}
	r := pluginRead("host", "host_temperature", "", nil, func() *procs { return ps })
	st, text := r.Call(context.Background(), nil)
	if st != "error" || !strings.Contains(text, "host") {
		t.Fatalf("not running: %s %q", st, text)
	}
}

// A plugin's tools go with the plugin on, not with it installed (the user, 2026-12-20): a read of a plugin turned off
// is made, so that turning it on needs no start of hers, but offered to her voice only while it is on; so is its own
// package's card while its rules are loaded. CONTROL: a tool of no plugin's is offered either way.
func TestAPluginsToolsAreOfferedWhileItIsOn(t *testing.T) {
	tuya := fakeModule(t, "tuya", "    - {name: tuya_devices, description: \"The devices.\", read: true}\n")
	reads := pluginReads([]Plugin{tuya}, func() *procs { return nil }, nil, nil)
	if len(reads) != 1 || reads[0].Name != "tuya_devices" {
		t.Fatalf("a plugin turned off has no read to turn on: %+v", reads)
	}
	off := map[string]bool{"tuya": true}
	loaded := false
	pkg := func(tool string) (bool, bool) { return tool == "home_kitchen", loaded }
	offer := pluginsOn(reads, func(p string) bool { return off[p] }, pkg)
	if offer("tuya_devices") || offer("home_kitchen") {
		t.Fatal("a plugin turned off, and its tools offered to her voice")
	}
	off["tuya"], loaded = false, true
	if !offer("tuya_devices") || !offer("home_kitchen") {
		t.Fatal("a plugin turned on, and its tools not offered")
	}
	if !offer("recall") {
		t.Fatal("CONTROL: a tool of no plugin's was not offered")
	}
}

// Her contacts read answers from the facility; CONTROL: with no book of hers, it says so (no task, no hang).
func TestHerContactsReadSaysWhatHerBooksHold(t *testing.T) {
	ps := &procs{}
	st, text := contactsRead(func() *procs { return ps }).Call(context.Background(), map[string]any{})
	if st != "done" || !strings.Contains(text, "No contacts") {
		t.Fatalf("no books: %s %q", st, text)
	}
	if offer := liveOffer(func() *procs { return ps }, false); offer("contacts") {
		t.Fatal("offered with no plugin providing contacts")
	}
}

// A plugin installed or turned on while she runs, with a read her voice does not have yet, makes her start again by
// herself (her voice's tools are declared from her start: kitchen's pantry question was still handed on, T1);
// CONTROL: one whose reads are hers already, or one with none, does not.
func TestAPluginsNewReadStartsHerAgain(t *testing.T) {
	restarted := make(chan struct{}, 4)
	m := &marketUI{restart: func() { restarted <- struct{}{} }, readsNow: func() map[string]bool { return map[string]bool{"host_temperature": true} }}
	old := HomeRestartAfter
	HomeRestartAfter = 0
	defer func() { HomeRestartAfter = old }()
	soon := func() bool {
		select {
		case <-restarted:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	kitchen := Process{Tools: []wasmplug.Tool{{Name: "kitchen_stock", Read: true}, {Name: "kitchen_add"}}}
	if s := m.wireReads("", kitchen, true); !strings.Contains(s, "starts again") || !soon() {
		t.Fatalf("a new read: %q, or no start", s)
	}
	host := Process{Tools: []wasmplug.Tool{{Name: "host_temperature", Read: true}}}
	if s := m.wireReads("", host, true); s != "" || soon() {
		t.Fatalf("its read is hers already: %q, or a start", s)
	}
	none := Process{Tools: []wasmplug.Tool{{Name: "tuya_control"}}}
	if s := m.wireReads("", none, true); s != "" || soon() {
		t.Fatalf("no reads: %q, or a start", s)
	}
}

// A plugin that provides one of her facilities (news, mail, contacts: Google's) starts nothing at its install: those
// tools are declared from her start and offered while a plugin provides them, and her voice's session follows at its
// next turn (fsttm-live Voice.Offer; the user, 2026-12-20: the tablet started again at Google's install). CONTROL: a
// read her voice does not have yet still starts her again.
func TestAFacilityStartsNothing(t *testing.T) {
	restarted := make(chan struct{}, 4)
	m := &marketUI{restart: func() { restarted <- struct{}{} }, readsNow: func() map[string]bool { return map[string]bool{} }}
	old := HomeRestartAfter
	HomeRestartAfter = 0
	defer func() { HomeRestartAfter = old }()
	soon := func() bool {
		select {
		case <-restarted:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	google := Process{Provides: Provides{Mail: []string{"read", "draft"}, Contacts: []string{"find", "read"}, News: []string{"headlines"}}}
	if s := m.wireReads("", google, true); s != "" || soon() {
		t.Fatalf("a facility made her start again: %q", s)
	}
	kitchen := Process{Tools: []wasmplug.Tool{{Name: "kitchen_stock", Read: true}}}
	if s := m.wireReads("", kitchen, true); !strings.Contains(s, "starts again") || !soon() {
		t.Fatalf("CONTROL: a read not hers yet, and no start: %q", s)
	}
}

// A start of hers a few seconds away is told to her voice first (metis-releaser's kitchen trial, Pocket 190: in that
// window "put oat milk and two lemons on the shopping list" made no call, and she said "I've added…"): the line says
// to do nothing and claim nothing until she is back. CONTROL: a plugin that brings no read tells nothing.
func TestHerVoiceIsToldOfAStartAboutToCome(t *testing.T) {
	told := 0
	m := &marketUI{restart: func() {}, restarting: func() { told++ }}
	old := HomeRestartAfter
	HomeRestartAfter = 0
	defer func() { HomeRestartAfter = old }()
	if s := m.wireReads("", Process{Tools: []wasmplug.Tool{{Name: "kitchen_items"}}}, true); s != "" || told != 0 {
		t.Fatalf("CONTROL: no read, nothing told: %q, told %d", s, told)
	}
	m.readsNow = func() map[string]bool { return map[string]bool{} }
	pantry := Process{Tools: []wasmplug.Tool{{Name: "kitchen_stock", Read: true}}}
	if s := m.wireReads("", pantry, true); !strings.Contains(s, "starts again") || told != 1 {
		t.Fatalf("a start to come: %q, told %d", s, told)
	}
	if !strings.Contains(restartingWords, "never say anything is done") {
		t.Fatalf("its words: %q", restartingWords)
	}
}

// A turn that answered her question carries what became of it in her live context, with that turn (claudia, G6 on
// Pascal: "Yes." to a held removal got "Yes?", the note that said it was done came after her reply). CONTROL: a turn
// that answered nothing ends the line.
func TestWhatBecameOfAnAnswerIsInHerContext(t *testing.T) {
	if l := answerLine(true, "Done on the yes: remove the entry."); !strings.Contains(l, "answered your question: Done on the yes") {
		t.Fatalf("the line: %q", l)
	}
	if answerLine(false, "") != "" || answerLine(true, "") != "" {
		t.Fatal("CONTROL: nothing answered, no line")
	}
}

// One book of her contacts: a book's name picks the book, never a contact named so (Pocket 193, 2026-12-20: "Who do I
// have in my WhatsApp contacts?" read as a contact named WhatsApp); CONTROL: no book named, every book's.
func TestABooksNameIsTheBookNotAContact(t *testing.T) {
	cs := []Contact{{Name: "Ana Invented", Provider: "communication", Parts: []string{"whatsapp"}},
		{Name: "Bo Invented", Provider: "google-services", Parts: []string{"mail"}}}
	if got := fromBook(cs, "WhatsApp"); len(got) != 1 || got[0].Name != "Ana Invented" {
		t.Fatalf("the WhatsApp book: %+v", got)
	}
	if got := fromBook(cs, "google"); len(got) != 1 || got[0].Name != "Bo Invented" {
		t.Fatalf("the Google book: %+v", got)
	}
	if got := fromBook(cs, ""); len(got) != 2 {
		t.Fatalf("CONTROL: every book: %+v", got)
	}
	if p := contactsRead(nil).Parameters["properties"].(map[string]any); p["from"] == nil {
		t.Fatal("no from on her contacts read")
	}
}

// A plugin's reads her voice has not are given to it while she runs (addReads: fsttm-live AddTools, from her next
// turn), and she does not start again (the user, 2026-12-20: "for Android build, all plugins are restarting"; the
// Pocket started again at each install of a plugin with reads). CONTROL: where they cannot be given (an error), she
// starts again as before.
func TestAPluginsNewReadIsHerVoicesWithNoStart(t *testing.T) {
	restarted := make(chan struct{}, 4)
	var given []string
	fail := false
	m := &marketUI{restart: func() { restarted <- struct{}{} }, readsNow: func() map[string]bool { return map[string]bool{} },
		addReads: func(name string, proc Process) error {
			if fail {
				return errors.New("this mind takes no tools while it runs")
			}
			given = append(given, name)
			return nil
		}}
	old := HomeRestartAfter
	HomeRestartAfter = 0
	defer func() { HomeRestartAfter = old }()
	soon := func() bool {
		select {
		case <-restarted:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	kitchen := Process{Tools: []wasmplug.Tool{{Name: "kitchen_stock", Read: true}, {Name: "kitchen_add"}}}
	if s := m.wireReads("kitchen", kitchen, true); !strings.Contains(s, "next turn") || soon() || len(given) != 1 || given[0] != "kitchen" {
		t.Fatalf("a new read: %q, given %v, or a start", s, given)
	}
	fail = true
	if s := m.wireReads("kitchen", kitchen, true); !strings.Contains(s, "starts again") || !soon() {
		t.Fatalf("CONTROL: the reads not given, and no start: %q", s)
	}
}

// Reads added while she runs are reads to her gate too (a read takes no quote), and her voice's functions answer
// with what became of them; CONTROL: a tool not added is no read.
func TestAddedReadsAreReadsToHerGate(t *testing.T) {
	g := dialoguegate.New(true, func(string, string, any) {})
	_, nd := gateToolsLive(dialogue.Tools{Funcs: map[string]dialogue.ToolFunc{}}, g, nil)
	read := tasks.Tool{Name: "kitchen_stock", Bound: true, Call: func(context.Context, map[string]any) (string, string) { return "done", "rice" }}
	tl := gateRead(readsTools([]tasks.Tool{read}), g, nd, read)
	if !g.NoDeed("kitchen_stock", nil) || g.NoDeed("kitchen_add", nil) {
		t.Fatal("the added read is not a read to her gate, or another tool is")
	}
	if tl.Funcs["kitchen_stock"] == nil || len(tl.Decls) != 1 {
		t.Fatalf("her voice's tools: %+v", tl)
	}
}

// "Please take my picture" is her voice's own deed (the user, 2026-12-31: "do the synchronous tool call ... and keep
// Nina in the loop"): a tool marked voice is hers, Asked and no read, its deed judged by her rules (its ontology.yaml's
// tie) before the plugin is called. CONTROLS: refused by her rules, the plugin is never reached; a voice tool with no
// tie, or with no judge to tie it, is not hers.
func TestAVoiceDeedIsHersAndJudged(t *testing.T) {
	cam := fakeModule(t, "camera", "    - {name: camera_photo, description: \"Take a photo.\", voice: true}\n    - {name: camera_loose, description: \"Untied.\", voice: true}\n")
	os.WriteFile(filepath.Join(cam.Path, "ontology.yaml"), []byte("ontology: nina_ontology\ntools:\n  camera_photo: {deed: add, class: record}\n"), 0o644)
	var judged []string
	refuse := ""
	reached := 0
	deed := func(plugin, dir string, t tasks.Tool) []tasks.Tool {
		t.Call = func(context.Context, map[string]any) (string, string) { reached++; return "done", "kept" } // the plugin
		judge := func(_ context.Context, plugin, tool, deed, class string, _ dialoguegate.Said) (func(bool), string) {
			judged = append(judged, tool+" "+deed+" "+class)
			return func(bool) {}, refuse
		}
		return tied(plugin, dir, []tasks.Tool{t}, judge, nil, nil, func(string, ...any) {})
	}
	got := pluginReads([]Plugin{cam}, func() *procs { return nil }, nil, deed)
	if len(got) != 1 || got[0].Name != "camera_photo" || got[0].Bound || !got[0].Asked {
		t.Fatalf("her voice deeds: %+v", got)
	}
	if !strings.Contains(got[0].Description, "yours to make in your turn") {
		t.Fatalf("its words: %q", got[0].Description)
	}
	if st, text := got[0].Call(context.Background(), map[string]any{}); st != "done" || text != "kept" || reached != 1 {
		t.Fatalf("admitted: %s %q (reached %d)", st, text, reached)
	}
	if len(judged) != 1 || judged[0] != "camera_photo add record" {
		t.Fatalf("judged: %v", judged)
	}
	refuse = "nobody said yes"
	if st, text := got[0].Call(context.Background(), map[string]any{}); st != "refused" || text != refuse || reached != 1 {
		t.Fatalf("refused: %s %q (reached %d)", st, text, reached)
	}
	if none := pluginReads([]Plugin{cam}, func() *procs { return nil }, nil, nil); len(none) != 0 {
		t.Fatalf("no judge, no deed of her voice's: %+v", none)
	}
}

// How often one wish may call a tool is its plugin's own word (the user, 2027-01-01: one "take my photo" took two and was
// then told that none was taken): once: true reaches her voice's tool, her gate and her tasks' tools. CONTROL: a tool
// that says nothing of it may be called again.
func TestAToolSaysThatOneWishIsOneCall(t *testing.T) {
	cam := fakeModule(t, "camera", "    - {name: camera_photo, description: \"Take a photo.\", voice: true, once: true}\n    - {name: camera_scene, description: \"Look.\", read: true}\n")
	if once := onceOf(cam.Path); !once["camera_photo"] || once["camera_scene"] {
		t.Fatalf("her tasks' tools: %v", once)
	}
	calls := map[string]int{}
	deed := func(_, _ string, t tasks.Tool) []tasks.Tool { return []tasks.Tool{t} }
	reads := pluginReads([]Plugin{cam}, func() *procs { return nil }, nil, deed)
	if len(reads) != 2 {
		t.Fatalf("her voice's: %+v", reads)
	}
	for i := range reads {
		name := reads[i].Name
		reads[i].Call = func(context.Context, map[string]any) (string, string) { calls[name]++; return "done", name + " did it" }
	}
	g := dialoguegate.New(true, nil)
	tl := gateTools(readsTools(reads), g, nil, reads...)
	g.Observe(map[string]any{"ev": "turn", "turn": "1", "text": "Nina, take my photo."})
	var last map[string]any
	for _, e := range []string{"take my photo", "my photo", "a photo of us two"} {
		last = tl.Funcs["camera_photo"](context.Background(), map[string]any{"act": "request", "evidence": e})
		tl.Funcs["camera_scene"](context.Background(), map[string]any{})
	}
	if text, _ := last["text"].(string); calls["camera_photo"] != 1 || last["status"] != "done" || !strings.HasPrefix(text, "camera_photo did it") {
		t.Fatalf("one wish, one photo, and it was taken: %v %v", calls, last)
	}
	if calls["camera_scene"] != 3 {
		t.Fatalf("CONTROL: a look may be made again: %v", calls)
	}
}
