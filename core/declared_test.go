package core

import (
	"context"
	"slices"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A reading of her world goes into her questions only when her ontology declares it (gate.go World, loop.go knownOnly;
// Pascal, 2026-12-07 21:57: a reading from a host newer than its ontology failed requests as director_failed). A
// request asked while her radar sees nobody near is judged with an ontology that lacks the reading (it is left out),
// and with one that has it, the reading is in her question. CONTROL: the reading is there to be left out.
func TestARequestWithAReadingHerOntologyLacksIsJudgedNotFailed(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || r.k.World == nil {
		t.Skip("no ontology")
	}
	r.k.nobodyNear.Store(true)
	g := r.k.gate
	if w := g.L.World(ontolink.Frame{}); !slices.Contains(w, "nobody_near") {
		t.Fatalf("CONTROL: her ontology declares nobody_near: not in her question %v", w)
	}
	delete(g.L.T.Preds, "nobody_near") // an ontology older than her host
	t.Cleanup(func() { g.L.T.Preds["nobody_near"] = true })
	if w := g.L.World(ontolink.Frame{}); slices.Contains(w, "nobody_near") {
		t.Fatalf("a reading her ontology does not declare is put in: %v", w)
	}
	if o := r.k.Call(context.Background(), "home_timers", map[string]any{"intent": "SET", "minutes": 30.0}); o.Status != "done" {
		t.Fatalf("a request with a reading her ontology lacks: %+v", o)
	}
}
