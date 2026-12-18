package dialoguegate

import (
	"context"
	"fmt"
	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"strings"
	"testing"
	"time"
)

type sink struct{ verdicts []map[string]any }

func (s *sink) rec(kind, _ string, data any) {
	if kind == "verdict" {
		s.verdicts = append(s.verdicts, data.(map[string]any))
	}
}

func setup(enforce bool) (*Gate, *sink, *int) {
	s := &sink{}
	g := New(enforce, s.rec)
	g.Wait = 10 * time.Millisecond
	calls := new(int)
	return g, s, calls
}

func tool(calls *int) ToolFunc {
	return func(context.Context, map[string]any) map[string]any {
		*calls++
		return map[string]any{"status": "done", "task": "t1"}
	}
}

func turn(g *Gate, id, words string, note bool) {
	g.Observe(map[string]any{"ev": "turn", "turn": id, "text": words, "note": note})
}

func call(g *Gate, f ToolFunc, args map[string]any) map[string]any {
	return f(context.Background(), args)
}

func last(s *sink) string { return s.verdicts[len(s.verdicts)-1]["outcome"].(string) }

// One quote carrying two requests: one was not asked for ("yeah, please" after a refused ON
// turned the ventilation OFF, her log 2026-11).
func TestTheSameWordsForTwoDeedsAreNotBothCommitted(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "u1", "Fresh air sounds perfect.", false)
	call(g, f, map[string]any{"card": "climate", "intent": "air", "act": "request", "evidence": "fresh air sounds perfect"})
	if last(s) != Committed {
		t.Fatalf("airing: %v", s.verdicts)
	}
	r := call(g, f, map[string]any{"card": "climate", "intent": "off", "act": "request", "evidence": "fresh air sounds perfect"})
	if last(s) != Clarify || r["status"] != "refused" || *calls != 1 {
		t.Fatalf("the second deed went through: %v %v calls=%d", s.verdicts, r, *calls)
	}
}

// A read on the same words is no deed: the person's request beside it goes through (localhost, 2026-12-15: "The air is
// too dry in here: the humidity is too low; I'd like it more humid." read the comfort card and was refused as
// consider, "the same words for two deeds"). CONTROL: without NoDeed it is refused as before; two deeds still are.
func TestAReadOnTheSameWordsIsNoSecondDeed(t *testing.T) {
	for _, knows := range []bool{true, false} {
		g, s, calls := setup(true)
		if knows {
			g.NoDeed = func(tool string, args map[string]any) bool {
				return tool == "home_comfort" && args["intent"] == "QUERY"
			}
		}
		read, wish := g.Wrap("home_comfort", tool(calls)), g.Wrap("consider", tool(calls))
		turn(g, "u1", "It's too dry in here; I'd like it more humid.", false)
		ev := "it's too dry in here; i'd like it more humid"
		call(g, read, map[string]any{"intent": "QUERY", "act": "statement", "evidence": ev})
		call(g, wish, map[string]any{"what": "wanted", "act": "request", "evidence": ev})
		if knows && (last(s) != Committed || *calls != 2) {
			t.Fatalf("the wish beside a read was refused: %v calls=%d", s.verdicts, *calls)
		}
		if !knows && last(s) != Clarify {
			t.Fatalf("CONTROL: without NoDeed the second call passed: %v", s.verdicts)
		}
		if knows { // two deeds on one quote: still asked which
			call(g, g.Wrap("home_air", tool(calls)), map[string]any{"intent": "ON", "act": "request", "evidence": ev})
			if last(s) != Clarify {
				t.Fatalf("a second deed on the wish's words passed: %v", s.verdicts)
			}
		}
	}
}

// A quote the person did not say is not evidence.
func TestAQuoteNotSaidIsRejected(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "u1", "It's warm in here.", false)
	call(g, f, map[string]any{"card": "music", "intent": "play", "act": "request", "evidence": "play some jazz"})
	if last(s) != Rejected || *calls != 0 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
}

// The wrong-step yes: the words also name another step than the one the call does.
func TestAnAnswerNamingAnotherStepAsksWhichStep(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "u1", "Yes, add the substitute ingredient to the prep list.", false)
	call(g, f, map[string]any{"card": "dinner", "intent": "drop", "act": "request", "evidence": "yes", "also": []any{"add the substitute ingredient"}})
	if last(s) != Clarify || *calls != 0 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
}

