package core

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// The loop (core/loop.go): what is said of the world is lifted to her rules, stands, and is answered across units.
func TestWhatIsSaidOfTheWorldGoesThroughHerRules(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil {
		t.Skip("no ontology to read, or the ontology is off")
	}
	call := func(a map[string]any) string {
		t.Helper()
		status, text := tool.Call(context.Background(), a)
		t.Logf("%v\n  → %s: %s", a, status, text)
		if status != "done" {
			t.Fatalf("%v: %s: %s", a, status, text)
		}
		return text
	}
	// nothing is going on: her rules know no cause, and say whose it is to find out
	if got := call(map[string]any{"what": "is", "quality": "humidity", "level": "high"}); !strings.Contains(got, "know no cause") {
		t.Fatalf("humidity high with nothing going on: %s", got)
	}
	// what was said stands, before a sensor's reading, in every later question
	if w := r.k.loopWorld([]string{"level_is(humidity,here,fair)", "quiet"}); !slices.Contains(w, "level_is(humidity,here,high)") ||
		slices.Contains(w, "level_is(humidity,here,fair)") || !slices.Contains(w, "quiet") {
		t.Fatalf("the world with what was said laid over it: %v", w)
	}
	// cooking is said to go on: the question her rules could not answer is asked again by itself, and has a cause now,
	// from another unit; asked once more, it is answered the same and no longer open
	if got := call(map[string]any{"what": "going", "occurrence": "cooking"}); !strings.Contains(got, "a cooking is going on here") {
		t.Fatalf("cooking said while a question was open: her rules did not ask themselves again: %s", got)
	}
	if got := call(map[string]any{"what": "why", "quality": "humidity"}); !strings.Contains(got, "a cooking is going on here") {
		t.Fatalf("humidity high while cooking: %s", got)
	}
	if got := r.k.loopAsks(nil); len(got) != 0 {
		t.Fatalf("answered, and still open: %v", got)
	}
	// CONTROL: a sensor's high stands against a word said before it, and against one said after it
	if w := r.k.loopWorld([]string{"level_is(humidity,here,low)"}); slices.Contains(w, "level_is(humidity,here,high)") || !slices.Contains(w, "level_is(humidity,here,low)") {
		t.Fatalf("a read low against a said high: %v", w)
	}
	if status, text := tool.Call(context.Background(), map[string]any{"what": "other", "words": "the window is open"}); status != "done" || !strings.Contains(text, "no word for this") {
		t.Fatalf("what the vocabulary cannot say: %s: %s", status, text)
	}
	// CONTROL: over, and it stands no longer
	call(map[string]any{"what": "over", "occurrence": "cooking"})
	if w := r.k.loopWorld(nil); slices.Contains(w, "at(cooking,here)") {
		t.Fatalf("cooking is over, and still stands: %v", w)
	}
	// an end: wanted otherwise than it is
	// a mild idea of hers whose verb needs which one is meant (ON, and no light named): it is offered for the person's
	// word, not said as done (localhost, 2026-12-11; since HOME-MODEL.md §10 step 7 her member devices' ON, offered
	// without a try: the lights card's mapper had tried it and found no one light)
	// (since 7927da6 a cannot is said "on the person's word"; CONTROL: nor is she told she is on it)
	if got := call(map[string]any{"what": "wanted", "quality": "light", "level": "high"}); !strings.Contains(got, "on the person's word") ||
		strings.Contains(got, "did it just now") || strings.Contains(got, "that you are on it") {
		t.Fatalf("brighter, and no light named: %s", got)
	}
	call(map[string]any{"what": "coming", "occurrence": "storm"})
	// the world changed and nobody asked: her idea is hers to say, once, and what stands is read back after a restart
	out := []string{"cause(humidity,high,cooking,here)", "propose(begin,airing)"} // (the lighting was offered in an answer above: not again)
	r.k.loopConcluded("the humidity here high now", nil, out, loopGot{}, true)
	r.k.loopConcluded("the humidity here high now", nil, out, loopGot{}, true)
	var hows []string
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "idea" {
			var d struct{ How string }
			json.Unmarshal(e.Data, &d)
			hows = append(hows, d.How)
		}
		return nil
	}, "ontology")
	if n := len(hows); n < 2 || hows[n-2] == "offered before" || hows[n-1] != "offered before" {
		t.Fatalf("her own idea, concluded twice (said or kept once, then not again): %v", hows)
	}
	if slices.Contains(hows, "done") {
		t.Fatalf("CONTROL: done, and no light was named: %v", hows)
	}
	// what was said is her semantic world's: a person's word about the place, with the turn and its end
	homeOf(r.k.World).W.Lock()
	told := homeOf(r.k.World).W.Tolds(r.k.Cfg.Now())
	homeOf(r.k.World).W.Unlock()
	if !slices.ContainsFunc(told, func(s semworld.Statement) bool {
		return s.About == Place && s.Relation == "coming_storm" && s.Until > 0
	}) {
		t.Fatalf("the world's statements about the place: %+v", told)
	}
	if w := r.k.loopWorld(nil); !slices.Contains(w, "coming(storm)") || !slices.Contains(w, "level_is(humidity,here,high)") {
		t.Fatalf("what stands, read back from the world: %v", w)
	}
	if got := r.k.loopEnd("light"); got != "high" {
		t.Fatalf("the end wanted before a restart: %q", got)
	}
	if status, text := tool.Call(context.Background(), map[string]any{"what": "is", "quality": "mood", "level": "high"}); status != "error" {
		t.Fatalf("CONTROL: a quality her ontology does not have: %s: %s", status, text)
	}
}

