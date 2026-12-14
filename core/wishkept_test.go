package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Step 3's question (rules-run-on, steps/step3-design.md, CHECK "the unit under a wipe"): her real director keeps
// only the pursuit unit's own predicates (and going); everything else a question leaves is taken away after it, and
// the readings (levels, what goes on) are given again with each question, as her host gives them.
//
// These two tests are the CHECK's evidence, not yet a contract: on her rules as they are (nina-narratives dfa0b67)
// both FAIL, and that is the finding (steps/step3-check.md). With NINA_WISH_NARRATIVES set to a nina-narratives
// checkout that carries the proposed rules they pass (its devices and ontology are copied and built in the test).
// They run only when asked (NINA_WISH_CHECK=1, or NINA_WISH_NARRATIVES): until the rules are accepted, the suite
// stays as it is.
// NINA_WISH_KEEP_MORE=cause,because keeps those too: the diagnosis that the wipe of the cause is what stops the unit.
var pursuitKept = []string{"pursuing", "budget", "patience", "awaits", "serves", "waits_on", "doing", "asks", "closed",
	"answered", "wayless", "unexplained", "opening", "relook", "retrying", "seeking", "blind", "looked", "going"}

// wishExtraKept: kept beside the unit's own (a diagnosis: NINA_WISH_KEEP_MORE=cause,because)
var wishExtraKept []string

func init() {
	if v := os.Getenv("NINA_WISH_KEEP_MORE"); v != "" {
		wishExtraKept = strings.Split(v, ",")
	}
}

// wishRig: a rig on a copy of her catalog whose director declares pursuitKept (keeps.yaml), rules.keep on.
func wishRig(t *testing.T) *rig {
	t.Helper()
	if os.Getenv("NINA_WISH_CHECK") == "" && os.Getenv("NINA_WISH_NARRATIVES") == "" {
		t.Skip("step 3's CHECK evidence: NINA_WISH_CHECK=1 (her rules as they are: fails) or NINA_WISH_NARRATIVES=<checkout>")
	}
	src, err := filepath.Abs("../catalog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "domains", "build")); err != nil {
		t.Skip("the composition's image is not built (./build.sh)")
	}
	root := filepath.Join(t.TempDir(), "catalog")
	if out, err := exec.Command("cp", "-rL", src, root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var ontology string
	if nn := os.Getenv("NINA_WISH_NARRATIVES"); nn != "" { // a scratch copy of her rules: its devices and ontology, built here
		os.RemoveAll(filepath.Join(root, "domains"))
		for _, x := range [][2]string{{"devices", "domains"}, {"ontology", "ontology"}} {
			if out, err := exec.Command("cp", "-rL", filepath.Join(nn, x[0]), filepath.Join(root, x[1])).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
		os.RemoveAll(filepath.Join(root, "domains", "build"))
		b := exec.Command(os.Getenv("METISC"), "build", ".")
		b.Dir = filepath.Join(root, "domains")
		if out, err := b.CombinedOutput(); err != nil {
			t.Fatalf("metisc build: %v: %s", err, out)
		}
		ontology = filepath.Join(root, "ontology")
	}
	keeps := "keeps: [" + strings.Join(append(slices.Clone(pursuitKept), wishExtraKept...), ", ") + "]\n"
	if err := os.WriteFile(filepath.Join(root, "domains", "director", "keeps.yaml"), []byte(keeps), 0o644); err != nil {
		t.Fatal(err)
	}
	old := rigRoot
	rigRoot = root
	defer func() { rigRoot = old }()
	if ontology == "" {
		ontology = ontologyDir(t)
	}
	withOntology(t, ontology)
	rigLog, rigConfig = filepath.Join(t.TempDir(), "nina.db"), func(c *Config) { c.RulesKeep = true }
	defer func() { rigLog, rigConfig = "", nil }()
	r := newRig(t, tasks.Mechanisms{})
	if r.k.gate == nil {
		t.Skip("no gate")
	}
	return r
}

// ask: one question, as her host asks one (nothing carried out), the readings given with it; what it concluded.
func ask(t *testing.T, r *rig, atoms ...string) []string {
	t.Helper()
	var out []string
	var err error
	r.k.Home.Hold(func() { out, err = r.k.gate.L.Consider(ontolink.Frame{}, r.k.knownOnly(atoms)...) })
	if err != nil {
		t.Fatalf("%v: %v", atoms, err)
	}
	sort.Strings(out)
	return out
}

// kept: what her director holds of the pursuit unit's predicates now.
func kept(r *rig) []string {
	var out []string
	for _, a := range r.k.Home.DirectorHolds() {
		n, _, _ := strings.Cut(a, "(")
		if slices.Contains(pursuitKept, n) && n != "going" {
			out = append(out, a)
		}
	}
	return out
}

func picked(atoms []string, prefixes ...string) []string {
	var out []string
	for _, a := range atoms {
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				out = append(out, a)
				break
			}
		}
	}
	return out
}

var shown = []string{"doing(", "asks(", "propose(", "suggest(", "idea(", "given_up(", "satisfied(", "go_on(", "round(",
	"closed(", "relook(", "retrying(", "seeking(", "blind(", "cause(", "because(", "why(", "unexplained("}

