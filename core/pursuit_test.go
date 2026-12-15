package core

import (
	"encoding/json"
	"errors"

	"context"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A smoke test of the recursion's wiring against the real rules (ontology/pursuit): a question taken up with its
// budget, a round that brought nothing and one that brought something, a person asked, and the base case. The live
// cases are the test suite's.
func TestAQuestionIsPursuedUntilACauseIsKnown(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology to read, or one without pursuits")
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
	stands := func(aim, q string, want bool) pursuit {
		t.Helper()
		for i := 0; i < 100; i++ {
			if p, ok := r.k.pursuitOf(aim, q); ok == want && (!want || p.budget != "") {
				return p
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("the %s for %s: stands = %v was wanted; pursuits: %+v", aim, q, want, r.k.pursuits())
		return pursuit{}
	}
	call(map[string]any{"what": "is", "quality": "humidity", "level": "high"})
	if p := stands("question", "humidity", true); p.l != "high" || p.budget != "six" || p.patience != "two" || p.asker != "person" {
		t.Fatalf("the question taken up: %+v", p)
	}
	if v, left, less := r.k.pursuitRound("question", "humidity", "high", ""); v != "go_on" || left != "five" || !less {
		t.Fatalf("a round that brought nothing: %s, %s left, less %v", v, left, less)
	}
	if v, left, less := r.k.pursuitRound("question", "humidity", "high", "learned"); v != "go_on" || left != "four" || less {
		t.Fatalf("a round that brought something: %s, %s left, less %v", v, left, less)
	}
	if v, left, _ := r.k.pursuitRound("question", "humidity", "high", "asked"); v != "awaits" || left != "four" {
		t.Fatalf("a person asked: %s, %s left", v, left)
	}
	if p := stands("question", "humidity", true); p.budget != "four" || p.patience != "two" {
		t.Fatalf("what is left is the world's: %+v", p)
	}
	// the base case: a cause is known
	if got := call(map[string]any{"what": "going", "occurrence": "cooking"}); !strings.Contains(got, "a cooking is going on here") {
		t.Fatalf("cooking said: %s", got)
	}
	stands("question", "humidity", false)
}

// Open words against closed ports: a relative word, an occurrence no class covers, and her model's own judgement of
// it, graded.
func TestOpenWordsReachHerRules(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("toward(") {
		t.Skip("no ontology to read, or one without open words")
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
	call(map[string]any{"what": "is", "quality": "noise", "level": "high"})
	call(map[string]any{"what": "wanted", "quality": "noise", "direction": "less"})
	if p, ok := r.k.pursuitOf("wish", "noise"); !ok || p.l != "fair" {
		t.Fatalf("less noise where it is high is a wish for fair: %+v (stands %v)", p, ok)
	}
	call(map[string]any{"what": "going", "occurrence": "unnamed", "called": "the dog barking"})
	got := call(map[string]any{"what": "supposed", "occurrence": "unnamed", "called": "the dog barking", "quality": "noise", "level": "high"})
	// in her rules' own sentence, its slot in the person's words (never the nameless class's name)
	if !strings.Contains(got, "a dog barking is going on here, by my own judgement") || strings.Contains(got, "unnamed") {
		t.Fatalf("her model's judgement of a nameless occurrence explains, and is graded: %s", got)
	}
	// "that is enough", as her voice says it: no quality, the one wish standing (localhost, 2026-12-11)
	call(map[string]any{"what": "wanted", "direction": "enough"})
	if p, ok := r.k.pursuitOf("wish", "noise"); ok {
		t.Fatalf("enough, and the wish still stands: %+v", p)
	}
}

// A wish with no cause known raises its own question, paid from the wish's budget (three; the wish five): the why its
// lift asked is not a question of its own beside it (localhost, 2026-12-11: "a bit warmer" took up a question of six
// and a wish of eight).
func TestAWishsQuestionIsTheWishs(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology to read, or one without pursuits")
	}
	r.k.loopTellAs(thePerson, "level_temperature_here", "low", levelStands) // felt low (a relative word's), no why asked yet
	tool.Call(context.Background(), map[string]any{"what": "wanted", "quality": "temperature", "level": "fair"})
	var q, w pursuit
	for i := 0; i < 100; i++ {
		q, _ = r.k.pursuitOf("question", "temperature")
		w, _ = r.k.pursuitOf("wish", "temperature")
		if q.budget != "" && w.budget != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // a question of its own would come late (go)
	q, _ = r.k.pursuitOf("question", "temperature")
	w, _ = r.k.pursuitOf("wish", "temperature")
	if q.budget != "three" || w.budget != "five" || w.asker != "person" {
		t.Fatalf("the wish's own question: question %+v, wish %+v; pursuits %+v", q, w, r.k.pursuits())
	}
}

// What stands is shown in the person's own word for a nameless occurrence, never its member's name (localhost,
// 2026-12-11: "unnamed a is going on in the next room").
func TestWhatStandsIsShownInThePersonsWord(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology to read, or one without pursuits")
	}
	if st, txt := tool.Call(context.Background(), map[string]any{"what": "going", "occurrence": "unnamed", "called": "the dog barking"}); st != "done" {
		t.Fatalf("%s %s", st, txt)
	}
	r.k.loopShow()
	var line string
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if strings.Contains(string(e.Data), "said and standing") {
			var d struct{ Text string }
			json.Unmarshal(e.Data, &d)
			line = d.Text
		}
		return nil
	}, "view")
	if !strings.Contains(line, "dog barking is going on") || strings.Contains(line, "unnamed") {
		t.Fatalf("what stands, shown: %q", line)
	}
}

// A wish her rules take up themselves (a cause known: cooking) is still the person's: its asker is kept (localhost,
// 2026-12-11: the wish for less humidity ended with asker "").
func TestAWishHerRulesTookUpIsThePersons(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology to read, or one without pursuits")
	}
	tool.Call(context.Background(), map[string]any{"what": "going", "occurrence": "cooking"})
	tool.Call(context.Background(), map[string]any{"what": "is", "quality": "humidity", "level": "high"})
	tool.Call(context.Background(), map[string]any{"what": "wanted", "quality": "humidity", "direction": "less"})
	var w pursuit
	for i := 0; i < 100 && w.budget == ""; i++ {
		w, _ = r.k.pursuitOf("wish", "humidity")
		time.Sleep(50 * time.Millisecond)
	}
	if w.budget == "" || w.asker != "person" {
		t.Fatalf("the wish: %+v; pursuits %+v", w, r.k.pursuits())
	}
}