// News is nobody's turn: a call made while she answers a NOTE is not the person's request.
func TestNewsIsNobodysTurn(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	turn(g, "n1", "NOTE (info): the kitchen is 27°", true)
	call(g, f, map[string]any{"card": "climate", "intent": "cool", "act": "request", "evidence": "the kitchen is 27"})
	if last(s) != Rejected || *calls != 0 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
}

// One clear request goes through once; the same request again in the turn is a duplicate.
func TestOnceAndShadow(t *testing.T) {
	g, s, calls := setup(false) // shadow: verdicts recorded, nothing blocked
	f := g.Wrap("delegate", tool(calls))
	turn(g, "u1", "Could you find out when the bakery opens tomorrow?", false)
	a := map[string]any{"goal": "find when the bakery opens tomorrow", "act": "request", "evidence": "when the bakery opens tomorrow"}
	call(g, f, a)
	if last(s) != Committed {
		t.Fatal(s.verdicts)
	}
	call(g, f, a)
	if last(s) != Duplicate || *calls != 2 {
		t.Fatalf("shadow must not block: %v calls=%d", s.verdicts, *calls)
	}
	if blk, _ := g.TaskCall("t1", "home_lights", nil); blk {
		t.Fatal("a task's step is a proposal for agency, not blocked by the gate")
	}
}

// Without the turn's event (the race lost, or no turn at all) the call has no person's turn.
func TestNoTurn(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("attended", tool(calls))
	call(g, f, map[string]any{"card": "lights", "intent": "on", "act": "request", "evidence": "lights on"})
	if last(s) != Rejected || *calls != 0 {
		t.Fatal(s.verdicts)
	}
}

func TestSaidToleratesTranscription(t *testing.T) {
	if !said("uh, could you, um, turn the lights on in the kitchen?", "turn the lights on in the kitchen") {
		t.Fatal("a quote with fillers removed is what was said")
	}
	if said("open the window", "close the blinds") {
		t.Fatal("other words are not what was said")
	}
}

// Live's turn ids restart at 1 in each session (her log, 2026-11-24..12-03: 69 ids over 629
// turns): the same request in another session's turn 1 is not a duplicate.
func TestASessionsTurnOneIsNotAnEarlierSessions(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("home_lights", tool(calls))
	a := map[string]any{"intent": "ON", "act": "request", "evidence": "lights on"}
	turn(g, "1", "Lights on, please.", false)
	call(g, f, a)
	g.Observe(map[string]any{"ev": "sleep"})
	turn(g, "1", "Lights on, please.", false)
	call(g, f, a)
	if last(s) != Committed || *calls != 2 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
}

// Her reading of the moment is her own: no quote is asked of it, and it does not use up the
// person's words (the temperament card: "call this, silently and before you answer").
func TestHerObservationIsNotTheirRequest(t *testing.T) {
	g, s, calls := setup(true)
	g.Observations = map[string]bool{"home_persona MOMENT": true}
	f := g.Wrap("home_persona", tool(calls))
	m := g.Wrap("home_music", tool(calls))
	turn(g, "1", "I had an awful day at work.", false)
	call(g, f, map[string]any{"intent": "MOMENT", "moment": "distress"})
	if last(s) != Committed {
		t.Fatal(s.verdicts)
	}
	call(g, m, map[string]any{"intent": "PLAY", "genre": "ambient", "act": "request", "evidence": "awful day at work"})
	if last(s) != Committed || *calls != 2 {
		t.Fatalf("%v calls=%d", s.verdicts, *calls)
	}
	call(g, f, map[string]any{"intent": "MOOD", "mood": "calm", "act": "request", "evidence": "awful day at work"})
	if last(s) != Clarify {
		t.Fatal("a mood is the person's wish: the same words cannot carry it too", s.verdicts)
	}
}

