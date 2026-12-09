package core

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/held"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A journey held through her tool (nina-narratives ontology/fields/travel.yaml watch:, nina-live held/): its
// provider's statement is her world's; read again and disrupted, the watch fires at her world's settle, her rules are
// told ahead(disruption,outside) with coming(journey) and conclude threatened(journey,disruption), which she says
// once, naming the carrier's source; let go, its variable is gone. CONTROL: before it is disrupted nothing is said.
func TestAJourneyHeldIsWatchedAndHerRulesSayItIsThreatened(t *testing.T) {
	var disrupted atomic.Bool
	rigHolds = map[string]held.Spec{"travel/journey": {Provider: "travel", Class: "journey", Hold: "from_id, to_id, at, trips",
		Read: "travel_journeys", Time: "at", Before: []float64{60, 30, 10}, Again: "held.changes", Until: "held.arrives",
		Yes: "held.disrupted", Words: "held.disruption", Who: "source", Variable: "disrupted",
		Edge: "ahead(disruption, outside)", Going: "leg"}}
	rigHoldRead = func(_ context.Context, provider, tool string, args map[string]any) (json.RawMessage, error) {
		if disrupted.Load() {
			return json.RawMessage(`{"held":{"runs":true,"disrupted":true,"disruption":"TX 597 from Altstadt Hbf is cancelled"},"source":"Transitous, https://transitous.org/sources/"}`), nil
		}
		return json.RawMessage(`{"held":{"runs":true,"disrupted":false},"source":"Transitous, https://transitous.org/sources/"}`), nil
	}
	t.Cleanup(func() { rigHolds, rigHoldRead = nil, nil })
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	tools := r.k.HoldTools()
	if len(tools) != 2 || tools[0].Name != "nina_hold" || !strings.Contains(tools[0].Description, "travel's journey") {
		t.Fatalf("her tools: %+v", tools)
	}
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	st, out := tools[0].Call(context.Background(), map[string]any{"provider": "travel", "thing": "journey", "name": "the train to Neustadt",
		"args": map[string]any{"from_id": "a", "to_id": "b", "at": at, "trips": []any{"t1"}}})
	if st != "done" || !strings.Contains(out, "Transitous reports nothing against it now") {
		t.Fatalf("held: %s %s", st, out)
	}
	id := r.k.Held.Things()[0].ID
	said := func() []string {
		time.Sleep(600 * time.Millisecond)
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		var out []string
		for _, n := range r.v.notes {
			if strings.Contains(n, "says of the train to Neustadt") {
				out = append(out, n)
			}
		}
		return out
	}
	if v, ok := r.k.World.Var(id + ".disrupted"); !ok || v.P("") > 0.1 || v.Src.Kind != "service" {
		t.Fatalf("its statement: %+v %v", v, ok)
	}
	if n := said(); len(n) != 0 {
		t.Fatalf("CONTROL: said before it was disrupted: %v", n)
	}
	disrupted.Store(true)
	r.k.due(sw.Sched{Owner: held.Owner, Slot: id})
	n := said()
	if len(n) != 1 || !strings.Contains(n[0], "Transitous says of the train to Neustadt: TX 597 from Altstadt Hbf is cancelled") {
		t.Fatalf("said: %v\ncontext: %v", n, r.k.gate.L.Context)
	}
	if !strings.Contains(strings.Join(r.k.gate.L.Context, " "), "threatened(journey,disruption)") {
		t.Errorf("her context: %v", r.k.gate.L.Context)
	}
	r.k.due(sw.Sched{Owner: held.Owner, Slot: id}) // read again, still disrupted: not said again
	if n := said(); len(n) != 1 {
		t.Fatalf("said twice: %v", n)
	}
	if st, out := tools[1].Call(context.Background(), map[string]any{"id": id}); st != "done" {
		t.Fatalf("let go: %s", out)
	}
	if _, ok := r.k.World.Var(id + ".disrupted"); ok {
		t.Fatal("its statement stays")
	}
}