// One nameless occurrence named twice in other words is one member ("the dog barking", later "the dog"): a second
// member had no place, and her model's supposition explained nothing (claudia's pass, 2026-12-11: V3).
func TestANamelessOccurrenceIsKnownByPartOfItsWords(t *testing.T) {
	for _, c := range []struct {
		a, b string
		meet bool
	}{
		{"the dog barking", "the dog", true},
		{"dog barking", "Dog", true},
		{"the sourdough", "sourdough proofing", true},
		{"the dog barking", "the drill", false},
		{"", "the dog", false},
		{"the", "the dog", false},
	} {
		if got := wordsMeet(c.a, c.b); got != c.meet {
			t.Errorf("wordsMeet(%q, %q) = %v, want %v", c.a, c.b, got, c.meet)
		}
	}
}

// A wish's acting task asks the home as herself: each call is her own idea, judged by her agency (nina), and a deed of
// hers done is the round's gain (the maintainer, 2026-12-11: the acting task).
func TestAWishsActingTaskAsksAsHerself(t *testing.T) {
	r := newRig(t, tasks.All)
	var air tasks.Tool
	for _, x := range r.k.HomeTools() {
		if x.Name == "home_air" {
			air = x
		}
	}
	if air.Call == nil {
		t.Skip("no home_air in this composition")
	}
	r.k.loop.mu.Lock()
	before := r.k.loop.actedN
	r.k.loop.mu.Unlock()
	ctx := context.WithValue(context.Background(), herOwnTask{}, true)
	status, text := air.Call(ctx, map[string]any{"intent": "ON", "device": "lab ventilation"})
	t.Logf("as herself: %s: %s", status, text)
	r.k.loop.mu.Lock()
	after := r.k.loop.actedN
	r.k.loop.mu.Unlock()
	if status != "done" || after != before+1 {
		t.Fatalf("a mild deed of hers: %s: %s; counted %d → %d (want done, one more)", status, text, before, after)
	}
	asked := false
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "gate" && strings.Contains(string(e.Data), `"role":"nina_task"`) { // her agency decides it as nina (As)
			asked = true
		}
		return nil
	}, "ontology")
	if !asked {
		t.Fatal("the acting task's call was not asked as her acting task's (nina_task, decided as nina)")
	}
	// the same call outside her acting task is the voice's, as before
	if status, _ := air.Call(context.Background(), map[string]any{"intent": "OFF", "device": "lab ventilation"}); status == "" {
		t.Fatal("no answer")
	}
	r.k.loop.mu.Lock()
	again := r.k.loop.actedN
	r.k.loop.mu.Unlock()
	if again != after {
		t.Fatalf("a call outside her acting task counted as hers: %d → %d", after, again)
	}
}

