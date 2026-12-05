package explain

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// a log: a light's request and rule (row 7 of run R1, logged at a different log seq), an unrelated air rule in the
// same window, the director's route and its own rule, and the light's earlier row 5 the cone names.
func coneLog(t *testing.T) *nlog.Log {
	t.Helper()
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { L.Close() })
	for i := 0; i < 30; i++ { // the log's seqs run well past the shell's row numbers
		L.Append(10+float64(i)/100, "world", "settle", "", "", map[string]any{}, 1)
	}
	L.Append(95, "reasoning", "event", "lights", "", map[string]any{"line": "lights noticed: Somebody came into the living room.", "text": "Somebody came into the living room.", "rule": "entered[R=r1]", "seq": 5, "run": "R1", "beat": 11}, 1)
	L.Append(99, "reasoning", "result", "air", "", map[string]any{"line": "air done: I start the bedroom ventilation.", "text": "I start the bedroom ventilation.", "rule": "air_on[U=u1]", "seq": 3, "run": "A1", "status": "done"}, 1)
	L.Append(99.5, "tick", "tick-relay", "", "", map[string]any{"what": "goal", "domain": "lights", "goal": "home_mode(home)"}, 1)
	L.Append(100, "dialog", "tool", "", "", map[string]any{"name": "home_lights", "ms": 200.0, "args": map[string]any{"device": "living room ceiling light", "intent": "ON"}, "result": map[string]any{"status": "done"}}, 1)
	L.Append(100.05, "reasoning", "event", "director", "", map[string]any{"line": "director noticed: I carry the wish.", "text": "I carry the wish.", "rule": "route_home[D=lights]", "seq": 9, "run": "D1"}, 1)
	L.Append(100.1, "reasoning", "result", "lights", "", map[string]any{"line": "lights done: I turn the living room ceiling light on.", "text": "I turn the living room ceiling light on.", "rule": "light_on[L=l1]", "seq": 7, "run": "R1", "status": "done", "beat": 12}, 1)
	return L
}

func scripts(d string) string {
	return map[string]string{
		"lights":   "Script of lights (lights): lighting\n- move light on: \"I turn {L} on.\"; needs cmd light on(L); leaves light lit(L).\n- move entered: \"Somebody came into {R}.\"; leaves present(R).",
		"air":      "Script of air (air): ventilation\n- move air on: \"I start {U}.\"; needs cmd air on(U).",
		"director": "Script of director (director): routing\n- move route home: \"I carry the wish.\"; needs wish(D).",
	}[d]
}

func coneX(L *nlog.Log, got *string) *Explainer {
	return &Explainer{Log: L, Root: "../catalog", Rules: scripts, Now: func() float64 { return 101 },
		Ask: func(_ context.Context, sys, prompt string) (string, error) { *got = prompt; return "ok", nil }}
}

// A rule's row number is its shell's, and the log's seq is the log's: kept apart, with values that differ.
func TestARowIsNotTheLogsSeq(t *testing.T) {
	L := coneLog(t)
	lines, _, err := coneX(L, new(string)).Trace(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var light Line
	for _, l := range lines {
		if l.Rule == "light_on[L=l1]" {
			light = l
		}
	}
	if light.Row != 7 || light.Run != "R1" || light.Seq == 7 || light.Seq < 30 {
		t.Fatalf("row %d run %q seq %d: want row 7 of R1, and the log's own seq", light.Row, light.Run, light.Seq)
	}
}

// The words of the question are never read: the same act gives byte-identical rules and rows whatever the
// question's language, and when it names the director. The director's rules come only when the act is its own.
func TestTheQuestionsWordsAreNeverRead(t *testing.T) {
	strip := func(p string) string { return strings.SplitN(p, "# The question", 2)[0] }
	var first string
	for i, q := range []string{"Why did you do that?", "De ce ai făcut asta?", "なぜそうしたの？", "لماذا فعلت ذلك؟", "", "Was it the director's doing?"} {
		var got string
		if _, err := coneX(coneLog(t), &got).Why(context.Background(), q); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strip(got), "- move route home") {
			t.Fatalf("%q: the director's rules for a light's act:\n%s", q, got)
		}
		if i == 0 {
			first = strip(got)
		} else if strip(got) != first {
			t.Fatalf("%q changed the rules or rows:\n%s\n---\n%s", q, first, strip(got))
		}
	}
}

