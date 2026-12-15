package core

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// griddle: an installed plugin's package of two rules (docs/design/module-hosts.md, Tests): GO starts it when its
// module reads it ready (its report: went), NEXT is a step of its own.
var griddleFiles = map[string]string{
	"domain.yaml": `display: the griddle
line: "griddle: one thing at a time"
voice: line
program: griddle.llp
clock: {beats: 1}
world: {in: [], out: [cmd, ready]}
`,
	"intent.yaml": `verbs:
  - {verb: GO, meaning: "start the griddle (dish)"}
  - {verb: NEXT, meaning: "the next step"}
slots:
  dish: string
map:
  - {verb: GO, atom: "cmd(go)", act: go}
  - {verb: NEXT, atom: "cmd(next)", act: next}
`,
	"griddle.llp": `% griddle: two rules, for tests: it starts when its module reads it ready, and a step of its own.
catalog griddle 1.
provenance text "test: an installed plugin's two-rule package" "2026-12-10".
layers (dyn).
stages (serve).
namespace griddle produce (dyn).
type verb {go next}.

pred idle : griddle.
pred hot : griddle.
invariant one_phase (idle hot) : 1.
pred ready : griddle.                    % a reading: the module says it is ready
pred cmd(verb) : griddle.
pred done(verb) : griddle.
pred went : griddle.                     % a report: it started

stage serve {
  %% It starts.
  go [dyn] : cmd(go) * idle * $ready -o hot * went * done(go).
  %% The next step.
  next [dyn] : cmd(next) * $hot -o done(next).
}
#init idle 1
`,
	"port.llp": `% griddle: what it is in her terms.
catalog griddle_port 1.
include "ontology/port/terms.llp".

type griddle_verb < offered {go}.
does(go, begin, cooking).
type griddle_own < own {next}.
passes(next).
type griddle_command < command {go next}.
runs(go, go).   runs(next, next).
type griddle_notion < notion {dish}.
stands_for(dish, broad, cooking).
type griddle_report < report {went}.
happened(went, begin, cooking).
`,
	"host.yaml": `readings:
  tool: fake_readings
  verbs:
    GO: [[ready]]
  values: []
told:
  tool: fake_told
`,
}