// A relative wish where the home has no reading: the person's word is the reading (less: it is high for them), the
// wish is taken up and its question raised (localhost, 2026-12-11: "too noisy, I would like it quieter" was asked back
// and the wish was lost).
func TestARelativeWishWithNoReadingIsTakenOnTheirWord(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("toward(") {
		t.Skip("no ontology to read, or one without relative words")
	}
	if r.k.loopLevel("noise", "here") != "" {
		t.Skip("the rig reads a noise level")
	}
	st, txt := tool.Call(context.Background(), map[string]any{"what": "wanted", "quality": "noise", "direction": "less"})
	t.Logf("%s %s", st, txt)
	var q, w pursuit
	for i := 0; i < 100 && (q.budget == "" || w.budget == ""); i++ {
		time.Sleep(50 * time.Millisecond)
		q, _ = r.k.pursuitOf("question", "noise")
		w, _ = r.k.pursuitOf("wish", "noise")
	}
	if w.l != "fair" || w.asker != "person" || q.l != "high" || q.budget != "three" || w.budget != "five" {
		t.Fatalf("question %+v, wish %+v", q, w)
	}
}

// Her own task (a search, a wish's acting task) starts no other task (localhost, 2026-12-11: a noise wish's acting
// task called home_escalate as nina, and it was done). CONTROL: the voice's own call is not refused for it.
func TestHerOwnTaskStartsNoOtherTask(t *testing.T) {
	r := newRig(t, tasks.All)
	r.k.Cfg.Escalate = true
	var esc *tasks.Tool
	for _, tl := range r.k.HomeTools() {
		if tl.Name == "home_escalate" {
			esc = &tl
		}
	}
	if esc == nil {
		t.Skip("this catalog has no escalate card")
	}
	args := map[string]any{"intent": "ESCALATE", "goal": "find out why it is loud"}
	for _, ctx := range []context.Context{context.WithValue(context.Background(), herOwnTask{}, true),
		context.WithValue(context.Background(), loopSearching{}, true)} {
		if st, txt := esc.Call(ctx, args); st != "refused" || !strings.Contains(txt, "starts no other") {
			t.Fatalf("her own task's escalate: %s %s", st, txt)
		}
	}
	if _, txt := esc.Call(context.Background(), args); strings.Contains(txt, "starts no other") {
		t.Fatalf("CONTROL: the voice's escalate was refused as her own task's: %s", txt)
	}
}

// A judgement named by a class that is not going on, with words that meet a nameless occurrence that is, is of that
// occurrence (localhost, 2026-12-11: "the dog barking" was unnamed_a; "I think it is the dog barking that makes it so
// loud" came as supposed, occurrence=disruption, words "dog barking": nothing explained the noise).
func TestAJudgementGoesToTheOccurrenceItsWordsMeet(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology to read, or one without pursuits")
	}
	call := func(a map[string]any) string {
		st, txt := tool.Call(context.Background(), a)
		if st != "done" {
			t.Fatalf("%v: %s %s", a, st, txt)
		}
		return txt
	}
	call(map[string]any{"what": "going", "occurrence": "unnamed", "called": "the dog barking", "where": "beside"})
	call(map[string]any{"what": "is", "quality": "noise", "level": "high"})
	got := call(map[string]any{"what": "supposed", "occurrence": "disruption", "words": "dog barking", "quality": "noise", "level": "high"})
	if !strings.Contains(got, "dog barking") || !strings.Contains(got, "your own judgement") {
		t.Fatalf("the judgement, of the dog barking: %s", got)
	}
}