// Off ("explain: {cone: false}") preserves the window prompt with proposal attribution.
// The old director question gave director rules for a light's act.
// Off asks no cone and logs no explain/why row.
func TestOffKeepsTheWindowWithProposalAttribution(t *testing.T) {
	local := time.Local // the prompts hold local times, and testdata was made in UTC+2: the same bytes in any zone
	time.Local = time.FixedZone("UTC+2", 2*60*60)
	t.Cleanup(func() { time.Local = local })
	read := func(n int) string {
		b, err := os.ReadFile(filepath.Join("testdata", fmt.Sprintf("main-%d.txt", n)))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "call: the person asked", "call: Nina proposed")
	}
	strip := func(p string) string { return strings.SplitN(p, "# The question", 2)[0] }
	var why string
	for i, q := range []string{"Why did you do that?", "Was it the director's doing?", ""} {
		L := coneLog(t)
		var got string
		x := coneX(L, &got)
		x.Cone = func(string, string, int, string, metishome.WhyStopRule) metishome.WhyCone {
			t.Fatal("the cone was asked with the switch off")
			return metishome.WhyCone{}
		}
		x.Why(context.Background(), q)
		if i == 0 {
			why = got
		}
		switch i {
		case 1: // the director question: main differs (its rules), the branch is the plain why's rules and rows
			if got == read(1) || strip(got) != strip(why) {
				t.Errorf("the director question:\nmain:\n%s\nbranch:\n%s", read(1), got)
			}
		default:
			if got != read(i) {
				t.Errorf("%q: not main's bytes:\nmain:\n%s\nbranch:\n%s", q, read(i), got)
			}
		}
		if _, ok, _ := L.Latest(context.Background(), "explain", "why"); ok {
			t.Errorf("%q: off logged an explain/why row", q)
		}
	}
}

// On, and the act a rule's row of a known run: the cone replaces the window. Its rows (the act and its maker, in
// order), only its domain's rules, the stops grouped and counted, the request before it; the unrelated air rule and
// the director's are gone. The log says which way and why. The cone is asked for exactly that run, row and rule.
func TestTheConeReplacesTheWindow(t *testing.T) {
	L := coneLog(t)
	var got string
	x := coneX(L, &got)
	x.UseCone = true
	var asked string
	x.Cone = func(d, run string, row int, rule string, stop metishome.WhyStopRule) metishome.WhyCone {
		asked = d + " " + run + " " + rule + " " + stop.Kind
		if row != 7 {
			t.Fatalf("asked row %d", row)
		}
		return metishome.WhyCone{Status: "ok", Root: 7, Entries: []metishome.WhyEntry{
			{Row: 5, Rule: "entered[R=r1]", Kind: "clause"}, {Row: 7, Rule: "light_on[L=l1]", Kind: "clause"}},
			Stops: []metishome.WhyStop{{Kind: "input", Row: 6, Rule: "do +cmd_light_on(l1)", To: 7}, {Kind: "start", Atom: "light_ok(l1)", To: 7},
				{Kind: "start", Atom: "light_in(l1,r1)", To: 5}, {Kind: "already", Row: 2, Rule: "entered[R=r1]", To: 5, Count: 3}}}
	}
	if _, err := x.Why(context.Background(), "Why?"); err != nil {
		t.Fatal(err)
	}
	if asked != "lights R1 light_on[L=l1] full" {
		t.Fatalf("asked %q", asked)
	}
	body := strings.SplitN(got, "# The question", 2)[0]
	for _, want := range []string{"(lights)", "- move light on:", "- move entered:", "Somebody came into the living room.", "I turn the living room ceiling light on.",
		"came from outside this domain: do +cmd_light_on(l1) (1)", "already so when this run began (2)", "made by the move entered (not followed further) (3)",
		"# The proposal before it", "call: Nina proposed home_lights"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in:\n%s", want, body)
		}
	}
	for _, not := range []string{"bedroom ventilation", "move air on", "route home", "# The trace"} {
		if strings.Contains(body, not) {
			t.Errorf("%q in the cone's prompt:\n%s", not, body)
		}
	}
	if strings.Index(body, "Somebody came") > strings.Index(body, "I turn the living room") {
		t.Error("the cone's rows are not in order")
	}
	if w := lastWay(t, L); w["way"] != "cone" {
		t.Fatalf("the log's way: %v", w)
	}
}

