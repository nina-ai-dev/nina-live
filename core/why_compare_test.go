package core

// The why-cone's comparison with today's window (why-cone step 2), on the test apartment's real composition, no model.
//   WHY_COMPARE=trace   WHY_COMPARE_DIR=D ./build.sh test -run TestWhyCompare ./core/   → D/trace.json (rows and rules)
//   WHY_COMPARE=compare WHY_COMPARE_DIR=D ...  (D/labels.json, written by hand from the trace first) → D/compare.json
// The same acts run in both phases; a labelled act is found again by its domain, rule and occurrence.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-agent/go/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

type cmpRow struct {
	Seq    int64   `json:"seq"`
	At     float64 `json:"at"`
	Stream string  `json:"stream"`
	Domain string  `json:"domain"`
	Kind   string  `json:"kind"`
	Rule   string  `json:"rule,omitempty"`
	Row    int     `json:"row,omitempty"`
	Run    string  `json:"run,omitempty"`
	Beat   int     `json:"beat,omitempty"`
	Status string  `json:"status,omitempty"`
	Text   string  `json:"text"`
	Act    string  `json:"act"` // the scenario's step it came in
}

func whyScenario(t *testing.T, k *Core) map[int64]string {
	t.Helper()
	acts := map[int64]string{}
	step := func(name string, calls ...map[string]any) {
		from, _ := k.Log.SeqAt(context.Background(), 0)
		_ = from
		var wg sync.WaitGroup
		for _, c := range calls {
			wg.Add(1)
			go func(c map[string]any) {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				tool := c["tool"].(string)
				args := map[string]any{}
				for kk, v := range c {
					if kk != "tool" {
						args[kk] = v
					}
				}
				k.Call(ctx, tool, args)
			}(c)
			if len(calls) == 1 {
				wg.Wait()
			}
		}
		wg.Wait()
		time.Sleep(300 * time.Millisecond)
		k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if _, ok := acts[e.Seq]; !ok {
				acts[e.Seq] = name
			}
			return nil
		})
	}
	c := func(tool string, kv ...any) map[string]any {
		m := map[string]any{"tool": tool}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	step("start")
	step("A01 lights on", c("home_lights", "intent", "ON", "device", "living room light"))
	step("A02 lights off", c("home_lights", "intent", "OFF", "device", "living room light"))
	step("A03 lights on", c("home_lights", "intent", "ON", "device", "living room light"))
	step("A04 lights off", c("home_lights", "intent", "OFF", "device", "living room light"))
	step("A05 lights on", c("home_lights", "intent", "ON", "device", "living room light"))
	step("A06 lights off (a long on/off history)", c("home_lights", "intent", "OFF", "device", "living room light"))
	step("A07 a light that is not there", c("home_lights", "intent", "ON", "device", "garage light"))
	step("A08 already off", c("home_lights", "intent", "OFF", "device", "living room light"))
	step("A09 which light", c("home_lights", "intent", "ON"))
	step("A10 air on", c("home_air", "intent", "ON", "device", "bedroom ventilation"))
	step("A11 air on again", c("home_air", "intent", "ON", "device", "bedroom ventilation"))
	step("A12 air night", c("home_air", "intent", "NIGHT", "device", "bedroom ventilation"))
	step("A13 a timer", c("home_timers", "intent", "SET", "minutes", 5.0))
	step("A14 the night scene", c("home_scenes", "intent", "NIGHT"))
	step("A15 home again", c("home_scenes", "intent", "HOME"))
	step("A16 two at once", c("home_lights", "intent", "ON", "device", "bedroom light"), c("home_air", "intent", "OFF", "device", "bedroom ventilation"))
	step("A17 music", c("home_music", "intent", "PLAY", "genre", "jazz"))
	step("A18 glow", c("home_glow", "intent", "COLOUR", "colour", "amber", "words", "amber"))
	step("A19 comfort", c("home_comfort", "intent", "QUERY", "room", "bedroom"))
	k.Home.Reload([]string{"lights"}, "the comparison: a restart of lights")
	step("A20 after a reload", c("home_lights", "intent", "ON", "device", "living room light"))
	return acts
}