// What already stands, said again, is nothing learned: a round's gain counts what crossed into the world anew
// (localhost, 2026-12-11: a wish's acting task told the wish again with consider, and the round counted it a gain).
// CONTROL: a new value counts.
func TestWhatStoodSaidAgainIsNoGain(t *testing.T) {
	r := newRig(t, tasks.All)
	count := func() int {
		r.k.loop.mu.Lock()
		defer r.k.loop.mu.Unlock()
		return r.k.loop.toldN
	}
	r.k.loopTellAs(thePerson, "wanted_temperature", "fair", levelStands)
	n := count()
	r.k.loopTellAs(herSearch, "wanted_temperature", "fair", levelStands)
	if count() != n {
		t.Fatalf("said again, counted: %d → %d", n, count())
	}
	r.k.loopTellAs(herSearch, "wanted_temperature", "high", levelStands)
	if count() != n+1 {
		t.Fatalf("CONTROL: a new value, not counted: %d → %d", n, count())
	}
}

// A deed barred to her (agency: barred(nina, arm)) asked by her acting task is refused and is no gain (pass 2, case
// 8). A read is no deed of hers either, and is no gain.
func TestHerActingTasksBarredDeedIsRefused(t *testing.T) {
	r := newRig(t, tasks.All)
	tools := map[string]tasks.Tool{}
	for _, x := range r.k.HomeTools() {
		tools[x.Name] = x
	}
	ctx := context.WithValue(context.Background(), herOwnTask{}, true)
	acted := func() int {
		r.k.loop.mu.Lock()
		defer r.k.loop.mu.Unlock()
		return r.k.loop.actedN
	}
	if rt, ok := tools["home_routines"]; ok {
		n := acted()
		st, txt := rt.Call(ctx, map[string]any{"intent": "ARM", "name": "morning"})
		t.Logf("arm, as herself: %s: %s", st, txt)
		if st == "done" || acted() != n {
			t.Fatalf("a barred deed of hers: %s %s; counted %d → %d", st, txt, n, acted())
		}
	}
	if air, ok := tools["home_air"]; ok {
		n := acted()
		st, txt := air.Call(ctx, map[string]any{"intent": "QUERY", "device": "lab ventilation"})
		t.Logf("query, as herself: %s: %s", st, txt)
		if acted() != n {
			t.Fatalf("a read counted as her deed: %s; %d → %d", st, n, acted())
		}
	}
}

// Her own tasks speak as her search, and say no wish: a wish is the person's (localhost, 2026-12-11: a less-humid
// wish's acting task called consider wanted high, and the person's wish for fair became one for high). CONTROL: the
// person's own wanted still stands.
func TestHerOwnTaskSaysNoWish(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil {
		t.Skip("no ontology to read")
	}
	if st, txt := tool.Call(context.Background(), map[string]any{"what": "wanted", "quality": "humidity", "level": "fair"}); st != "done" {
		t.Fatalf("CONTROL: the person's wish: %s %s", st, txt)
	}
	for _, ctx := range []context.Context{context.WithValue(context.Background(), herOwnTask{}, true),
		context.WithValue(context.Background(), loopSearching{}, true)} {
		if st, txt := tool.Call(ctx, map[string]any{"what": "wanted", "quality": "humidity", "level": "high"}); st != "refused" {
			t.Fatalf("her own task's wish: %s %s", st, txt)
		}
	}
	if w := r.k.placeSaid("wanted_humidity"); w != "fair" {
		t.Fatalf("the person's wish became %q", w)
	}
}