// A cone that is not given (another run, not kept, another rule, unavailable): today's window, and the log says why.
func TestAConeNotGivenFallsBackToTheWindow(t *testing.T) {
	L := coneLog(t)
	var got, plain string
	coneX(coneLog(t), &plain).Why(context.Background(), "why?")
	x := coneX(L, &got)
	x.UseCone = true
	x.Cone = func(string, string, int, string, metishome.WhyStopRule) metishome.WhyCone {
		return metishome.WhyCone{Status: "another run", Why: "the row is of a run that is over"}
	}
	x.Why(context.Background(), "why?")
	if got != plain {
		t.Fatalf("not today's window:\n%s\n---\n%s", plain, got)
	}
	if w := lastWay(t, L); w["way"] != "window" || !strings.Contains(w["why"].(string), "another run") {
		t.Fatalf("the log's way: %v", w)
	}
}

// The director's own act gets the director's rules.
func TestTheDirectorsActGetsItsRules(t *testing.T) {
	x := &Explainer{Rules: scripts}
	lines := []Line{{Domain: "director", Rule: "route_home[D=lights]"}, {Domain: "lights", Rule: "light_on[L=l1]"}}
	if s := x.firedRules(lines, "director"); !strings.Contains(s, "route home") {
		t.Fatalf("the director's act without its rules:\n%s", s)
	}
	if s := x.firedRules(lines, "lights"); strings.Contains(s, "route home") {
		t.Fatalf("a light's act with the director's rules:\n%s", s)
	}
}

func lastWay(t *testing.T, L *nlog.Log) map[string]any {
	t.Helper()
	e, ok, err := L.Latest(context.Background(), "explain", "why")
	if err != nil || !ok {
		t.Fatalf("no explain/why in the log: %v", err)
	}
	var d map[string]any
	json.Unmarshal(e.Data, &d)
	return d
}

func onX(L *nlog.Log, got *string, c metishome.WhyCone, stop string, asked *metishome.WhyStopRule) *Explainer {
	x := coneX(L, got)
	x.UseCone, x.ConeStop = true, metishome.WhyStopRule{Kind: stop}
	x.Cone = func(_, _ string, _ int, _ string, st metishome.WhyStopRule) metishome.WhyCone {
		if asked != nil {
			*asked = st
		}
		return c
	}
	return x
}

// 1. A cone row with no line in the log says only that, with its rule and bindings: nothing about when.
// 2. A log line is used only for a row whose rule it is, bindings included (row 5 here is another rule's).
func TestAConeRowWithoutItsLineSaysOnlyThat(t *testing.T) {
	var got string
	c := metishome.WhyCone{Status: "ok", Root: 7, Entries: []metishome.WhyEntry{
		{Row: 5, Rule: "vacant_off[R=r1,L=l1]", Kind: "clause"}, {Row: 7, Rule: "light_on[L=l1]", Kind: "clause"}}}
	onX(coneLog(t), &got, c, "", nil).Why(context.Background(), "Why?")
	if !strings.Contains(got, "(by move vacant off, vacant_off[R=r1,L=l1]): no line in the log") {
		t.Errorf("no plain 'no line in the log':\n%s", got)
	}
	for _, not := range []string{"earlier", "quarter of an hour", "Somebody came into the living room"} {
		if strings.Contains(strings.SplitN(got, "# The question", 2)[0], not) {
			t.Errorf("%q in:\n%s", not, got)
		}
	}
}

