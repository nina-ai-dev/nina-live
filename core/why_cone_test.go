package core

import (
	"context"
	"encoding/json"
	"os"
	"strings"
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

// An unknown stop rule stops her start (a misspelt "repaet" would otherwise run as full).
func TestAnUnknownConeStopStopsTheStart(t *testing.T) {
	if _, err := Open(context.Background(), Config{ExplainConeStop: "repaet"}); err == nil || !strings.Contains(err.Error(), "explain.stop") {
		t.Fatalf("Open with stop repaet: %v", err)
	}
}

// A real act, with the real Service.Why and the cone on by default: the log says the cone was read, for that run,
// row and rule. After a restart of the act's domain (a reload: a new run), the same act falls back to the window.
func TestARealActThroughTheCone(t *testing.T) {
	r := newRig(t, tasks.All)
	k := r.k
	if os.Getenv("NINA_TEST_CONE_OFF") != "" { // the suite with the cone off: it is off, and nothing is logged
		if k.Explain.UseCone {
			t.Fatal("ExplainConeOff did not turn the cone off")
		}
		k.Explain.Ask = func(context.Context, string, string) (string, error) { return "ok", nil }
		homeCall(t, k, "home_scenes", map[string]any{"intent": "NIGHT"})
		k.Explain.Why(context.Background(), "Why?")
		if _, ok, _ := k.Log.Latest(context.Background(), "explain", "why"); ok {
			t.Fatal("the cone off logged an explain/why row")
		}
		return
	}
	if !k.Explain.UseCone {
		t.Fatal("the cone is not on by default")
	}
	var prompt string
	k.Explain.Ask = func(_ context.Context, _, p string) (string, error) { prompt = p; return "ok", nil }
	homeCall(t, k, "home_scenes", map[string]any{"intent": "NIGHT"})
	var act int64
	var run, dom string
	k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var d map[string]any
		json.Unmarshal(e.Data, &d)
		if d["rule"] != nil && d["run"] != nil && (e.Kind == "result" || e.Kind == "event") {
			act, run, dom = e.Seq, d["run"].(string), e.Key
		}
		return nil
	}, "reasoning")
	if act == 0 {
		t.Fatal("no rule's row")
	}
	way := func() map[string]any {
		e, ok, _ := k.Log.Latest(context.Background(), "explain", "why")
		if !ok {
			t.Fatal("no explain/why row")
		}
		var d map[string]any
		json.Unmarshal(e.Data, &d)
		return d
	}
	if _, err := k.Explain.WhyOf(context.Background(), "Why?", act); err != nil {
		t.Fatal(err)
	}
	if w := way(); w["way"] != "cone" || w["run"] != run || !strings.Contains(prompt, "# What led to it, inside "+dom) {
		t.Fatalf("way %v, prompt:\n%s", w, prompt)
	}
	k.Home.Reload([]string{dom}, "the test: a restart of the act's domain")
	k.Explain.WhyOf(context.Background(), "Why?", act)
	if w := way(); w["way"] != "window" || !strings.Contains(w["why"].(string), "another run") {
		t.Fatalf("after the reload: %v", w)
	}
}
