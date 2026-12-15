package core

import (
	"fmt"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"github.com/sky-valley/pi/ai/providers"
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

// Step 3 (rules-run-on, steps/step3-design.md): her real director keeps only the pursuit unit's own predicates (and
// going), as her director declares them (nina-narratives devices/director/keeps.yaml); everything else a question
// leaves is taken away after it, and the readings (levels, what goes on) are given again with each question, as her
// host gives them. These were the CHECK's evidence ("the unit under a wipe", steps/step3-check.md); with her rules on
// main they are the contract, run on her catalog as it is built. NINA_WISH_NARRATIVES=<checkout>: on that checkout's
// devices and ontology instead (copied and built in the test).
// NINA_WISH_KEEP_MORE=cause,because keeps those too: the diagnosis that the wipe of the cause is what stops the unit.
var pursuitKept = []string{"pursuing", "budget", "patience", "awaits", "serves", "waits_on", "doing", "asks", "asked_for", "closed",
	"answered", "wayless", "unexplained", "opening", "relook", "retrying", "seeking", "blind", "looked", "going"}

// againKept: what the again unit keeps (behavior/again, wave B: an alert said, until her host tells its span over),
// declared after the pursuit unit's.
var againKept = []string{"alerted"}

// evidenceKept: what the qualities unit keeps (behavior/qualities, ledger X9: a person's word about a level, until a
// reading of it moves after it).
var evidenceKept = []string{"level_word"}

// wishExtraKept: kept beside the unit's own (a diagnosis: NINA_WISH_KEEP_MORE=cause,because)
var wishExtraKept []string

func init() {
	if v := os.Getenv("NINA_WISH_KEEP_MORE"); v != "" {
		wishExtraKept = strings.Split(v, ",")
	}
}

// wishRig: a rig on a copy of her catalog, rules.keep on; her director declares what it keeps (keeps.yaml: pursuitKept).
func wishRig(t *testing.T, cfg ...func(*Config)) *rig {
	t.Helper()
	return wishOpen(t, wishCatalog(t), cfg...)
}

// wishPlace: a copy of her catalog, its ontology, and her log: a second rig on it is her restart.
type wishPlace struct{ root, ontology, log string }

// wishCatalog: the copy; facts: a fixture's facts, NOT her knowledge, added to the copy's ontology and built (the
// experiment's fixture-lasting: a lasting way, which her tables do not give).
func wishCatalog(t *testing.T, facts ...string) wishPlace {
	t.Helper()
	src, err := filepath.Abs("../catalog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "domains", "build")); err != nil {
		rigenv.Missing(t, "the composition's image is not built (./build.sh)")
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
	if len(facts) > 0 {
		if ontology == "" {
			if out, err := exec.Command("cp", "-rL", ontologyDir(t), filepath.Join(root, "ontology")).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			ontology = filepath.Join(root, "ontology")
		}
		at := filepath.Join(ontology, "behavior", "remedy", "facts.llp")
		was, err := os.ReadFile(at)
		if err != nil {
			t.Fatal(err)
		}
		text, added := string(was), []string{}
		for _, f := range facts {
			if out, ok := strings.CutPrefix(f, "-"); ok { // taken out of the copy (a chain the fixture's deed joins)
				if !strings.Contains(text, out) {
					t.Fatalf("the fixture takes out %q, which her remedy facts do not have", out)
				}
				text = strings.Replace(text, out, "", 1)
				continue
			}
			added = append(added, f)
		}
		text += fmt.Sprintf("\n%% A TEST'S FIXTURE (nina-live core), not her knowledge.\n%s\n", strings.Join(added, "\n"))
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		os.RemoveAll(filepath.Join(root, "domains", "build"))
		b := exec.Command(os.Getenv("METISC"), "build", ".")
		b.Dir = filepath.Join(root, "domains")
		if out, err := b.CombinedOutput(); err != nil {
			t.Fatalf("metisc build with %v: %v: %s", facts, err, out)
		}
	}
	declared := filepath.Join(root, "domains", "director", "keeps.yaml")
	b, err := os.ReadFile(declared)
	if err != nil {
		t.Fatalf("her director declares no keeps.yaml: %v", err)
	}
	if want := "keeps: [" + strings.Join(append(append(slices.Clone(pursuitKept), againKept...), evidenceKept...), ", ") + "]"; !strings.Contains(string(b), want) {
		t.Fatalf("her director's keeps.yaml is not the pursuit unit's (%s): %s", want, b)
	}
	if len(wishExtraKept) > 0 {
		keeps := "keeps: [" + strings.Join(append(append(append(slices.Clone(pursuitKept), againKept...), evidenceKept...), wishExtraKept...), ", ") + "]\n"
		if err := os.WriteFile(declared, []byte(keeps), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if ontology == "" {
		ontology = ontologyDir(t)
	}
	return wishPlace{root: root, ontology: ontology, log: filepath.Join(t.TempDir(), "nina.db")}
}

// wishOpen: her rig on that place, rules.keep on.
func wishOpen(t *testing.T, w wishPlace, cfg ...func(*Config)) *rig {
	t.Helper()
	old := rigRoot
	rigRoot = w.root
	defer func() { rigRoot = old }()
	withOntology(t, w.ontology)
	rigLog, rigConfig = w.log, func(c *Config) {
		c.RulesKeep = true
		for _, f := range cfg {
			f(c)
		}
	}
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
	toolDeed(r, "done") // the rig has no member's verb for a dehumidifier: a plugin's tool carries it, or it is unreachable
	r.faux.SetResponses([]providers.FauxResponseStep{call("fakehome_dehumidifier", map[string]any{"on": true}), providers.FauxStatic(say("It runs."))})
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

// A row of the experiment's matrix that ended in silence: the cause is known (a storm keeps it loud) and her rules pool
// no way for it (weather is no function of hers to end, and nothing of hers lowers noise). The look asks for a next
// step; her host gives it at once, in the same question, and her stop is said there. EXPECTED: given_up(wish, noise,
// fair, stuck) out of the wish's own question, two questions written (the wish, the step), nothing of the pursuit
// kept after it. (It was dry air under a dehumidifier until a running function that is the cause was eased by its end:
// nina-narratives end-the-cause; her pursuit traces 26 and 27 moved the same way.)
func TestUnderTheWipeNoWayPooled(t *testing.T) {
	r := wishRig(t)
	out := ask(t, r, "level_is(noise,here,high)", "at(storm,here)", "wish(noise)")
	t.Logf("wish:      out %v", picked(out, append(shown, "given_up(", "step_wanted", "looked(")...))
	t.Logf("           kept %v", kept(r))
	if !slices.Contains(out, "given_up(wish,noise,fair,stuck)") {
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