// TestTheForceIsTheInterpretersAndGoesWithTheCall: the gate reads no words to tell a question from a request. The
// voice names the turn's act; a call with none is asked for it; one with an act goes on with it (what becomes of a
// deed that was only mentioned is the agency's); with no quote the whole turn is the call's evidence, so timers and
// lists are not held for the lack of one; and a task carries the force of the turn that asked for it.
func TestTheForceIsTheInterpretersAndGoesWithTheCall(t *testing.T) {
	g, recs, _ := setup(true)
	var forces []string
	f := g.Wrap("home_timers", func(ctx context.Context, a map[string]any) map[string]any {
		forces = append(forces, Force(ctx))
		if _, there := a["act"]; there {
			t.Error("the act reached the tool's arguments")
		}
		return map[string]any{"status": "done"}
	})
	turn(g, "1", "set a timer for the tea, four minutes", false)
	if r := call(g, f, map[string]any{"intent": "SET", "minutes": 4}); r["status"] != "refused" {
		t.Fatalf("no act: %v", r)
	}
	// an act that is no force ("wanted", localhost 2026-12-11: twice the model then dropped the wish and called with
	// what=is) is told a wish is a request and to call again as it was
	if r := call(g, f, map[string]any{"intent": "SET", "minutes": 4, "act": "wanted"}); r["status"] != "refused" ||
		!strings.Contains(fmt.Sprint(r["text"]), "is a request") || !strings.Contains(fmt.Sprint(r["text"]), "as it was") {
		t.Fatalf("an act that is no force: %v", r)
	}
	if r := call(g, f, map[string]any{"intent": "SET", "minutes": 4, "act": "request"}); r["status"] != "done" {
		t.Fatalf("a request with no quote: %v %v", r, recs.verdicts)
	}
	turn(g, "2", "is a timer running?", false)
	if r := call(g, f, map[string]any{"intent": "SET", "minutes": 4, "act": "question", "force": "request"}); r["status"] != "done" {
		t.Fatalf("a question goes on, with its force: %v", r)
	}
	if len(forces) != 2 || forces[0] != "request" || forces[1] != "question" {
		t.Fatalf("forces: %v", forces)
	}
	d := g.Wrap("delegate", func(context.Context, map[string]any) map[string]any { return map[string]any{"task": "t7"} })
	turn(g, "3", "what is the weather tomorrow?", false)
	call(g, d, map[string]any{"goal": "tomorrow's weather", "act": "question"})
	args := map[string]any{"intent": "ON", "force": "request"}
	if block, _ := g.TaskCall("t7", "home_lights", args); block || args["force"] != "question" {
		t.Fatalf("a task's call carries its turn's force: %v", args)
	}
	turn(g, "4", "look up the bakery's hours and put them on the list", false)
	d2 := g.Wrap("delegate", func(context.Context, map[string]any) map[string]any { return map[string]any{"task": "t8"} })
	call(g, d2, map[string]any{"goal": "the bakery's hours, on the list", "act": "request"})
	args = map[string]any{"intent": "TODO", "force": "question"}
	if g.TaskCall("t8", "home_agenda", args); args["force"] != nil {
		t.Fatalf("a requested task asks as a request: %v", args)
	}
}

// A turn her registry took as the answer to her question is spent as that answer: nothing else of it goes (Pascal,
// 2026-12-11: on "Yes, you may share it." the voice also kept "document permission" as the person's name; the rule:
// nina-controller).
func TestATurnTakenAsHerQuestionsAnswerAsksForNothingElse(t *testing.T) {
	g, s, calls := setup(true)
	f := g.Wrap("home_told", tool(calls))
	turn(g, "u1", "Yes, you may share it.", false)
	const became = "That yes does not count: only the administrator can say yes to this. Nothing was done."
	if !g.Spend(became) {
		t.Fatal("no turn to spend")
	}
	r := call(g, f, map[string]any{"intent": "KEEP", "relation": "named", "value": "document permission", "act": "request"})
	if last(s) != Rejected || *calls != 0 || !strings.Contains(fmt.Sprint(r["text"]), "their answer to your question") {
		t.Fatalf("a call of the spent turn: %v %v calls=%d", s.verdicts, r, *calls)
	}
	if r[AnswerField] != became { // F7: what became of their answer, said with the refusal, never guessed
		t.Fatalf("the spent turn's refusal does not say what became of the answer: %v", r)
	}
	// CONTROL: the next turn asks again as any turn
	turn(g, "u2", "My name is Ana.", false)
	call(g, f, map[string]any{"intent": "KEEP", "relation": "named", "value": "Ana", "act": "statement"})
	if last(s) != Committed || *calls != 1 {
		t.Fatalf("the next turn: %v calls=%d", s.verdicts, *calls)
	}
	turn(g, "u3", "Turn it off.", false) // CONTROL: a refusal of a turn not spent carries no answer
	if r := call(g, f, map[string]any{"intent": "KEEP"}); r[AnswerField] != nil {
		t.Fatalf("CONTROL: an unspent turn's refusal: %v", r)
	}
}