// A wish's own question carries the wish's asker; while it is open the wish pays no round of its own (it paid three
// for it), unless a reading shows it as wished; a stopped search's line goes when the level moves (claudia's pass 2,
// open 3-5).
func TestAWishsOpenQuestionIsItsRound(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology to read, or one without pursuits")
	}
	r.k.loopTellAs(thePerson, "level_temperature_here", "low", levelStands)
	tool.Call(context.Background(), map[string]any{"what": "wanted", "quality": "temperature", "level": "fair"})
	var q pursuit
	for i := 0; i < 100 && q.budget == ""; i++ {
		time.Sleep(50 * time.Millisecond)
		q, _ = r.k.pursuitOf("question", "temperature")
	}
	time.Sleep(300 * time.Millisecond)
	q, _ = r.k.pursuitOf("question", "temperature")
	if q.budget == "" || q.asker != "person" {
		t.Fatalf("the wish's question: %+v (want its budget, asker person)", q)
	}
	if !r.k.servedWish("temperature") {
		t.Fatal("the wish is not seen as served by its open question")
	}
	if a := r.k.pursuitEdge("temperature"); a != nil {
		t.Errorf("a reading not as wished charged the wish while its question is open: %v", a)
	}
	for _, a := range r.k.pursuitSaid() {
		if strings.HasPrefix(a, "round(wish,") {
			t.Errorf("something said charged the wish while its question is open: %v", a)
		}
	}
	r.k.loopTellAs(thePerson, "level_temperature_here", "fair", levelStands)
	if a := r.k.pursuitEdge("temperature"); len(a) == 0 {
		t.Error("a reading as wished is no round of the wish")
	}
	// her search for why it was low stopped: its line stands while it is low, and goes when it moves
	r.k.loopTellAs(thePerson, "level_temperature_here", "low", levelStands)
	r.k.pursuitEnd("question", "temperature", "low", "stuck")
	held := func() bool {
		r.k.loop.mu.Lock()
		defer r.k.loop.mu.Unlock()
		_, ok := r.k.loop.holds[r.k.loop.stuck["temperature"]]
		return ok && r.k.loop.stuck["temperature"] != ""
	}
	if !held() {
		t.Fatal("no line of the stopped search")
	}
	r.k.loopTellAs(thePerson, "level_temperature_here", "fair", levelStands)
	r.k.loopShow()
	r.k.loop.mu.Lock()
	for l := range r.k.loop.holds {
		if strings.Contains(l, "nothing you could read explains it") {
			t.Errorf("the stopped search's line stands after the level moved: %q", l)
		}
	}
	r.k.loop.mu.Unlock()
}

// Her own search names what it found going on; its own checking or suspicion is no occurrence (claudia's pass 2,
// open 2).
func TestHerSearchsOwnNotesAreNoOccurrence(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok {
		t.Skip("no ontology to read")
	}
	ctx := context.WithValue(context.Background(), loopSearching{}, true)
	st, txt := tool.Call(ctx, map[string]any{"what": "going", "occurrence": "unnamed", "words": "checking for ongoing activities that might cause noise"})
	if st != "refused" {
		t.Fatalf("her own checking became an occurrence: %s %s", st, txt)
	}
	if st, txt := tool.Call(ctx, map[string]any{"what": "going", "occurrence": "unnamed", "called": "the drilling next door"}); st != "done" {
		t.Fatalf("what she found, named: %s %s", st, txt)
	}
}

// A question taken up while her last search is too recent (searchAgain) is looked into when the window ends, not
// dropped (localhost, 2026-12-11: a wish raised its question a minute after another search had stopped; it stood with
// its budget and nothing looked).
func TestAQuestionInsideTheSearchWindowIsLookedIntoLater(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.Tasks == nil || r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no task runner, no ontology, or one without pursuits")
	}
	r.k.loopTellAs(thePerson, "level_temperature_here", "low", levelStands)
	r.k.loop.mu.Lock()
	r.k.loop.searched = r.k.Cfg.Now() - searchAgain + 0.3 // the window ends in 0.3 s
	r.k.loop.mu.Unlock()
	r.k.pursue("question", "temperature", "low", "rules")
	searched := func() (task bool, deferred bool) {
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "search" {
				var d struct{ Task, Deferred string }
				json.Unmarshal(e.Data, &d)
				task = task || d.Task != ""
				deferred = deferred || d.Deferred != ""
			}
			return nil
		}, "ontology")
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if task, _ := searched(); task {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if task, deferred := searched(); !task || !deferred {
		t.Fatalf("deferred %v, then looked into %v (pursuits %+v)", deferred, task, r.k.pursuits())
	}
}