// The experiment's trace 05 under the wipe: two ways (the air is damp, cooking goes on, it is dry outside). The first
// way is done and the reading stays high: the member should go on, look again, drop the closed way and send the
// other out. EXPECTED by the experiment (kept everything): a second deed goes out.
func TestUnderTheWipeASecondWay(t *testing.T) {
	r := wishRig(t)
	read := []string{"level_is(humidity,here,high)", "level_is(humidity,outside,fair)", "at(cooking,here)"}
	out := ask(t, r, append(slices.Clone(read), "wish(humidity)")...)
	t.Logf("wish:      out %v", picked(out, shown...))
	t.Logf("           kept %v", kept(r))
	first := picked(out, "doing(", "asks(")
	if len(first) == 0 {
		first = picked(kept(r), "doing(", "asks(")
	}
	if len(first) == 0 {
		t.Fatalf("no first way went out")
	}
	_, x := atomOf(first[0])
	done := "done(" + x[0] + "," + x[1] + ")"
	// the done question through her host's own path (nothing carried out), so what her narration makes of the relook
	// shows: its sentence is one of her lines (her context), never said to the person (the controller, step 3 point 3)
	notes := len(r.v.notes)
	var got loopGot
	var err error
	out, got, err = r.k.loopTold(r.k.gate, false, nil, r.k.knownOnly(append(slices.Clone(read), "at("+x[1]+",here)", done))...)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	text := r.k.loopConcluded("asked: "+done, nil, out, got, true)
	relook := ""
	for _, f := range got.fired {
		if strings.HasPrefix(f.Rule, "way_again") {
			relook = r.k.sayRule(f.Doc, f.Rule, f.Consume, nil)
		}
	}
	t.Logf("%s: out %v", done, picked(out, shown...))
	t.Logf("           the relook's line %q; her answer %q; said %v", relook, text, r.v.notes[notes:])
	if relook != "" {
		for _, n := range r.v.notes[notes:] {
			if strings.Contains(n, relook) || strings.Contains(n, "look again") {
				t.Errorf("the relook was said to the person: %q", n)
			}
		}
	}
	t.Logf("           kept %v", kept(r))
	out = ask(t, r, read...) // a beat with only the readings: her host's next question
	t.Logf("readings:  out %v", picked(out, shown...))
	t.Logf("           kept %v", kept(r))
	second := picked(append(out, kept(r)...), "doing(", "asks(")
	if len(second) == 0 || slices.Contains(second, first[0]) {
		t.Errorf("no second way went out (first %v, now %v)", first, second)
	}
}

// The experiment's trace 04 under the wipe: one way (stale air, cooking), done, and the reading stays low: with no
// other way her own stop is reached. EXPECTED: given_up(wish, freshness, fair, stuck), and nothing of the pursuit
// kept after it (a closed way kept would be closed for the next wish of the same quality).
func TestUnderTheWipeNoOtherWay(t *testing.T) {
	r := wishRig(t)
	read := []string{"level_is(freshness,here,low)", "at(cooking,here)"}
	out := ask(t, r, append(slices.Clone(read), "wish(freshness)")...)
	t.Logf("wish:      out %v", picked(out, shown...))
	t.Logf("           kept %v", kept(r))
	out = ask(t, r, append(slices.Clone(read), "at(airing,here)", "done(begin,airing)")...)
	t.Logf("done:      out %v", picked(out, shown...))
	t.Logf("           kept %v", kept(r))
	stopped := slices.Contains(out, "given_up(wish,freshness,fair,stuck)")
	out = ask(t, r, read...)
	t.Logf("readings:  out %v", picked(out, shown...))
	t.Logf("           kept %v", kept(r))
	if !stopped && !slices.Contains(out, "given_up(wish,freshness,fair,stuck)") {
		t.Errorf("her own stop was not reached")
	}
	if left := kept(r); len(left) > 0 { // a way closed for this wish, kept after it, is closed for the next one too
		t.Errorf("the pursuit is over and her director still keeps %v", left)
	}
}

// A row of the experiment's matrix that ended in silence: the cause is known (dehumidifying makes the air dry) and her
// rules pool no way for it. The look asks for a next step; her host gives it at once, in the same question, and her
// stop is said there. EXPECTED: given_up(wish, humidity, fair, stuck) out of the wish's own question, two questions
// written (the wish, the step), nothing of the pursuit kept after it.
func TestUnderTheWipeNoWayPooled(t *testing.T) {
	r := wishRig(t)
	out := ask(t, r, "level_is(humidity,here,low)", "at(dehumidifying,here)", "wish(humidity)")
	t.Logf("wish:      out %v", picked(out, append(shown, "given_up(", "step_wanted", "looked(")...))
	t.Logf("           kept %v", kept(r))
	if !slices.Contains(out, "given_up(wish,humidity,fair,stuck)") {
		t.Errorf("her stop was not said")
	}
	if slices.Contains(out, stepWanted) {
		t.Errorf("her host was handed the step's request: %v", out)
	}
	if left := kept(r); len(left) > 0 {
		t.Errorf("the pursuit is over and her director still keeps %v", left)
	}
	if n := askedWritten(t, r); n != 2 {
		t.Errorf("%d questions written, want 2 (the wish, its step)", n)
	}
}
