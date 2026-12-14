package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/plan"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Her planner as a tool, over a small sandbox of its own (testdata/plan-mini: metis-runtime's): the home's atoms and
// what the asker says together give the whole way, each step with its sentence and the gate's answer for who asks;
// her log has the question. CONTROLS: a goal her rules have no words for is not planned and says so to the model,
// not for the person; no want is an error; nothing of the home is changed (the world is only read).
func TestPlanToolGivesTheWholeWay(t *testing.T) {
	pl, err := plan.OpenImage("testdata/plan-mini/image", "mini", "testdata/plan-mini/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	reads := 0
	home := []string{"on(music)", "level(noise,high)", "something(else)"}
	role := "owner"
	var logged []map[string]any
	var offered []int // the plans it was asked to offer as a choice; this fake takes two or more
	tool := planTool(pl, new(sync.Mutex), func() []string { reads++; return home }, func() string { return role },
		func(d map[string]any) { logged = append(logged, d) },
		func(ps []plan.Found) string {
			return stepsHow(ps, map[string][]string{"end music": {"home_music (intent STOP)"}})
		},
		func(_ context.Context, r plan.Result, as string) bool {
			offered = append(offered, len(r.Plans))
			return len(r.Plans) > 1
		})
	if tool.Name != "plan" || !strings.Contains(tool.Description, "changes nothing") {
		t.Fatalf("%s: %s", tool.Name, tool.Description)
	}
	status, text := tool.Call(context.Background(), map[string]any{"want": "noise fair", "now": []any{"the washing on"}})
	if status != "done" || !strings.Contains(text, "1. end music") || !strings.Contains(text, "2. end washing") ||
		!strings.Contains(text, "Alone it leaves noise high") || !strings.Contains(text, "answer if it were asked now: go") {
		t.Fatalf("%s: %s", status, text)
	}
	// what she said is so and the home does not hold is on her word: the answer says so, and her log has it.
	// CONTROL (below, the guest's call): nothing said, nothing supposed
	if !strings.Contains(text, "Taken on your word, with nothing in the home that says it: washing on.") ||
		fmt.Sprint(logged[0]["supposed"]) != "[washing on]" {
		t.Errorf("on her word: %v\n%s", logged[0]["supposed"], text)
	}
	// each step with the tool that takes it here; CONTROL: a step no tool does is the person's own, said so
	if !strings.Contains(text, "  end music: home_music (intent STOP)") || !strings.Contains(text, "  end washing: no tool of yours does this here") {
		t.Errorf("the steps' tools: %s", text)
	}
	if h := stepsHow(nil, nil); h != "" {
		t.Errorf("CONTROL: no plan, yet: %q", h)
	}
	if len(offered) != 1 || offered[0] != 1 || strings.Contains(text, "open choice") || logged[0]["offered"] != nil {
		t.Errorf("CONTROL: one way is no choice: offered %v, %s", offered, text)
	}
	if len(logged) != 1 || logged[0]["plans"] != 1 || logged[0]["as"] != "owner" || reads != 1 {
		t.Errorf("her log: %+v (the home read %d times)", logged, reads)
	}
	role = "guest"
	if _, text = tool.Call(context.Background(), map[string]any{"want": "noise fair"}); !strings.Contains(text, "not guest's to do") || strings.Contains(text, "on your word") || logged[1]["supposed"] != nil {
		t.Errorf("a guest: %s", text)
	}
	status, text = tool.Call(context.Background(), map[string]any{"want": "a holiday"})
	if status != "done" || !strings.HasPrefix(text, "Not planned: (for you, not for the person)") {
		t.Errorf("CONTROL: no words for it: %s: %s", status, text)
	}
	if status, _ = tool.Call(context.Background(), map[string]any{}); status != "error" {
		t.Errorf("CONTROL: no want: %s", status)
	}
	if len(home) != 3 || home[0] != "on(music)" {
		t.Errorf("CONTROL: the home's atoms changed: %v", home)
	}
}

// The sandbox is found beside the ontology, one image. CONTROLS: none built, or two, is an error and no tool.
func TestPlannerIsFoundBesideTheOntology(t *testing.T) {
	ont := filepath.Join(t.TempDir(), "ontology")
	os.MkdirAll(filepath.Join(ont, "plan", "build"), 0o755)
	os.WriteFile(filepath.Join(ont, "ontology.llp"), nil, 0o644)
	if _, err := openPlanner(Config{Ontology: ont}); err == nil || !strings.Contains(err.Error(), "0 sandbox images") {
		t.Errorf("CONTROL: none built: %v", err)
	}
	if err := os.CopyFS(filepath.Join(ont, "plan", "build", "plan.image.v-1"), os.DirFS("testdata/plan-mini/image")); err != nil {
		t.Fatal(err)
	}
	os.Rename(filepath.Join(ont, "plan", "build", "plan.image.v-1", "members", "mini"), filepath.Join(ont, "plan", "build", "plan.image.v-1", "members", "plan"))
	b, _ := os.ReadFile("testdata/plan-mini/plan.yaml")
	os.WriteFile(filepath.Join(ont, "plan", "plan.yaml"), b, 0o644)
	pl, err := openPlanner(Config{Ontology: ont})
	if err != nil {
		t.Fatal(err)
	}
	pl.Close()
	os.MkdirAll(filepath.Join(ont, "plan", "build", "plan.image.v-2"), 0o755)
	if _, err := openPlanner(Config{Ontology: ont}); err == nil || !strings.Contains(err.Error(), "2 sandbox images") {
		t.Errorf("CONTROL: two images: %v", err)
	}
}

// A plan's ways as a choice (core/ways.go): two ways open one card for who asked, each way an option in its steps'
// words; the person's answer closes it and gives her the chosen way's steps, with nothing done. CONTROLS: one way, or
// nowhere to answer (no choose tool), opens nothing; an answer for another generation, or after its time, is refused
// and the card stays or is gone; a newer plan replaces the card.
func TestAPlansWaysAreAChoiceAndChoosingDoesNothing(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := 1000.0
	var shown [][]metishome.ChoiceCard
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return now }}}
	step := func(d, c string) plan.Step { return plan.Step{Option: plan.Option{Deed: d, Class: c}} }
	two := plan.Result{Goal: "level_is(humidity,here,fair)", Plans: []plan.Found{
		{Steps: []plan.Step{step("begin", "dehumidifying")}},
		{Steps: []plan.Step{step("end", "cooking"), step("begin", "airing")}}}}
	if k.offerWays(two, "owner") {
		t.Fatal("CONTROL: offered with nowhere to answer")
	}
	k.Cfg.OnChoiceCards = func(c []metishome.ChoiceCard) { shown = append(shown, c) }
	if k.offerWays(plan.Result{Plans: two.Plans[:1]}, "owner") || len(shown) != 0 {
		t.Fatal("CONTROL: one way offered")
	}
	if !k.offerWays(two, "owner") || len(shown) != 1 || len(shown[0]) != 1 {
		t.Fatalf("two ways: %v", shown)
	}
	c := shown[0][0]
	if c.ID != WaysCard || c.Generation != "ways-1" || c.Addressees[0] != "owner" || len(c.Options) != 2 ||
		c.Options[0].Meaning != "begin dehumidifying" || c.Options[1].Meaning != "end cooking, then begin airing" {
		t.Fatalf("the card: %+v", c)
	}
	if _, err := k.TakeWay(metishome.ChoiceAnswer{Card: WaysCard, Generation: "ways-0", Option: "way1"}); err == nil || len(k.wayCards()) != 1 {
		t.Fatal("CONTROL: an answer for another generation taken, or the card gone")
	}
	text, err := k.TakeWay(metishome.ChoiceAnswer{Card: WaysCard, Generation: "ways-1", Option: "way2", Speaker: "owner"})
	if err != nil || !strings.Contains(text, "1. end cooking; 2. begin airing") || !strings.Contains(text, "has done nothing") {
		t.Fatalf("chosen: %q %v", text, err)
	}
	if len(k.wayCards()) != 0 || len(shown[len(shown)-1]) != 0 {
		t.Fatalf("the card stays after its answer: %v", shown)
	}
	k.offerWays(two, "owner")
	k.offerWays(two, "owner")
	if g := k.wayCards()[0].Generation; g != "ways-3" {
		t.Fatalf("a newer plan: generation %s", g)
	}
	now += waysOpen + 1
	if _, err := k.TakeWay(metishome.ChoiceAnswer{Card: WaysCard, Generation: "ways-3", Option: "way1"}); err == nil || len(k.wayCards()) != 0 {
		t.Fatal("CONTROL: an answer after its time taken")
	}
	var kinds []string
	L.Read(context.Background(), 0, func(e nlog.Event) error { kinds = append(kinds, e.Kind); return nil }, "plan")
	if strings.Join(kinds, " ") != "offered chosen offered offered" {
		t.Fatalf("her log: %v", kinds)
	}
}