// A wish given up is said once as news, never kept as an open idea "offer, do on a yes" (localhost, 2026-12-11: "I am
// not getting further with the noise …" stood among her open ideas, and its sentence ended "now..").
func TestAWishGivenUpIsNewsNotAnIdea(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology, or one without pursuits")
	}
	r.k.loopTellAs(thePerson, "level_temperature_here", "low", levelStands)
	if _, _, err := r.k.loopTold(r.k.gate, false, nil, "pursue(wish,temperature,fair)"); err != nil {
		t.Fatal(err)
	}
	r.k.pursuitEnd("wish", "temperature", "fair", "stuck")
	said := ""
	for i := 0; i < 40 && said == ""; i++ {
		time.Sleep(50 * time.Millisecond)
		r.k.loop.mu.Lock()
		for _, n := range r.k.loop.kept {
			if strings.Contains(n.note, "not getting further") {
				said = n.note
			}
		}
		r.k.loop.mu.Unlock()
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if strings.Contains(string(e.Data), "not getting further") {
				said = string(e.Data)
			}
			return nil
		}, "view")
	}
	if said == "" || strings.Contains(said, "..") || !strings.Contains(said, "nothing is to be done") {
		t.Fatalf("said: %q", said)
	}
	r.k.loop.mu.Lock()
	defer r.k.loop.mu.Unlock()
	for _, i := range r.k.loop.ideas {
		if strings.Contains(i.words, "not getting further") {
			t.Fatalf("kept as an open idea: %q", i.words)
		}
	}
}

