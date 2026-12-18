package explain

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

func traced(t *testing.T, now float64) (*Explainer, *nlog.Log) {
	t.Helper()
	l, err := nlog.Open(filepath.Join(t.TempDir(), "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return &Explainer{Log: l, Now: func() float64 { return now }}, l
}

func put(t *testing.T, l *nlog.Log, at float64, stream, kind, key string, d map[string]any) {
	t.Helper()
	if _, err := l.Append(at, stream, kind, key, "", d, 1); err != nil {
		t.Fatal(err)
	}
}

// asked is the voice's call: logged when it was answered, ms after it was made.
func asked(t *testing.T, l *nlog.Log, start, ms float64, dom, status string, args map[string]any) {
	put(t, l, start+ms/1000, "dialog", "tool", "", map[string]any{"name": "home_" + dom, "args": args, "ms": ms, "result": map[string]any{"status": status}})
}

func texts(ls []Line) (calls []string) {
	for _, l := range ls {
		if l.Call {
			calls = append(calls, l.Text)
		}
	}
	return
}

// A task's call close after the voice's, in the same domain, is a request of its own.
func TestATasksCallIsNotLostBesideTheVoices(t *testing.T) {
	x, l := traced(t, 1020)
	asked(t, l, 1000, 200, "lights", "done", map[string]any{"intent": "ON", "device": "the hall"})
	put(t, l, 1000.2, "call", "lights", "", map[string]any{"tool": "home_lights", "args": map[string]any{"intent": "ON", "device": "the hall"}})
	put(t, l, 1002, "call", "lights", "", map[string]any{"tool": "home_lights", "args": map[string]any{"intent": "OFF", "device": "the desk"}})
	ls, _, err := x.Trace(context.Background(), 900)
	if c := texts(ls); err != nil || len(c) != 2 || !strings.Contains(c[1], "the desk") {
		t.Errorf("%v: %q", err, c)
	}
}

// A call that took long is one request, not two.
func TestASlowCallIsOneRequest(t *testing.T) {
	x, l := traced(t, 1020)
	args := map[string]any{"intent": "ON", "device": "the hall"}
	put(t, l, 1007.9, "call", "lights", "", map[string]any{"tool": "home_lights", "args": args})
	asked(t, l, 1000, 8000, "lights", "done", args)
	ls, _, err := x.Trace(context.Background(), 900)
	if c := texts(ls); err != nil || len(c) != 1 {
		t.Errorf("%v: %q", err, c)
	}
}

func TestWhyAttributesTheVentilationProposalToNina(t *testing.T) {
	const words = "Is the bedroom ventilation running?"
	const command = "I start the bedroom ventilation."
	for _, trial := range []struct {
		status, reason, mode string
		enforced             bool
	}{
		{"done", "no evidence", "shadow", false},
		{"refused", "information question", "enforced", true},
	} {
		t.Run(trial.mode, func(t *testing.T) {
			x, l := traced(t, 1020)
			put(t, l, 1000, "dialog", "tool", "", map[string]any{
				"name": "home_air", "args": map[string]any{"intent": "ON", "device": "bedroom ventilation", "evidence": words},
				"result": map[string]any{"status": trial.status},
				"trace": map[string]any{"turn": 1, "call": "call-1", "words": words, "verdicts": []any{
					map[string]any{"check": "dialogue", "outcome": "clarify", "reason": trial.reason, "enforced": trial.enforced},
				}},
			})
			if !trial.enforced {
				put(t, l, 1001, "reasoning", "result", "air", map[string]any{"line": command, "status": "done"})
			}
			ls, _, err := x.Trace(context.Background(), 900)
			if c := texts(ls); err != nil || len(c) != 1 || !strings.Contains(c[0], words) ||
				!strings.Contains(c[0], trial.reason) || strings.Contains(c[0], "the person asked") {
				t.Errorf("incorrect trace attribution: %v %q", err, c)
			}
			x.Ask = func(_ context.Context, _, prompt string) (string, error) {
				if !strings.Contains(prompt, "Nina proposed") || !strings.Contains(prompt, "clarify") ||
					!strings.Contains(prompt, trial.mode) || strings.Contains(prompt, words) ||
					strings.Contains(prompt, "the person asked") || strings.Contains(prompt, command) == trial.enforced {
					t.Errorf("incorrect model attribution: %q", prompt)
				}
				return "ok", nil
			}
			if _, err := x.Why(context.Background(), "Why?"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAttendedToolKeepsTheResolvedCardAndOneProposal(t *testing.T) {
	x, l := traced(t, 1020)
	put(t, l, 1000, "call", "air", "", map[string]any{
		"tool": "home_air", "args": map[string]any{"intent": "ON", "device": "bedroom ventilation"},
	})
	put(t, l, 1000.2, "dialog", "tool", "", map[string]any{
		"name": "attended", "ms": 400, "args": map[string]any{"intent": "ON", "slots": map[string]any{"device": "bedroom ventilation"}},
		"result": map[string]any{"status": "done"},
		"trace":  map[string]any{"turn": 1, "call": "call-1", "target": "home_air", "words": "Please turn on the bedroom ventilation."},
	})
	lines, _, err := x.Trace(context.Background(), 900)
	if c := texts(lines); err != nil || len(c) != 1 || !strings.Contains(c[0], "Nina proposed home_air") || !strings.Contains(c[0], "Please turn on") {
		t.Errorf("incorrect attended call: %v %q", err, c)
	}
}

// Why finds the request of an act that took more than 5 s, and of one that was answered pending.
func TestWhyFindsTheRequestOfASlowAct(t *testing.T) {
	for _, c := range []struct {
		status  string
		ms, act float64
	}{{"done", 8000, 1007.9}, {"pending", 1000, 1030}} {
		x, l := traced(t, 1040)
		got := ""
		x.Ask = func(_ context.Context, _, p string) (string, error) { got = p; return "ok", nil }
		put(t, l, 950, "reasoning", "event", "glow", map[string]any{"line": "glow noticed: something else"})
		asked(t, l, 1000, c.ms, "air", c.status, map[string]any{"intent": "ON", "device": "the bedroom"})
		put(t, l, c.act, "reasoning", "result", "air", map[string]any{"line": "air done: I start it.", "status": "done", "rule": "air_on[U=u1]"})
		if _, err := x.Why(context.Background(), "why?"); err != nil || !strings.Contains(got, "Nina proposed home_air") {
			t.Errorf("%s: %v: the request is not in what is sent:\n%s", c.status, err, got)
		}
		if strings.Contains(got, "something else") {
			t.Errorf("%s: what was long before is in it", c.status)
		}
	}
}

// After the clock was wrong for a while (a Pi starts before it has the time), the window's rows before that are read.
func TestTheWindowIsWholeWhenTheClockWentBack(t *testing.T) {
	x, l := traced(t, 10000)
	put(t, l, 9500, "reasoning", "result", "air", map[string]any{"line": "air done: in the window"})
	for i := 0; i < 3000; i++ { // it restarted, with an old clock
		put(t, l, 100+float64(i)/10, "world", "settle", "", map[string]any{})
	}
	put(t, l, 9990, "reasoning", "result", "lights", map[string]any{"line": "lights done: now"})
	ls, _, err := x.Trace(context.Background(), 9400)
	var all []string
	for _, y := range ls {
		all = append(all, y.Text)
	}
	if got := strings.Join(all, "; "); err != nil || !strings.Contains(got, "in the window") || !strings.Contains(got, "lights done: now") {
		t.Errorf("%v: %s", err, got)
	}
}

// timerAsked is the harness's turn of 2026-12-18: the voice's request, and the timers rule's done half a second later,
// before the request's row was written.
func timerAsked(t *testing.T, l *nlog.Log) {
	put(t, l, 1000.55, "reasoning", "result", "timers", map[string]any{"line": "timers done: I set a timer for the timer (in 30 min).",
		"text": "I set a timer for the timer (in 30 min).", "status": "done", "rule": "set[T=k4]", "run": "r1", "seq": 3.0})
	put(t, l, 1000.6, "dialog", "tool", "", map[string]any{"name": "home_timers", "ms": 547.0,
		"args":   map[string]any{"act": "request", "intent": "SET", "minutes": 30.0},
		"result": map[string]any{"status": "done", "text": "I set a timer for the timer (in 30 min)."},
		"trace":  map[string]any{"words": "Nina set a timer for 30 minutes."}})
}

// "Why did you set that timer?" finds the request, and its chain runs to the rule that answered it.
func TestARequestsWhyHasItsAnswer(t *testing.T) {
	x, l := traced(t, 1020)
	got := ""
	x.Ask = func(_ context.Context, _, p string) (string, error) { got = p; return "ok", nil }
	timerAsked(t, l)
	put(t, l, 1004, "reasoning", "result", "lights", map[string]any{"line": "lights done: the hall is lit.", "text": "The hall is lit.", "status": "done", "rule": "on[L=l1]"})
	act, ok := x.AskedAct(context.Background(), "Why did you set that timer?")
	if !ok || !act.Call {
		t.Fatalf("the request is not the act asked about: %+v", act)
	}
	if _, err := x.WhyOf(context.Background(), "Why did you set that timer?", act.Seq); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Nina proposed home_timers") || !strings.Contains(got, "timers done: I set a timer") {
		t.Errorf("the request's answer is not in what is sent:\n%s", got)
	}
	// CONTROL: what came after the request was answered, in another domain, is not its answer
	if strings.Contains(got, "the hall is lit") {
		t.Errorf("a later act of another domain is in the request's chain:\n%s", got)
	}
	// CONTROL: another domain's act while it was answered does not end its chain
	put(t, l, 1000.58, "reasoning", "result", "glow", map[string]any{"line": "glow done: warmer.", "text": "Warmer.", "status": "done", "rule": "warm[G=g1]"})
	if _, err := x.WhyOf(context.Background(), "Why did you set that timer?", act.Seq); err != nil {
		t.Fatal(err)
	}
	trace, _, _ := strings.Cut(got, "\n# The question")
	if last := trace[strings.LastIndex(strings.TrimSpace(trace), "\n")+1:]; !strings.Contains(last, "timers done") {
		t.Errorf("the chain ends at %q, not at the request's answer", strings.TrimSpace(last))
	}
}

// Every model failed: she says what her record holds, in its own words, and the error is still given.
func TestAFailedModelGivesTheRecord(t *testing.T) {
	x, l := traced(t, 1020)
	x.Ask = func(context.Context, string, string) (string, error) { return "", context.DeadlineExceeded }
	timerAsked(t, l)
	act, _ := x.AskedAct(context.Background(), "Why did you set that timer?")
	text, err := x.WhyOf(context.Background(), "Why did you set that timer?", act.Seq)
	if err == nil {
		t.Error("the failure is not given")
	}
	for _, w := range []string{`you said "Nina set a timer for 30 minutes."`, "then I set a timer for the timer (in 30 min)."} {
		if !strings.Contains(text, w) {
			t.Errorf("%q is not in %q", w, text)
		}
	}
	// CONTROL: a record with nothing of its own words says nothing (her old sentence follows, in core)
	x2, l2 := traced(t, 1020)
	x2.Ask = x.Ask
	put(t, l2, 1000, "reasoning", "line", "air", map[string]any{"line": "air noticed: warm"})
	put(t, l2, 1001, "call", "air", "", map[string]any{"tool": "home_air", "args": map[string]any{"intent": "ON"}})
	if text, err := x2.Why(context.Background(), "why?"); err == nil || text != "" {
		t.Errorf("%q, %v: an answer from a record with no words", text, err)
	}
	// CONTROL: the surprises' failure is no partial answer
	x.Ask = func(context.Context, string, string) (string, error) { return "half", context.DeadlineExceeded }
	x.WS = &Workspace{Dir: t.TempDir()}
	if _, err := x.WS.Drop("air", map[string]any{"warm": true}, "it was warm", time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	if text, err := x.Surprises(context.Background(), ""); err == nil || text != "" {
		t.Errorf("%q, %v", text, err)
	}
}
