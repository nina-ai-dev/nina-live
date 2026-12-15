package narration

import (
	"encoding/json"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

func row(t *testing.T, stream, kind, key string, d map[string]any) Row {
	t.Helper()
	b, _ := json.Marshal(d)
	r, ok := rowOf(nlog.Event{Seq: 1, At: 1, Stream: stream, Kind: kind, Key: key, Data: b})
	if !ok {
		t.Fatalf("no row of %s %s", stream, kind)
	}
	return r
}

// None of a person's words leaves the device: also when the request that said them is in no row (a timer rings long
// after it), in whatever row they are, however they are written.
func TestNoWordsOfAPersonLeave(t *testing.T) {
	rule := func(dom, name, status, line string) Row {
		return row(t, "reasoning", "event", dom, map[string]any{"rule": name, "status": status, "text": line, "line": line})
	}
	ask := func(name string, args map[string]any) Row {
		return row(t, "dialog", "tool", "", map[string]any{"name": name, "args": args, "ms": 10.0, "result": map[string]any{"status": "done"}})
	}
	for what, r := range map[string]Row{
		"a ring":             rule("timers", "ring[T=k1]", "", "Time's up: the SECRET results."),
		"a reminder":         rule("timers", "remind[T=k1]", "", "Reminder: the SECRET results."),
		"an agenda line":     rule("agenda", "todo[L=shopping]", "done", "I add the SECRET results."),
		"a domain not known": rule("messages", "said[M=m1]", "", "They wrote: the SECRET results."),
		"a request's words":  ask("home_timers", map[string]any{"intent": "SET", "subject": "the SECRET results"}),
		"a request's list":   ask("home_agenda", map[string]any{"intent": "TODO", "items": []any{"the SECRET results"}}),
		"a request's device": ask("home_lights", map[string]any{"intent": "ON", "device": "the lamp by the SECRET results"}),
		"a verb made up":     ask("home_lights", map[string]any{"intent": "read the SECRET results"}),
		"a tool made up":     ask("home_the SECRET results", map[string]any{"intent": "ON"}),
		"a surprise":         row(t, "surprise", "x", "agenda", map[string]any{"why": "the SECRET results"}),
		"a held request":     row(t, "tick", "tick-held", "", map[string]any{"domain": "agenda", "rule": "r", "why": "the SECRET results"}),
		"a question":         row(t, "tick", "tick-question", "", map[string]any{"director": "director", "atoms": []string{"the SECRET results"}}),
	} {
		if !strings.Contains(r.Text, "SECRET") {
			t.Errorf("CONTROL: %s: not in the row itself: %s", what, r.Text)
		}
		if got := strings.Join(grouped(Remote([]Row{r})), "\n"); strings.Contains(strings.ToUpper(got), "SECRET") {
			t.Errorf("%s leaves the device: %s", what, got)
		}
	}
	// the control: what the home did with its devices is still told, and the rule and its status always are
	got := strings.Join(grouped(Remote([]Row{rule("lights", "light_on[L=l1]", "done", "I turn the hall light on."),
		rule("timers", "set_full", "refused", "I can't set another timer: the SECRET results.")})), "\n")
	for _, want := range []string{"hall light", "timers", "set full", "refused"} {
		if !strings.Contains(got, want) {
			t.Errorf("CONTROL: %q is not told:\n%s", want, got)
		}
	}
}

func TestVentilationProposalKeepsItsActualSource(t *testing.T) {
	const question = "Is the bedroom ventilation running?"
	for _, trial := range []struct {
		status, reason string
		enforced       bool
	}{
		{"done", "no evidence", false},
		{"refused", "information question", true},
	} {
		row := row(t, "dialog", "tool", "", map[string]any{
			"name": "home_air", "args": map[string]any{"intent": "ON", "device": "bedroom ventilation"},
			"result": map[string]any{"status": trial.status},
			"trace": map[string]any{"turn": 1, "call": "call-1", "words": question, "verdicts": []any{
				map[string]any{"check": "dialogue", "outcome": "clarify", "reason": trial.reason, "enforced": trial.enforced},
			}},
		})
		if !strings.Contains(row.Text, question) || !strings.Contains(row.Text, "Nina proposed") ||
			!strings.Contains(row.Text, trial.reason) || strings.Contains(row.Text, "the person asked") {
			t.Errorf("incorrect local attribution: %s", row.Text)
		}
		remote := Remote([]Row{row})[0].Text
		if strings.Contains(remote, question) || strings.Contains(remote, "bedroom") ||
			strings.Contains(remote, "the person asked") || !strings.Contains(remote, "Nina proposed") ||
			!strings.Contains(remote, "clarify") {
			t.Errorf("incorrect remote attribution: %s", remote)
		}
	}
}

// The request row names the call's arguments in words, never as JSON (revisor's narration-heldout.md: `Nina proposed
// music {"device":"music","intent":"something else"}` was told back as "Nina asked for something else music"): the
// intent first, a device that only repeats the domain left out. CONTROL: a device that names a thing stays.
func TestTheRequestRowSaysTheCallInWords(t *testing.T) {
	for args, want := range map[string]string{
		`{"device":"music","intent":"something else"}`:          `request: Nina proposed music: intent "something else" (answered done)`,
		`{"device":"hall light","intent":"ON"}`:                 `request: Nina proposed lights: intent "ON", device "hall light" (answered done)`,
		`{"intent":"SET","duration_s":600,"label":"the bread"}`: `request: Nina proposed timers: intent "SET", duration s 600, label "the bread" (answered done)`,
	} {
		var a map[string]any
		json.Unmarshal([]byte(args), &a)
		name := map[bool]string{true: "home_music", false: "home_lights"}[strings.Contains(args, "music")]
		if strings.Contains(args, "SET") {
			name = "home_timers"
		}
		r := row(t, "dialog", "tool", "", map[string]any{"name": name, "args": a, "ms": 10.0, "result": map[string]any{"status": "done"}})
		if !strings.HasPrefix(r.Text, want) || strings.ContainsAny(r.Text, "{}") {
			t.Errorf("%s: %s, want %s", args, r.Text, want)
		}
	}
}

// A held move is named as a move, and it is in the moves block with its meaning, as a fired one is (revisor's
// narration-heldout.md: `held: music's something waits (no grant: not the holder)` was told back with "something" as
// the thing). CONTROL: a held row without its rule is not in the block.
func TestAHeldMoveIsInTheMovesBlock(t *testing.T) {
	r := row(t, "tick", "tick-held", "", map[string]any{"domain": "music", "rule": "something",
		"why": "no grant: music does not hold the speaker"})
	if r.Text != "held: music's move something waits (no grant: music does not hold the speaker)" {
		t.Errorf("the row: %s", r.Text)
	}
	n := &Narrator{Rules: func(string) string { return "- move something: play what the person likes now, no kind named" }}
	if got := n.rulesOf([]Row{r}); len(got) != 1 || got[0].Entry != "move something: play what the person likes now, no kind named" {
		t.Errorf("the moves block: %+v", got)
	}
	r.Rule = ""
	if got := n.rulesOf([]Row{r}); len(got) != 0 {
		t.Errorf("CONTROL: a row with no rule in the block: %+v", got)
	}
}