// Against her real sandbox (NINA_PLAN_ONTOLOGY: an ontology folder with plan/build built; skipped without it): a
// journey a disruption threatens is replanned to "safe", and what she is told has the steps. CONTROL: a class her
// rules have no way for gives nothing to say.
func TestReplanOnTheRealSandbox(t *testing.T) {
	ont := os.Getenv("NINA_PLAN_ONTOLOGY")
	if ont == "" {
		t.Skip("NINA_PLAN_ONTOLOGY not set")
	}
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Ontology: ont, Now: func() float64 { return 1 }}}
	if _, err := k.PlanTool(); err != nil {
		t.Fatal(err)
	}
	defer k.planner.Close()
	text := k.Replan("journey", "disruption")
	t.Log(text)
	if !strings.Contains(text, "reserve journey") || !strings.Contains(text, "release journey") || strings.Contains(text, "on your word") {
		t.Fatalf("a threatened journey: %q", text)
	}
	if text := k.Replan("parcel", "disruption"); text != "" {
		t.Fatalf("CONTROL: a parcel: %q", text)
	}
}

// Her home's cards are her planner's steps too: a verb of a card's bridge is a deed on a class, so "end music" is the
// music card's STOP. CONTROL: a deed nothing here does has no tool.
func TestAHomeCardIsAPlansStep(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("the ontology is not on in this rig")
	}
	st := r.k.stepTools()
	if !slices.Contains(st["end music"], "home_music (intent STOP)") {
		t.Fatalf("end music: %v (of %d deeds)", st["end music"], len(st))
	}
	if len(st["reserve journey"]) != 0 {
		t.Fatalf("CONTROL: reserve journey: %v", st["reserve journey"])
	}
}

