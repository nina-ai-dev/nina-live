package core

import (
	"context"
	"encoding/json"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Every rule's row in the log names its shell's run beside its row number (the why-cone: a row number means
// something only in its run), and that run is the domain's own now.
func TestARulesRowNamesItsRun(t *testing.T) {
	r := newRig(t, tasks.All)
	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "NIGHT"})
	n := 0
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var d map[string]any
		json.Unmarshal(e.Data, &d)
		if d["rule"] == nil || d["seq"] == nil {
			return nil
		}
		n++
		run, _ := d["run"].(string)
		if run == "" || run != r.k.Home.WhyRun(e.Key) {
			t.Errorf("%s %v: run %q, the domain's now %q", e.Key, d["rule"], run, r.k.Home.WhyRun(e.Key))
		}
		return nil
	}, "reasoning")
	if n == 0 {
		t.Fatal("no rule's row in the log")
	}
}
