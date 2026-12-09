package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/plan"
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
	tool := planTool(pl, func() []string { reads++; return home }, func() string { return role }, func(d map[string]any) { logged = append(logged, d) })
	if tool.Name != "plan" || !strings.Contains(tool.Description, "changes nothing") {
		t.Fatalf("%s: %s", tool.Name, tool.Description)
	}
	status, text := tool.Call(context.Background(), map[string]any{"want": "noise fair", "now": []any{"the washing on"}})
	if status != "done" || !strings.Contains(text, "1. end music") || !strings.Contains(text, "2. end washing") ||
		!strings.Contains(text, "Alone it leaves noise high") || !strings.Contains(text, "answer if it were asked now: go") {
		t.Fatalf("%s: %s", status, text)
	}
	if len(logged) != 1 || logged[0]["plans"] != 1 || logged[0]["as"] != "owner" || reads != 1 {
		t.Errorf("her log: %+v (the home read %d times)", logged, reads)
	}
	role = "guest"
	if _, text = tool.Call(context.Background(), map[string]any{"want": "noise fair"}); !strings.Contains(text, "not guest's to do") {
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