// What her director holds as begun is a reading of every question (at: goes on here), with what was said.
func TestWhatGoesOnIsAReadingForHerRules(t *testing.T) {
	r := newRig(t, tasks.All)
	if _, ok := r.k.ConsiderTool(); !ok || r.k.gate == nil {
		t.Skip("no ontology to read, or the ontology is off")
	}
	r.k.loopGoingRead() // the first look: nothing has just begun
	r.k.loop.mu.Lock()
	r.k.loop.going = map[string]string{"cooking": "here"}
	r.k.loop.mu.Unlock()
	if w := r.k.loopWorld([]string{"quiet"}); !slices.Contains(w, "at(cooking,here)") || !slices.Contains(w, "quiet") {
		t.Fatalf("her world while cooking goes on: %v", w)
	}
	if got := r.k.knownOnly([]string{"at(cooking,here)", "no_such_reading(x)", "quiet"}); slices.Contains(got, "no_such_reading(x)") || len(got) != 2 {
		t.Fatalf("CONTROL: a reading her rules do not know is never put to her director: %v", got)
	}
}

// A domain's own advice is an idea of hers: her director is asked, and she offers it once with the verb that does it;
// a rule no row names is the domain's own to say, as before.
func TestADomainsAdviceIsAnIdeaOfHers(t *testing.T) {
	r := newRig(t, tasks.All)
	r.k.loop.mu.Lock()
	rows := len(r.k.loop.advice)
	r.k.loop.mu.Unlock()
	if r.k.gate == nil || rows == 0 {
		t.Skip("the ontology is off, or its table has no advice")
	}
	advice := metishome.Reasoning{Domain: "air", Kind: "event", Text: "It turned cold outside: shall I switch winter mode on?",
		Line: "air noticed: It turned cold outside: shall I switch winter mode on?", Reply: map[string]any{"ref": map[string]any{"event": "cold_advice[U=u1]"}}}
	r.k.reasoning(advice)
	r.k.reasoning(advice)
	r.k.reasoning(metishome.Reasoning{Domain: "air", Kind: "event", Text: "x", Line: "air noticed: x", Reply: map[string]any{"ref": map[string]any{"event": "fan_night[U=u1]"}}})
	var hows []string
	deadline := time.Now().Add(10 * time.Second)
	for len(hows) < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		hows = nil
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "advice" {
				var d struct{ How string }
				json.Unmarshal(e.Data, &d)
				hows = append(hows, d.How)
			}
			return nil
		}, "ontology")
	}
	sort.Strings(hows)
	t.Logf("advice: %v", hows)
	if len(hows) != 2 || !strings.HasPrefix(hows[0], "done") || hows[1] != "offered before" {
		t.Fatalf("the air's advice, fired twice (done by her once, then offered and not done again): %v", hows)
	}
	// CONTROL: done means carried out: the unit the rule fired for was reached by the member's verb, once
	// (localhost, 2026-12-11: every proposal of hers was dropped by her host and said as done)
	var carried []string
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "carried" {
			var d struct{ Verb, Status, Text string }
			json.Unmarshal(e.Data, &d)
			carried = append(carried, d.Verb+" "+d.Status+": "+d.Text)
		}
		return nil
	}, "ontology")
	if len(carried) != 1 || !strings.HasPrefix(carried[0], "WINTER_ON done") || !strings.Contains(carried[0], "bedroom ventilation") {
		t.Fatalf("the advice said as done, and carried out: %v", carried)
	}
}