// A request said to someone else is not hers, whatever it names, her name in it or not (claudia's voice explorer,
// 2026-12-18, case 6: "Nina picked this photo… but Elena, turn that down a little" put photos on her screen and asked a
// light dimmed). The interpreter names the addressee (to); the gate reads no words for it. CONTROLS: the same words said
// to her, or to everyone, go through; a call that names no addressee is hers, as before.
func TestARequestSaidToSomeoneElseIsNotHers(t *testing.T) {
	const words = "Nina picked this photo, but Elena, turn that down a little."
	for _, c := range []struct {
		to   any
		want string
	}{{"someone else", Rejected}, {"Someone Else", Rejected}, {"you", Committed}, {"everyone", Committed}, {nil, Committed}} {
		g, s, calls := setup(true)
		f := g.Wrap("home_lights", tool(calls))
		turn(g, "u1", words, false)
		args := map[string]any{"intent": "DIMMER", "act": "request", "evidence": "turn that down a little"}
		if c.to != nil {
			args[SaidTo] = c.to
		}
		r := call(g, f, args)
		if got := last(s); got != c.want {
			t.Errorf("to %v: %s, want %s (%v)", c.to, got, c.want, s.verdicts)
		}
		if c.want == Rejected && (*calls != 0 || r["status"] != "refused" || !strings.Contains(str(r["text"]), "someone else")) {
			t.Errorf("to %v: the home was asked (%d) or she was not told why: %v", c.to, *calls, r)
		}
		// nothing of it is owed to the person: the result is quiet, and her voice is not asked to speak of it
		if quiet, _ := r[dialogue.QuietField].(bool); quiet != (c.want == Rejected) {
			t.Errorf("to %v: quiet %v", c.to, r[dialogue.QuietField])
		}
		if c.want == Committed && *calls != 1 {
			t.Errorf("CONTROL to %v: not done", c.to)
		}
	}
}

// Every other tool of hers made on the person's words carries the addressee too (Addressed): said to someone else, it
// is refused quietly and not run, whatever the tool (case 6: "Nina picked this photo… but Elena, …" closed and showed
// photos on her screen). CONTROLS: her own showing said to the person, or to everyone, runs (without the gate's
// argument); none named runs as before; with the gate not enforced, it runs and the verdict is only recorded.
func TestAnyToolOfHersMadeOnWordsToSomeoneElseIsNotRun(t *testing.T) {
	for _, c := range []struct {
		to      any
		enforce bool
		runs    bool
	}{{"someone else", true, false}, {"you", true, true}, {"everyone", true, true}, {nil, true, true}, {"someone else", false, true}} {
		g, s, _ := setup(c.enforce)
		var got map[string]any
		f := g.Addressed("screen", func(_ context.Context, a map[string]any) map[string]any {
			got = a
			return map[string]any{"status": "done", "text": "the photos are on the screen"}
		})
		turn(g, "u1", "Nina picked this photo, but Elena, turn that down a little.", false)
		args := map[string]any{"show": "photos"}
		if c.to != nil {
			args[SaidTo] = c.to
		}
		r := f(context.Background(), args)
		if (got != nil) != c.runs {
			t.Errorf("said to %v (enforced %v): ran %v", c.to, c.enforce, got != nil)
		}
		if _, leaked := got[SaidTo]; leaked {
			t.Errorf("said to %v: the gate's argument reached the tool: %v", c.to, got)
		}
		if !c.runs {
			if quiet, _ := r[dialogue.QuietField].(bool); !quiet || r["status"] != "refused" || last(s) != Rejected {
				t.Errorf("said to someone else: not refused quietly: %v %v", r, s.verdicts)
			}
		}
		if c.to == "someone else" && !c.enforce && last(s) != Rejected {
			t.Errorf("CONTROL: shadow: the verdict was not recorded: %v", s.verdicts)
		}
	}
}