// griddlePackage builds the package named name with metisc beside her ontology, as an install would have it.
func griddlePackage(t *testing.T, name string) ontolink.Package {
	t.Helper()
	metisc := rigenv.Metisc(t)
	home := t.TempDir()
	if out, err := exec.Command("cp", "-rL", ontologyDir(t), filepath.Join(home, "ontology")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	src := filepath.Join(home, "plugins", name)
	os.MkdirAll(src, 0o755)
	for f, body := range griddleFiles {
		body = strings.ReplaceAll(body, "griddle", name)
		if f == "griddle.llp" {
			f = name + ".llp"
		}
		if err := os.WriteFile(filepath.Join(src, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := exec.Command(metisc, "--link", name)
	c.Dir, c.Env = filepath.Join(home, "plugins"), append(os.Environ(), "METIS_HOME="+home)
	out, _ := c.CombinedOutput()
	m := regexp.MustCompile(`(?m)^wrote (\S+)`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no image:\n%s", out)
	}
	rows := exec.Command(metisc, "--rows", filepath.Join(src, "port.llp"))
	rows.Env = c.Env
	var why strings.Builder
	rows.Stderr = &why
	said, err := rows.Output()
	if err != nil {
		t.Fatalf("its port: %v\n%s", err, why.String())
	}
	os.WriteFile(filepath.Join(src, "port.rows"), said, 0o644)
	install := t.TempDir() // the plugin's install: its package's files, the image without its lock
	pkg := ontolink.Package{Name: name, Dir: filepath.Join(install, "rules"), Image: filepath.Join(install, "image")}
	if err := os.CopyFS(pkg.Image, os.DirFS(filepath.Join(src, "build", string(m[1])))); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(pkg.Image, "image.lock"))
	os.MkdirAll(pkg.Dir, 0o755)
	for _, f := range []string{"port.rows", "host.yaml", "intent.yaml"} {
		b, _ := os.ReadFile(filepath.Join(src, f))
		os.WriteFile(filepath.Join(pkg.Dir, f), b, 0o644)
	}
	if pkg.SHA256, err = ontolink.Digest(pkg); err != nil {
		t.Fatal(err)
	}
	return pkg
}

// fakeModule: the plugin's module, as its readings tool answers (an answer's text, or nothing within the bound).
type fakeModule struct {
	mu     sync.Mutex
	told   []string // what it was told its rules did
	calls  atomic.Int32
	answer atomic.Value // string; "" : it does not answer
}

func (m *fakeModule) read(ctx context.Context, tool string, args map[string]any) (string, error) {
	if tool == "fake_told" {
		m.mu.Lock()
		m.told = append(m.told, fmt.Sprintf("%v %v done=%v refused=%v advanced=%v %v", args["verb"], args["cmd"], args["done"], args["refused"], args["advanced"], args["reports"]))
		m.mu.Unlock()
		return "{}", nil
	}
	m.calls.Add(1)
	if tool != "fake_readings" {
		return "", fmt.Errorf("no tool %s", tool)
	}
	if verb, _ := args["verb"].(string); verb == "" {
		return "", fmt.Errorf("no verb")
	}
	a, _ := m.answer.Load().(string)
	if a == "" {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return a, nil
}

func (r *rig) packageRows(kind string) (out []map[string]any) {
	_ = r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var d map[string]any
		if e.Kind == "package-"+kind && json.Unmarshal(e.Data, &d) == nil {
			out = append(out, d)
		}
		return nil
	}, "ontology")
	return out
}

func (r *rig) packageCard(t *testing.T, name string) tasks.Tool {
	t.Helper()
	for _, tl := range r.k.HomeToolsFrom(FromVoice) {
		if tl.Name == "home_"+name {
			return tl
		}
	}
	t.Fatalf("no home_%s among her tools", name)
	return tasks.Tool{}
}

func packageRig(t *testing.T) *rig {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.Mechanisms{})
	if r.k.gate == nil {
		t.Skip("no gate")
	}
	return r
}

// An installed plugin's own rules: its card asks her director, its act is carried out on its own runtime with what
// its module reads, and its report reaches her director; its own verb passes as no deed. The readings are asked
// once per act of a declared verb, never per beat. CONTROL: a guest's lasting begin waits for a yes.
func TestAPluginsOwnRulesAreAskedOfHerDirector(t *testing.T) {
	r := packageRig(t)
	pkg := griddlePackage(t, "griddle")
	mod := &fakeModule{}
	mod.answer.Store(`{"atoms": ["ready"]}`)
	if err := r.k.LoadPackage(PluginPackage{Plugin: "griddle-plugin", Pkg: pkg, Read: mod.read}); err != nil {
		t.Fatal(err)
	}
	card := r.packageCard(t, "griddle")
	ctx := context.Background()

	r.k.Cfg.Everybody = "guest" // CONTROL: a guest's begin cooking is lasting: it waits for a yes
	if st, text := card.Call(ctx, map[string]any{"intent": "GO", "dish": "pancakes"}); st != "refused" || !strings.Contains(text, "yes") {
		t.Errorf("CONTROL: a guest's GO: %s %q", st, text)
	}
	r.k.Cfg.Everybody = ""
	before := mod.calls.Load()
	t0 := time.Now()
	st, text := card.Call(ctx, map[string]any{"intent": "GO", "dish": "pancakes"})
	took := time.Since(t0)
	if st != "done" {
		t.Fatalf("GO: %s %q (calls %+v)", st, text, r.packageRows("call"))
	}
	if n := mod.calls.Load() - before; n != 1 {
		t.Errorf("GO: the module was asked %d times", n)
	}
	var crossed []string
	for _, c := range r.crossings() {
		crossed = append(crossed, c.What)
	}
	all := strings.Join(crossed, " | ")
	for _, want := range []string{"asked(begin,cooking) asker(owner)", "procedure p1 of griddle begins", "reports went", "noted(begin,cooking)"} {
		if !strings.Contains(all, want) {
			t.Errorf("not journaled: %q in %s", want, all)
		}
	}
	before = mod.calls.Load()
	var nexts time.Duration
	for i := 0; i < 5; i++ {
		t1 := time.Now()
		if st, text := card.Call(ctx, map[string]any{"intent": "NEXT"}); st != "done" {
			t.Errorf("NEXT: %s %q", st, text)
		}
		nexts += time.Since(t1)
	}
	time.Sleep(500 * time.Millisecond) // beats go on
	if n := mod.calls.Load() - before; n != 0 {
		t.Errorf("NEXT and the beats asked the module %d times", n)
	}
	mod.mu.Lock()
	told := strings.Join(mod.told, " | ")
	mod.mu.Unlock()
	if want := "GO go done=true refused=false advanced=false [went] | NEXT next done=true"; !strings.HasPrefix(told, want) {
		t.Errorf("the module was told %q, want it to begin %q", told, want) // the guest's GO was doubted: never run, never told
	}
	t.Logf("cost: GO with its readings %v; NEXT (no readings) %v each", took, nexts/5)
}

// CONTROLS: a module that does not answer in its bound, or answers outside the declared sets: GO is not done and
// nothing of it is left going; the reason is in her log.
func TestAPluginsRulesDecideWithoutAnAnswer(t *testing.T) {
	r := packageRig(t)
	mod := &fakeModule{}
	if err := r.k.LoadPackage(PluginPackage{Plugin: "griddle", Pkg: griddlePackage(t, "griddle"), Read: mod.read}); err != nil {
		t.Fatal(err)
	}
	card := r.packageCard(t, "griddle")
	for _, c := range []struct{ what, answer, why string }{
		{"silent", "", "deadline"},
		{"outside", `{"atoms": ["hot"]}`, "hot"},
	} {
		mod.answer.Store(c.answer)
		t0 := time.Now()
		st, text := card.Call(context.Background(), map[string]any{"intent": "GO"})
		if st == "done" {
			t.Errorf("%s: GO was done: %q", c.what, text)
		}
		if d := time.Since(t0); d > ReadingsWait+time.Second {
			t.Errorf("%s: GO took %v", c.what, d)
		}
		rows := r.packageRows("readings")
		if len(rows) == 0 || !strings.Contains(fmt.Sprint(rows[len(rows)-1]["error"]), c.why) {
			t.Errorf("%s: its reason is not logged: %+v", c.what, rows)
		}
		t.Logf("%s: %s %q", c.what, st, text)
	}
	r.k.pk.mu.Lock()
	going := len(r.k.pk.going)
	r.k.pk.mu.Unlock()
	if going != 0 {
		t.Errorf("something of it is going: %d", going)
	}
}

// CONTROLS: a package that is not the certified one, a name she has already, and no gate: not loaded, no card.
func TestAPackageIsLoadedOnlyAsCertified(t *testing.T) {
	r := packageRig(t)
	pkg := griddlePackage(t, "griddle")
	for what, p := range map[string]ontolink.Package{
		"a wrong pin": {Name: pkg.Name, Dir: pkg.Dir, Image: pkg.Image, SHA256: strings.Repeat("0", 64)},
		"no pin":      {Name: pkg.Name, Dir: pkg.Dir, Image: pkg.Image},
	} {
		if err := r.k.LoadPackage(PluginPackage{Pkg: p}); err == nil || !strings.Contains(err.Error(), "certified") {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, tl := range r.k.HomeToolsFrom(FromVoice) {
		if tl.Name == "home_griddle" {
			t.Errorf("a card for a package refused")
		}
	}
	if err := r.k.LoadPackage(PluginPackage{Pkg: griddlePackage(t, "music")}); err == nil {
		t.Errorf("a package named music took her music's place")
	}
	off := &Core{Cfg: r.k.Cfg}
	if err := off.LoadPackage(PluginPackage{Pkg: pkg}); err == nil || !strings.Contains(err.Error(), "gate") {
		t.Errorf("no gate: %v", err)
	}
}

// A plugin turned off: its rules taken away while she runs (what it had going is over for her director), its card
// says it is off; on again, loaded again.
func TestAPluginTurnedOffIsTakenAway(t *testing.T) {
	r := packageRig(t)
	pkg := griddlePackage(t, "griddle")
	mod := &fakeModule{}
	mod.answer.Store(`{"atoms": ["ready"]}`)
	load := func() {
		if err := r.k.LoadPackage(PluginPackage{Plugin: "griddle-plugin", Pkg: pkg, Read: mod.read}); err != nil {
			t.Fatal(err)
		}
	}
	load()
	card := r.packageCard(t, "griddle")
	if st, text := card.Call(context.Background(), map[string]any{"intent": "GO", "dish": "pancakes"}); st != "done" {
		t.Fatalf("GO: %s %q", st, text)
	}
	r.k.pk.mu.Lock()
	about := fmt.Sprint(r.k.pk.about)
	r.k.pk.mu.Unlock()
	if !strings.Contains(about, "pancakes") {
		t.Errorf("the procedure's words: %s", about)
	}
	if err := r.k.UnloadPackage("griddle-plugin"); err != nil {
		t.Fatal(err)
	}
	var over bool
	for _, c := range r.crossings() {
		over = over || strings.Contains(c.What, "of griddle is over: the plugin was taken away")
	}
	if !over {
		t.Errorf("her director was not told its procedure is over")
	}
	if st, text := card.Call(context.Background(), map[string]any{"intent": "NEXT"}); st != "refused" || !strings.Contains(text, "off") {
		t.Errorf("off: %s %q", st, text)
	}
	load()
	if st, text := card.Call(context.Background(), map[string]any{"intent": "GO"}); st != "done" {
		t.Errorf("on again: %s %q", st, text)
	}
}

// What a package had going when she stopped ended with her restart, and she says so, once.
func TestWhatWasGoingEndsWithHerRestart(t *testing.T) {
	r := packageRig(t)
	r.k.Log.Append(r.k.Cfg.Now(), "packages", "going", "", "", map[string]any{"p3": map[string]string{"plugin": "griddle", "about": "pancakes"},
		"p4": "griddle"}, 1) // p4: a row as 0.6's (the plugin's name alone)
	if err := r.k.LoadPackage(PluginPackage{Pkg: griddlePackage(t, "griddle")}); err != nil {
		t.Fatal(err)
	}
	if rows := r.packageRows("ended-at-restart"); len(rows) != 1 || fmt.Sprint(rows[0]["said"]) != "[griddle the pancakes (griddle)]" ||
		fmt.Sprint(rows[0]["procedures"]) != "[griddle p3 griddle p4]" {
		t.Errorf("not said, or said with its ids: %+v", rows)
	}
	if e, ok, _ := r.k.Log.Latest(context.Background(), "packages", "going"); !ok || string(e.Data) != "{}" {
		t.Errorf("still kept as going: %s", e.Data)
	}
	mod := &fakeModule{}
	mod.answer.Store(`{"atoms": ["ready"]}`)
	r.k.UnloadPackage("griddle")
	if err := r.k.LoadPackage(PluginPackage{Plugin: "griddle", Pkg: griddlePackage(t, "griddle"), Read: mod.read}); err != nil {
		t.Fatal(err)
	}
	if st, text := r.packageCard(t, "griddle").Call(context.Background(), map[string]any{"intent": "GO", "dish": "pancakes"}); st != "done" {
		t.Fatalf("GO: %s %q", st, text)
	}
	if e, _, _ := r.k.Log.Latest(context.Background(), "packages", "going"); !strings.Contains(string(e.Data), `"about":"pancakes"`) {
		t.Errorf("kept without its words: %s", e.Data)
	}
}

// A wait a package's procedure begins is a timer of hers; its ring tells her director the wait is over. Any other of
// her own proposals is dropped, as before a host carried any.
func TestAPackagesWaitIsHerTimer(t *testing.T) {
	r := packageRig(t)
	r.k.pk.mu.Lock()
	r.k.pk.going, r.k.pk.about = map[string]string{"p9": "griddle", "p8": "griddle"}, map[string]string{"p9": "pancakes"}
	r.k.pk.mu.Unlock()
	subject := "the pancakes: flip"
	if !r.k.carryWait(ontolink.Proposal{Ticket: ontolink.Ticket{Deed: "begin", Class: "timer", Plugin: "timers", Verb: "SET"},
		Frame: ontolink.Frame{"for": "p9", "wait": "w1", "minutes": "5", "step": "flip"}}) {
		t.Fatal("a wait was not carried")
	}
	waitFor := func(kind string) map[string]any {
		for i := 0; i < 50; i++ {
			if rows := r.packageRows(kind); len(rows) > 0 {
				return rows[len(rows)-1]
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("no %s row", kind)
		return nil
	}
	if w := waitFor("wait"); w["timer"] != "done" {
		t.Errorf("its timer: %+v", w)
	}
	if sum := r.k.Timers.Summary(); !strings.Contains(sum, subject) || strings.Contains(sum, "w1") || strings.Contains(sum, "p9") {
		t.Errorf("her timers say: %s", sum) // the person's words, the ids the host's
	}
	r.k.pk.mu.Lock()
	if w := r.k.waitWords(ontolink.Frame{"for": "p8", "wait": "w1"}); w != "the griddle" {
		t.Errorf("a procedure begun without words: %q", w)
	}
	if w := r.k.waitWords(ontolink.Frame{"for": "p9", "wait": "w2", "step": "flip"}); w != "the pancakes: flip (2)" {
		t.Errorf("a second wait of the same words: %q", w)
	}
	r.k.pk.mu.Unlock()
	r.k.waitRang(subject)
	if w := waitFor("wait-over"); w["for"] != "p9" || w["wait"] != "w1" {
		t.Errorf("told: %+v", w)
	}
	if r.k.carryWait(ontolink.Proposal{Ticket: ontolink.Ticket{Deed: "begin", Class: "airing"}, Frame: ontolink.Frame{}}) {
		t.Errorf("CONTROL: another proposal was carried")
	}
	waitFor("not-carried")
}

// A plugin off at her start has its card in her voice already (from its certified files), saying it is off until it
// is turned on. CONTROL: files that are not the pinned ones make no card.
func TestAnOffPluginsCardIsThereAndSaysItIsOff(t *testing.T) {
	r := packageRig(t)
	pkg := griddlePackage(t, "griddle")
	bad := pkg
	bad.SHA256 = strings.Repeat("0", 64)
	if err := r.k.PackageCard(PluginPackage{Plugin: "griddle-plugin", Pkg: bad}); err == nil || len(r.k.PackageTools(FromVoice)) != 0 {
		t.Fatalf("CONTROL: a card from unpinned files: %v", err)
	}
	if err := r.k.PackageCard(PluginPackage{Plugin: "griddle-plugin", Pkg: pkg}); err != nil {
		t.Fatal(err)
	}
	card := r.packageCard(t, "griddle")
	if st, text := card.Call(context.Background(), map[string]any{"intent": "NEXT"}); st != "refused" || !strings.Contains(text, "off") {
		t.Errorf("off: %s %q", st, text)
	}
	mod := &fakeModule{}
	mod.answer.Store(`{"atoms": ["ready"]}`)
	if err := r.k.LoadPackage(PluginPackage{Plugin: "griddle-plugin", Pkg: pkg, Read: mod.read}); err != nil {
		t.Fatal(err)
	}
	if st, text := card.Call(context.Background(), map[string]any{"intent": "GO"}); st != "done" {
		t.Errorf("the same card, on: %s %q", st, text)
	}
	if n := len(r.k.PackageTools(FromVoice)); n != 1 {
		t.Errorf("%d cards", n)
	}
}