// Each idea of hers is offered with its own reason (localhost, 2026-12-11: "I would like it brighter" while cooking
// had made the air stale; her rules proposed the lighting and the airing, and the airing was offered "because the
// light is wanted high"). An idea's reason is the chain of her rules' own sentences that led to it in the beat
// (docs/design/narration-in-the-loop.md): the airing's runs through the cooking, the lighting's through the light
// wanted. CONTROLS: neither has the other's; with no rule behind an idea (its atoms alone), it has no reason at all,
// never a host's sentence.
func TestEachIdeaIsOfferedWithItsOwnReason(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil {
		t.Skip("no ontology to read, or the ontology is off")
	}
	for _, a := range []map[string]any{{"what": "is", "quality": "freshness", "level": "low"}, {"what": "going", "occurrence": "cooking"},
		{"what": "wanted", "quality": "light", "level": "high"}} {
		st, text := tool.Call(context.Background(), a)
		t.Logf("%v → %s: %s", a, st, text)
	}
	r.k.loop.mu.Lock()
	airing, lighting := r.k.loop.ideas["begin,airing"], r.k.loop.ideas["begin,lighting"]
	r.k.loop.mu.Unlock()
	if airing == nil || lighting == nil {
		t.Fatalf("ideas: %v", r.k.loop.ideas)
	}
	t.Logf("airing: %s\nlighting: %s", airing.words, lighting.words)
	before := func(w string) string {
		b, _, _ := strings.Cut(w, ". It is")
		b, _, _ = strings.Cut(b, ". You did")
		return b
	}
	if a := before(airing.words); !strings.Contains(a, "because: ") || !strings.Contains(a, "cooking") || strings.Contains(a, "light") {
		t.Errorf("the airing's reason: %s", a)
	}
	if l := before(lighting.words); !strings.Contains(l, "because: ") || !strings.Contains(l, "light") || strings.Contains(l, "cooking") {
		t.Errorf("the lighting's reason: %s", l)
	}
	r2 := newRig(t, tasks.All)
	r2.k.loopConcluded("a test", nil, []string{"cause(freshness,low,cooking,here)", "propose(begin,airing)"}, loopGot{}, false)
	r2.k.loop.mu.Lock()
	bare := r2.k.loop.ideas["begin,airing"]
	r2.k.loop.mu.Unlock()
	if bare == nil || strings.Contains(bare.words, "because") {
		t.Errorf("CONTROL: an idea with no rule behind it: %+v", bare)
	}
}

// Her search asks no person (its goal): what her rules tell it is to read on, not to ask the person (localhost,
// 2026-12-11).
func TestHerSearchIsNotToldToAskThePerson(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil {
		t.Skip("no ontology to read, or the ontology is off")
	}
	ctx := context.WithValue(context.Background(), loopSearching{}, true)
	status, text := tool.Call(ctx, map[string]any{"what": "is", "quality": "humidity", "level": "high"})
	if status != "done" || !strings.Contains(text, "know no cause") || strings.Contains(text, "ask the person") {
		t.Fatalf("her search, told what her rules make of it: %s: %s", status, text)
	}
	// CONTROL: a person's turn is still told to ask them
	r2 := newRig(t, tasks.All)
	tool2, _ := r2.k.ConsiderTool()
	if _, text := tool2.Call(context.Background(), map[string]any{"what": "is", "quality": "humidity", "level": "high"}); !strings.Contains(text, "ask the person") {
		t.Fatalf("a person's turn: %s", text)
	}
}

// A why is asked at the level the home has (read, or said and standing), not at the one the asker's words carry
// (localhost, 2026-12-11: "why is it so humid?" where it read fair asked why(humidity,high) and took up a pursuit).
func TestAWhyIsAskedAtTheHomesLevel(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil {
		t.Skip("no ontology to read, or the ontology is off")
	}
	tool.Call(context.Background(), map[string]any{"what": "is", "quality": "humidity", "level": "low"})
	_, text := tool.Call(context.Background(), map[string]any{"what": "why", "quality": "humidity", "level": "high"})
	if strings.Contains(text, "being high") {
		t.Fatalf("why high, where low stands: %s", text)
	}
	// CONTROL: where the home knows no level, the asker's is asked
	r2 := newRig(t, tasks.All)
	tool2, _ := r2.k.ConsiderTool()
	if _, text := tool2.Call(context.Background(), map[string]any{"what": "why", "quality": "humidity", "level": "high"}); !strings.Contains(text, "being high") {
		t.Fatalf("why high, nothing known: %s", text)
	}
}