// A round's verdict reaches the task that is the pursuit's body as her rules did it (pursuit.llp; docs/design/
// narration-in-the-loop.md, "The path, for her task"): PATH, the rule that judged the round with what it took and
// left, and RULES, that rule as it is written, given once in the task: the rounds that bring nothing fire no_progress
// again and again, and its sentence is sent the first time only. Then what her host asks of the task. The rounds end
// in the rules' own stop (stuck, or spent). CONTROLS: no reason of her host's own ("what it was worth is spent" was
// its template); a rule given twice; a path line whose rule was never given.
func TestARoundsVerdictIsSaidByItsRule(t *testing.T) {
	r := newRig(t, tasks.All)
	tool, ok := r.k.ConsiderTool()
	if !ok || r.k.gate == nil || !r.k.knows("pursuing(") {
		t.Skip("no ontology to read, or one without pursuits")
	}
	tool.Call(context.Background(), map[string]any{"what": "is", "quality": "humidity", "level": "high"})
	for i := 0; i < 100; i++ {
		if p, ok := r.k.pursuitOf("question", "humidity"); ok && p.budget != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	r.k.loop.mu.Lock()
	if r.k.loop.running == nil {
		r.k.loop.running = map[string]*pursuitRun{}
	}
	r.k.loop.running["t1"] = &pursuitRun{aim: "question", q: "humidity", l: "high", level: r.k.loopLevel("humidity", "here")}
	r.k.loop.mu.Unlock()
	var said []string
	for i := 1; i <= 10; i++ {
		words, stop, mine := r.k.taskRound("t1", i)
		if !mine {
			t.Fatalf("round %d: not hers", i)
		}
		t.Logf("round %d: %s", i, words)
		if stop || words == "" {
			break
		}
		said = append(said, words)
		if strings.Contains(words, "End here") || strings.Contains(words, "end with one line") {
			break
		}
	}
	if len(said) < 2 || !strings.HasPrefix(said[0], "Your home's rules on your last step:\n") {
		t.Fatalf("the rounds: %q", said)
	}
	last := said[len(said)-1]
	if !strings.Contains(last, "\n1. stuck[") && !strings.Contains(last, "\n1. spent[") {
		t.Errorf("the stop, as the rule that gave it: %s", last)
	}
	given := map[string]int{} // rule → how often it was given as written
	for _, w := range said {
		rules, path, ok := strings.Cut(w, "PATH\n")
		if !ok {
			t.Fatalf("no path in a round: %s", w)
		}
		for _, l := range strings.Split(rules, "\n") {
			if name, _, ok := strings.Cut(strings.TrimPrefix(l, "- "), ": "); ok && strings.HasPrefix(l, "- ") {
				given[name]++
			}
		}
		for _, l := range strings.Split(path, "\n") {
			if _, rest, ok := strings.Cut(l, ". "); ok && strings.Contains(rest, "[") {
				if name, _, _ := strings.Cut(rest, "["); given[name] == 0 {
					t.Errorf("CONTROL: a path line whose rule was never given: %s", l)
				}
			}
		}
	}
	for name, n := range given {
		if n != 1 {
			t.Errorf("CONTROL: the rule %s given %d times in one task", name, n)
		}
	}
	if given["no_progress"] != 1 || strings.Count(strings.Join(said, "\n"), "no_progress[") < 2 {
		t.Errorf("no_progress fires in several rounds and is given once: %v", given)
	}
	for _, w := range said {
		if strings.Contains(w, "what it was worth is spent") || strings.Contains(w, "brought nothing they could use") {
			t.Errorf("CONTROL: her host's own reason: %s", w)
		}
	}
}

// A wish's acting task ended (the maintainer's "she acts"; localhost, 2026-12-14: the light went on and nobody was
// told; the wish, whose level no sensor reads, stayed open and took rounds from whatever was said next). What came of
// it reaches the person as news; a wish still open is asked about, and her rules are told a round that asked, so it
// awaits their word. CONTROLS: a task that failed says nothing; a wish that is closed is not asked about.
func TestAWishsActingTasksEndReachesThePerson(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology, or one without pursuits")
	}
	r.k.loopTellAs(thePerson, "level_light_here", "low", levelStands)
	if _, _, err := r.k.loopTold(r.k.gate, false, nil, "pursue(wish,light,fair)"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.k.pursuitOf("wish", "light"); !ok {
		t.Skip("her rules took no wish up")
	}
	said := func(part string) string {
		out := ""
		r.k.loop.mu.Lock()
		for _, n := range r.k.loop.kept {
			if strings.Contains(n.note, part) {
				out = n.note
			}
		}
		r.k.loop.mu.Unlock()
		r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if strings.Contains(string(e.Data), part) {
				out = string(e.Data)
			}
			return nil
		}, "view")
		return out
	}
	r.k.pursuitActed("light", "fair", &tasks.Task{ID: "t1", Err: errors.New("the model is out of reach")})
	if s := said("what became of a wish"); s != "" {
		t.Fatalf("CONTROL: a task that failed was said: %s", s)
	}
	// an answer with no call behind it: nothing was done, whatever it says (CONTROL for the one below)
	r.k.pursuitActed("light", "fair", &tasks.Task{ID: "t0", Result: "I switched the hall light off."})
	if s := said("I switched the hall light off"); s != "" {
		t.Fatalf("an answer whose task made no call was said as done: %s", s)
	}
	if s := said("ended with nothing done"); s == "" {
		t.Fatal("a task that made no call: its nothing done not said")
	}
	r.k.pursuitActed("light", "fair", &tasks.Task{ID: "t1", Result: "I switched the studio light on.", Calls: 1})
	s := said("I switched the studio light on")
	t.Logf("said: %s", s)
	if s == "" || !strings.Contains(s, "ask whether it is right for them now") || strings.Contains(s, "..") {
		t.Fatalf("the end of her task for an open wish: %q", s)
	}
	p, ok := r.k.pursuitOf("wish", "light")
	if !ok || !p.awaits {
		t.Fatalf("the wish awaits the person's word: %+v (stands %v)", p, ok)
	}
	// a wish that stands no longer: what was done is said, nobody is asked
	r.k.pursuitEnd("wish", "light", "fair", "satisfied")
	r.k.pursuitActed("light", "fair", &tasks.Task{ID: "t2", Result: "I dimmed the hall light.", Calls: 1})
	if s := said("I dimmed the hall light"); s == "" || strings.Contains(s, "ask whether it is right") {
		t.Fatalf("CONTROL: a closed wish asked about, or its end not said: %q", s)
	}
}
