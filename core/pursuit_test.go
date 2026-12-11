package core

import (
	"context"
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
	if got := call(map[string]any{"what": "going", "occurrence": "cooking"}); !strings.Contains(got, "because of the cooking") {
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
	if !strings.Contains(got, "because of the dog barking") || !strings.Contains(got, "your own judgement") {
		t.Fatalf("her model's judgement of a nameless occurrence explains, and is graded: %s", got)
	}
	call(map[string]any{"what": "wanted", "quality": "noise", "direction": "enough"})
	if p, ok := r.k.pursuitOf("wish", "noise"); ok {
		t.Fatalf("enough, and the wish still stands: %+v", p)
	}
}
