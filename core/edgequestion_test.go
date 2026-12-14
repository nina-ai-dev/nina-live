package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Which level that moved is a question is her rules' (qualities notice: amiss), not her host's own why on every edge
// (step 0, M14, s-2d98c0b9): humidity is the home domain's to advise on, so a humidity edge raises no question of hers
// (the user, 2026-12-01; qualities/facts.llp). CONTROL: a temperature edge to high, amiss, is a question taken up.
func TestALevelThatMovedIsAQuestionOnlyWhereHerRulesSaySo(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || !r.k.knows("pursue(") {
		t.Skip("no ontology to read, or one without pursuits")
	}
	r.k.Strain("mind", errors.New("dial tcp: no such host")) // her model out of reach: no search task is started
	taken := func(q string, wait time.Duration) bool {
		deadline := time.Now().Add(wait)
		for {
			found := false
			r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
				if e.Kind == "pursuit" {
					var d map[string]any
					json.Unmarshal(e.Data, &d)
					found = found || fmt.Sprint(d["aim"], d["quality"], d["how"]) == "question"+q+"taken up"
				}
				return nil
			}, "ontology")
			if found || time.Now().After(deadline) {
				return found
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	r.k.tellEdges([]string{"became(humidity,here,high)"})
	if taken("humidity", 2*time.Second) {
		t.Fatal("a humidity edge raised a question of hers: humidity is the home domain's")
	}
	r.k.tellEdges([]string{"became(temperature,here,high)"})
	if !taken("temperature", 5*time.Second) {
		t.Fatal("CONTROL: a temperature edge to high raised no question")
	}
}
