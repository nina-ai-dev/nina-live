package core

import (
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// What her rules concluded is said in their own sentences (docs/design/narration-in-the-loop.md): each fired rule's
// %% sentence bound from its ground name, a slot in the person's own words (a nameless class's too), a class's name
// in words; a rule that consumed a person's word says so; its probability is not said. What a question left is said
// through its why-cone only: a rule that left nothing of it (the director's routing) is not said, nor a qui rule that
// only moved the director on. An idea's reason is its own cone, without its own sentence. CONTROLS: the routing
// rule's, the stage step's and the idea's own sentences are absent where they must be; no "unnamed", no underscore,
// no "% sure".
func TestTheNarrationIsTheRulesOwnSentences(t *testing.T) {
	r := newRig(t, tasks.All)
	r.k.loopTellAs(thePerson, "called_unnamed_a", "the dog barking", calledStands)
	r.k.loopTellAs(thePerson, "going_unnamed_a", "here", goingStands)
	said, _ := r.k.loopStanding()
	t.Logf("standing: %v", said)
	fired := []ontolink.Fired{
		{Kind: "clause", Rule: "notice[Q=noise,L=high]", Doc: "{Q} is {L} here: why?",
			Consume: []string{"level_is(noise,here,high)"}, Produce: []string{"why(noise,high)"}},
		{Kind: "clause", Rule: "supposed_local[Q=noise,L=high,C=unnamed_a]", Doc: "{Q} is {L} here: a {C} is going on here, by my own judgement.",
			Consume: []string{"why(noise,high)", "at(unnamed_a,here)"}, Produce: []string{"cause(noise,high,unnamed_a,here)"}, P: 0.5},
		{Kind: "clause", Rule: "route[K=ask_lights]", Doc: "I hand it to the lights.", Produce: []string{"routed(lights)"}},
		{Kind: "link", Rule: "price_remedy[T=named]", Doc: "The current cause's options are ready to price.",
			Consume: []string{"cause(noise,high,unnamed_a,here)"}, Produce: []string{"remedy_active(noise)"}},
		{Kind: "clause", Rule: "by_opposing[K=water_heater]", Doc: "A {K} pushes it the other way.",
			Consume: []string{"remedy_active(noise)"}, Produce: []string{"remedy_option(begin,water_heater)"}},
		{Kind: "clause", Rule: "own[D=begin,K=water_heater]", Doc: "I {D} the {K}.",
			Consume: []string{"remedy_option(begin,water_heater)"}, Produce: []string{"propose(begin,water_heater)"}},
	}
	ts := r.k.loopNarration(fired)
	all := strings.Join(lines(ts), " | ")
	t.Logf("narration: %s", all)
	if strings.Contains(all, "unnamed") || strings.Contains(all, "_") || strings.Contains(all, "sure") || strings.Contains(all, "{") {
		t.Errorf("CONTROL: a class's own name, an underscore, a probability or a slot said: %s", all)
	}
	if !strings.Contains(all, "noise is high here: a dog barking is going on here, by my own judgement (on a person's word, not read).") {
		t.Errorf("the judgement, in the rule's sentence and the person's words: %s", all)
	}
	left := []string{"cause(noise,high,unnamed_a,here)", "propose(begin,water_heater)"}
	cone := strings.Join(coneLines(ts, left...), " | ")
	t.Logf("cone: %s", cone)
	if !strings.Contains(cone, "why?") || !strings.Contains(cone, "I begin the water heater.") || !strings.Contains(cone, "A water heater pushes") {
		t.Errorf("what the question left, through its cone: %s", cone)
	}
	if strings.Contains(cone, "I hand it to the lights") || strings.Contains(cone, "ready to price") {
		t.Errorf("CONTROL: the routing rule or the stage step said: %s", cone)
	}
	reason := strings.Join(chainTo(ts, "propose(begin,water_heater)"), " | ")
	if !strings.Contains(reason, "a dog barking is going on here") || strings.Contains(reason, "I begin the water heater") || strings.Contains(reason, "ready to price") {
		t.Errorf("the idea's reason: its cone, without itself or the stage step: %s", reason)
	}
	if got := chainTo(ts, "propose(open,door)"); got != nil {
		t.Errorf("CONTROL: an idea no rule left has no reason: %v", got)
	}
}

// The rules a question fired reach only that question's narration (review part 2, the late path): while her loop
// tells her director, a request her link asks meanwhile (another cause) is not its; told late, a question's
// Considered takes its own and never another's. CONTROLS: a question with no Considered is replaced by the next;
// taken once.
func TestFiredRulesAreKeptWithTheirQuestion(t *testing.T) {
	r := newRig(t, tasks.All)
	k := r.k
	a := []ontolink.Fired{{Rule: "a"}}
	b := []ontolink.Fired{{Rule: "b"}}
	k.loop.mu.Lock()
	k.loop.lifting++
	k.loop.got = loopGot{}
	k.loop.mu.Unlock()
	k.loopFired(worldCause, a)
	k.loopFired("her request (the lights)", b)
	k.loop.mu.Lock()
	got := k.loop.got.fired
	k.loop.lifting--
	k.loop.mu.Unlock()
	if len(got) != 1 || got[0].Rule != "a" {
		t.Errorf("her loop's question: its own rules only, got %v", got)
	}
	k.loopFired("the world (told late)", a)
	if f := k.takeLateFired("a level read (told late)"); f != nil {
		t.Errorf("another question's rules taken: %v", f)
	}
	k.loopFired("a level read (told late)", b)
	if f := k.takeLateFired("a level read (told late)"); len(f) != 1 || f[0].Rule != "b" {
		t.Errorf("a late question's own rules: %v", f)
	}
	if f := k.takeLateFired("a level read (told late)"); f != nil {
		t.Errorf("CONTROL: taken twice: %v", f)
	}
	if f := k.takeLateFired("the world (told late)"); f != nil {
		t.Errorf("CONTROL: a question with no Considered was not replaced: %v", f)
	}
}

// A conclusion of her rules that stands is a statement in the world by her rules, the ground rule kept and not its
// sentence (review part 2): said from the director's sentence when it is read; a word the person gives later
// reaches it; a level read anew that moved takes it back. CONTROLS: the statement holds no sentence; with no
// sentence from the director nothing is said; after the level moved it is no longer in the world.
func TestAConclusionStandsInTheWorldAsItsRule(t *testing.T) {
	r := newRig(t, tasks.All)
	k := r.k
	k.loopTellAs(thePerson, "level_freshness_here", "low", levelStands)
	rule := "local[Q=freshness,L=low,C=unnamed_a]"
	k.loopConclude(told{rule: rule, consume: []string{"why(freshness,low)", "at(unnamed_a,here)"}}, holdStands)
	stmt := func() (v string) {
		h := k.World.Home
		h.W.Lock()
		defer h.W.Unlock()
		for _, s := range h.W.Tolds(k.Cfg.Now()) {
			if s.Relation == concludedRel+rule && s.Who == herRules {
				v = s.Value
			}
		}
		return v
	}
	if v := stmt(); !strings.HasPrefix(v, rule+"|") || strings.Contains(v, "going on") {
		t.Fatalf("the statement: the rule and what it consumed, no sentence: %q", v)
	}
	before := strings.Join(k.loopConclusions(), " | ")
	k.loopTellAs(thePerson, "called_unnamed_a", "the pan frying", calledStands)
	k.loopTellAs(thePerson, "going_unnamed_a", "here", goingStands)
	after := strings.Join(k.loopConclusions(), " | ")
	t.Logf("before the word: %s; after: %s", before, after)
	if !strings.Contains(after, "freshness is low here: a pan frying is going on here") || !strings.Contains(after, "on a person's word") {
		t.Errorf("the person's later word reaches what stands: %q", after)
	}
	if strings.Contains(after, "unnamed") || strings.Contains(after, "{") {
		t.Errorf("a class's own name or a slot said: %q", after)
	}
	sentence := k.gate.L.Sentence
	k.gate.L.Sentence = func(string) string { return "" }
	if got := k.loopConclusions(); len(got) != 0 {
		t.Errorf("CONTROL: said without the director's sentence: %v", got)
	}
	k.gate.L.Sentence = sentence
	k.loopTellAs(thePerson, "level_freshness_here", "fair", levelStands)
	if got := k.loopConclusions(); len(got) != 0 || stmt() != "" {
		t.Errorf("CONTROL: it stands after the level moved: %v %q", got, stmt())
	}
}
