package core

import (
	"context"
	"slices"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A reading of her world goes into her questions only when her ontology declares it (gate.go World, loop.go knownOnly;
// Pascal, 2026-12-07 21:57: the owner's phone near her, owner_near, from a host newer than its ontology, failed
// requests as director_failed). A
// request asked while the owner's phone is near is judged with an ontology that lacks the reading (it is left out),
// and with one that has it, the reading is in her question. CONTROL: the reading is there to be left out.
func TestARequestWhileTheOwnersPhoneIsNearIsJudgedNotFailed(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || r.k.World == nil {
		t.Skip("no ontology")
	}
	if _, err := r.k.World.Apply(semhome.Event{At: r.k.Cfg.Now(), Kind: "near", Value: "-60", Ref: "the owner's phone"}); err != nil {
		t.Fatal(err)
	}
	if !r.k.ownerNear() {
		t.Fatal("CONTROL: the owner's phone near is not read")
	}
	g := r.k.gate
	if w := g.L.World(ontolink.Frame{}); !slices.Contains(w, "owner_near") {
		t.Fatalf("her ontology declares owner_near: not in her question %v", w)
	}
	delete(g.L.T.Preds, "owner_near") // an ontology older than her host
	t.Cleanup(func() { g.L.T.Preds["owner_near"] = true })
	if w := g.L.World(ontolink.Frame{}); slices.Contains(w, "owner_near") {
		t.Fatalf("a reading her ontology does not declare is put in: %v", w)
	}
	if o := r.k.Call(context.Background(), "home_timers", map[string]any{"intent": "SET", "minutes": 30.0}); o.Status != "done" {
		t.Fatalf("a request while the owner's phone is near: %+v", o)
	}
}