// 3. "One of" is said: for a link (the atom, and the move that took it) and for a stop, never grouped with a certain one.
func TestOneOfIsSaid(t *testing.T) {
	var got string
	c := metishome.WhyCone{Status: "ok", Root: 7, Entries: []metishome.WhyEntry{
		{Row: 5, Rule: "entered[R=r1]", Kind: "clause", Gave: []metishome.WhyGave{{Atom: "present(r1)", To: 7, OneOf: true}}},
		{Row: 7, Rule: "light_on[L=l1]", Kind: "clause"}},
		Stops: []metishome.WhyStop{{Kind: "input", Row: 6, Rule: "do +cmd", To: 7}, {Kind: "input", Row: 4, Rule: "do +cmd", To: 7, OneOf: true}}}
	onX(coneLog(t), &got, c, "", nil).Why(context.Background(), "Why?")
	for _, want := range []string{"only one of several rows that may have made present(r1), which the move light on took",
		"came from outside this domain: do +cmd (1)\n", "came from outside this domain: do +cmd; only one of several possible makers (1)"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

// 4. window starts at the first beat of the act's chain in its domain and run (from the log's beat); with none, the
// window prompt, and the reason logged.
func TestTheWindowStopStartsAtTheChainsFirstBeat(t *testing.T) {
	var got string
	var asked metishome.WhyStopRule
	c := metishome.WhyCone{Status: "ok", Root: 7, Entries: []metishome.WhyEntry{{Row: 7, Rule: "light_on[L=l1]", Kind: "clause"}}}
	onX(coneLog(t), &got, c, metishome.WhyWindow, &asked).Why(context.Background(), "Why?")
	if asked.Kind != metishome.WhyWindow || asked.FromBeat != 12 {
		t.Fatalf("asked %+v, want window from beat 12 (the act's chain: the request, then row 7 at beat 12)", asked)
	}
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db")) // an act whose chain has no beat: the window cannot be told
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	L.Append(100.2, "reasoning", "result", "lights", "", map[string]any{"line": "lights done: I turn it off.", "text": "I turn it off.", "rule": "light_off[L=l1]", "seq": 8, "run": "R1", "status": "done"}, 1)
	x := onX(L, &got, c, metishome.WhyWindow, nil)
	x.Now = func() float64 { return 101 }
	x.Why(context.Background(), "Why?")
	if w := lastWay(t, L); w["way"] != "window" || !strings.Contains(w["why"].(string), "no beat") {
		t.Fatalf("the log's way: %v", w)
	}
}

// 5. A count is of different rows: one input row that gave two atoms is one.
func TestAStopsCountIsOfRows(t *testing.T) {
	s := stopsText([]metishome.WhyStop{{Kind: "input", Row: 6, Rule: "do +a +b", Atom: "a", To: 7}, {Kind: "input", Row: 6, Rule: "do +a +b", Atom: "b", To: 7},
		{Kind: "already", Row: 2, Rule: "entered[R=r1]", Count: 3}, {Kind: "limit", Count: 4}})
	for _, want := range []string{"do +a +b (1)", "move entered (not followed further) (3)", "more than the walk follows (not shown) (4)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in:\n%s", want, s)
		}
	}
}

// 6. The line on necessity is always there, with stops or none.
func TestTheNecessityLineIsAlwaysThere(t *testing.T) {
	var got string
	c := metishome.WhyCone{Status: "ok", Root: 7, Entries: []metishome.WhyEntry{{Row: 7, Rule: "light_on[L=l1]", Kind: "clause"}}}
	onX(coneLog(t), &got, c, "", nil).Why(context.Background(), "Why?")
	if !strings.Contains(got, "nothing here shows that it would not have happened otherwise") {
		t.Fatalf("no line on necessity:\n%s", got)
	}
}
