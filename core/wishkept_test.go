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
	"answered", "wayless", "unexplained", "opening", "relook", "retrying", "seeking", "blind", "going"}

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
	out = ask(t, r, append(slices.Clone(read), "at("+x[1]+",here)", done)...)
	t.Logf("%s: out %v", done, picked(out, shown...))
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