// Against her real sandbox: what she says is so and what the home reads (the live runs of 2026-12-10: "humidity high
// outside" said with no reading, by nobody). The home reads the outside as fair: said high, it is left out, and said
// so. With no reading of the outside it is on her word, said so and in her log. Her own complaint (the humidity here,
// which she wants fair) stands against a reading. CONTROL: nothing said, nothing supposed.
func TestAReadingStandsAgainstWhatSheSaysOnTheRealSandbox(t *testing.T) {
	ont := os.Getenv("NINA_PLAN_ONTOLOGY")
	if ont == "" {
		t.Skip("NINA_PLAN_ONTOLOGY not set")
	}
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Ontology: ont, Now: func() float64 { return 1 }}}
	if _, err := k.PlanTool(); err != nil {
		t.Fatal(err)
	}
	defer k.planner.Close()
	var world []string
	var logged []map[string]any
	tool := planTool(k.planner, new(sync.Mutex), func() []string { return world }, func() string { return "owner" },
		func(d map[string]any) { logged = append(logged, d) }, nil, nil)
	ask := func(now ...any) string {
		_, text := tool.Call(context.Background(), map[string]any{"want": "humidity fair here", "now": now})
		return text
	}
	world = []string{"level_is(humidity,here,high)", "level_is(humidity,outside,fair)"}
	if text := ask("humidity high outside"); !strings.Contains(text, `"humidity high outside" is not so and is left out: the home reads humidity fair outside`) ||
		strings.Contains(text, "on your word") || logged[0]["supposed"] != nil {
		t.Errorf("against a reading: %s", text)
	}
	world = []string{"level_is(humidity,here,high)"}
	if text := ask("humidity high outside"); !strings.Contains(text, "Taken on your word, with nothing in the home that says it: humidity high outside.") ||
		fmt.Sprint(logged[1]["supposed"]) != "[humidity high outside]" {
		t.Errorf("no reading: %v\n%s", logged[1]["supposed"], text)
	}
	world = []string{"level_is(humidity,here,fair)"}
	if text := ask("humidity high here"); strings.Contains(text, "already so") || strings.Contains(text, "on your word") ||
		!strings.Contains(text, `the home reads humidity fair here; planned from "humidity high here"`) {
		t.Errorf("her own complaint: %s", text)
	}
	world = []string{"level_is(humidity,here,high)"}
	if text := ask(); strings.Contains(text, "on your word") || strings.Contains(text, "left out") || logged[3]["supposed"] != nil {
		t.Errorf("CONTROL: nothing said: %s", text)
	}
}

// Her planner is not opened where it is off (a small device: app Config.Plan, mobile's smallBelow): no plan tool, no
// planner held, and a wish is taken up without a way looked for (the maintainer's Fire 7, v0.1.107, 2026-12-14: opened
// at every start it took her memory past its limit). CONTROL: the same rig without it has the tool, where one is built.
func TestHerPlannerIsNotOpenedWhereItIsOff(t *testing.T) {
	r := newRig(t, tasks.All)
	_, with := r.k.PlanTool()
	if r.k.planner != nil {
		r.k.planner.Close()
		r.k.planner = nil
	}
	r.k.Cfg.PlanOff = true
	tool, err := r.k.PlanTool()
	if err == nil || tool.Name != "" || r.k.planner != nil {
		t.Fatalf("off, and a plan tool: %q (err %v, planner %v)", tool.Name, err, r.k.planner != nil)
	}
	if !strings.Contains(err.Error(), "plan.off") {
		t.Errorf("why, for her log: %v", err)
	}
	if way := r.k.loopPlan("light", "fair", false); way != "" {
		t.Errorf("a way with no planner: %q", way)
	}
	if with != nil {
		t.Logf("CONTROL skipped: this rig has no planner built (%v)", with)
	}
}