func whyRows(t *testing.T, k *Core, acts map[int64]string) []cmpRow {
	var out []cmpRow
	k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Stream != "reasoning" && !(e.Stream == "dialog" && e.Kind == "tool") && e.Stream != "surprise" && !(e.Stream == "tick" && (e.Kind == "tick-relay" || e.Kind == "tick-held")) {
			return nil
		}
		var d map[string]any
		json.Unmarshal(e.Data, &d)
		if e.Stream == "tick" && e.Kind == "tick-relay" && d["what"] != "goal" {
			return nil
		}
		s := func(k string) string { v, _ := d[k].(string); return v }
		r := cmpRow{Seq: e.Seq, At: e.At, Stream: e.Stream, Domain: e.Key, Kind: e.Kind, Rule: s("rule"), Run: s("run"), Status: s("status"), Act: acts[e.Seq]}
		if v, ok := d["seq"].(float64); ok {
			r.Row = int(v)
		}
		if v, ok := d["beat"].(float64); ok {
			r.Beat = int(v)
		}
		b, _ := json.Marshal(d)
		r.Text = firstOf(s("line"), string(b))
		if e.Stream == "dialog" {
			r.Domain = strings.TrimPrefix(s("name"), "home_")
			a, _ := json.Marshal(d["args"])
			res, _ := d["result"].(map[string]any)
			st, _ := res["status"].(string)
			r.Text, r.Status = "request "+string(a)+" answered "+st, st
		}
		out = append(out, r)
		return nil
	}, "reasoning", "dialog", "surprise", "tick")
	return out
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

type whyLabel struct {
	ID     string   `json:"id"`
	Domain string   `json:"domain"`
	Rule   string   `json:"rule"`   // the act's rule, ground
	Nth    int      `json:"nth"`    // its occurrence in the domain, from 1
	Causes []string `json:"causes"` // its in-domain causes, ground rule names, written by hand from the rows and rules
	Inputs []string `json:"inputs"` // inputs from outside the domain it relied on, as their rows show them (words to find)
	Apart  bool     `json:"apart"`  // kept apart until the stop rule is chosen
	Note   string   `json:"note"`
}

func TestWhyCompare(t *testing.T) {
	mode, dir := os.Getenv("WHY_COMPARE"), os.Getenv("WHY_COMPARE_DIR")
	if mode == "" || dir == "" {
		t.Skip("WHY_COMPARE=trace|compare and WHY_COMPARE_DIR")
	}
	r := newRig(t, tasks.All)
	k := r.k
	acts := whyScenario(t, k)
	rows := whyRows(t, k, acts)
	if mode == "trace" {
		b, _ := json.MarshalIndent(rows, "", " ")
		os.WriteFile(filepath.Join(dir, "trace.json"), b, 0o644)
		t.Logf("%d rows", len(rows))
		return
	}
	var labels []whyLabel
	b, err := os.ReadFile(filepath.Join(dir, "labels.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &labels); err != nil {
		t.Fatal(err)
	}
	var prompt string
	k.Explain.Ask = func(_ context.Context, _, p string) (string, error) { prompt = p; return "", nil }
	var out []map[string]any
	for _, l := range labels {
		var act *cmpRow
		n := 0
		for i := range rows {
			if rows[i].Stream == "reasoning" && rows[i].Domain == l.Domain && rows[i].Rule == l.Rule {
				n++
				if n == l.Nth {
					act = &rows[i]
					break
				}
			}
		}
		res := map[string]any{"id": l.ID, "apart": l.Apart}
		if act == nil {
			res["error"] = "the act is not in this run"
			out = append(out, res)
			continue
		}
		res["act"] = act
		ways := map[string]any{}
		k.Explain.UseCone = false
		t0 := time.Now()
		k.Explain.WhyOf(context.Background(), "Why?", act.Seq)
		ways["window"] = map[string]any{"prompt": strings.SplitN(prompt, "# The question", 2)[0], "ms": float64(time.Since(t0).Microseconds()) / 1000}
		for _, stop := range []string{metishome.WhyFull, metishome.WhyWindow, metishome.WhyRepeat} {
			st := metishome.WhyStopRule{Kind: stop, FromBeat: act.Beat - 1}
			c := k.Home.Why(act.Domain, act.Run, act.Row, act.Rule, st)
			k.Explain.UseCone, k.Explain.ConeStop = true, st
			prompt = ""
			t0 := time.Now()
			k.Explain.WhyOf(context.Background(), "Why?", act.Seq)
			ways[stop] = map[string]any{"cone": c, "prompt": strings.SplitN(prompt, "# The question", 2)[0], "ms": float64(time.Since(t0).Microseconds()) / 1000}
		}
		res["ways"] = ways
		out = append(out, res)
	}
	b, _ = json.MarshalIndent(out, "", " ")
	os.WriteFile(filepath.Join(dir, "compare.json"), b, 0o644)
	t.Logf("%d acts compared", len(out))
}
