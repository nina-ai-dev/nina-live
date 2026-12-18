package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/view"
)

type lateVoice struct{ notes, context []string }

func (v *lateVoice) Context(_, line string)         { v.context = append(v.context, line) }
func (v *lateVoice) Note(level, text string) error { v.notes = append(v.notes, level+": "+text); return nil }

func lateCore(t *testing.T) (*Core, *lateVoice) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { L.Close() })
	v := &lateVoice{}
	return &Core{Log: L, Cfg: Config{Now: func() float64 { return 100 }},
		View: &view.Port{Levels: map[string]string{"result": "context"}, Voice: func() view.Voice { return v }}}, v
}

func result(id, status, text string) metishome.Reasoning {
	return metishome.Reasoning{Domain: "scenes", Kind: "result", Status: status, Text: text, Line: "scenes " + status + ": " + text,
		Reply: map[string]any{"id": id}}
}

var notDecided = metishome.Outcome{Status: "pending", Text: "the rules have not decided yet; the outcome will come in REASONING"}

// A request of the person's that her rules had not decided when her voice's call gave up is said as asked, and its
// outcome, when it comes, is said to them past the narration knob (claudia's voice explorer, 2026-12-18, case 9: "make
// a quiet working scene" came back pending and the person heard nothing). The same when the outcome came as the call
// gave up. CONTROLS: a call answered done, a task's call, another request's outcome: context only, nothing said.
func TestARequestLeftPendingIsSaidAsAskedAndItsOutcomeToThePerson(t *testing.T) {
	const said = "Make a quiet working scene, but don't switch the ventilation off."
	k, v := lateCore(t)
	_, id := k.lateExpect(context.Background(), said)
	if id == "" {
		t.Fatal("her voice's call has no id")
	}
	o := k.lateCalled(id, notDecided)
	if o.Status != "pending" || o.Text != PendingAsked || strings.Contains(o.Text, "REASONING") {
		t.Fatalf("pending as her voice is told it: %+v", o)
	}
	k.reasoning(result("other", "done", "The kitchen light is on.")) // CONTROL: another request's
	k.reasoning(result(id, "done", "The home turns the focus."))
	if len(v.notes) != 1 || !strings.HasPrefix(v.notes[0], "important+ask: ") || !strings.Contains(v.notes[0], said) ||
		!strings.Contains(v.notes[0], "done: The home turns the focus.") {
		t.Fatalf("its outcome to the person: %q", v.notes)
	}
	if len(v.context) != 1 || !strings.Contains(v.context[0], "kitchen") {
		t.Errorf("CONTROL: another request's outcome is context: %q", v.context)
	}

	// the outcome came as the call gave up: said once, when the call answers pending
	k, v = lateCore(t)
	_, id = k.lateExpect(context.Background(), said)
	k.reasoning(result(id, "refused", "Nothing was done: no ventilation here."))
	if len(v.notes) != 0 {
		t.Fatalf("said before the call answered: %q", v.notes)
	}
	k.lateCalled(id, notDecided)
	if len(v.notes) != 1 || !strings.Contains(v.notes[0], "refused: Nothing was done") {
		t.Fatalf("the outcome that came first: %q", v.notes)
	}

	// CONTROL: a call answered done: her voice has it; the result is context only
	k, v = lateCore(t)
	_, id = k.lateExpect(context.Background(), said)
	k.reasoning(result(id, "done", "The home turns the focus."))
	k.lateCalled(id, metishome.Outcome{Status: "done", Text: "The home turns the focus."})
	k.reasoning(result(id, "done", "The home turns the focus."))
	if len(v.notes) != 0 || len(k.late.asked) != 0 {
		t.Errorf("CONTROL: done in the call: %q, %d owed", v.notes, len(k.late.asked))
	}

	// CONTROL: a task's call: its task follows it up
	k, v = lateCore(t)
	ctx, id := k.lateExpect(tasks.WithTask(context.Background(), "t1"), said)
	if id != "" || metishome.ProposalID(ctx) != "" {
		t.Fatalf("CONTROL: a task's call noted: %q", id)
	}
	if o := k.lateCalled(id, notDecided); o != notDecided {
		t.Errorf("CONTROL: a task's pending changed: %+v", o)
	}
}
