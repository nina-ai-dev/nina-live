package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/view"
)

// the model's note apart from the text her screens show (the user, 2026-11-30: the popup showed it)
func TestToolResultKeepsTheNoteFromTheScreens(t *testing.T) {
	r := ToolResult("done", "I turn the floor lamp on. ("+SentNote+")")
	if r["text"] != "I turn the floor lamp on." || r["note"] != SentNote || r["status"] != "done" {
		t.Fatalf("%q", r)
	}
	if r := ToolResult("done", "Playing jazz."); r["text"] != "Playing jazz." || r["note"] != nil {
		t.Fatalf("no note: %q", r)
	}
}

func TestProtocolDiagnosticStaysOutsideReasoning(t *testing.T) {
	const raw = "fixture-provider-response-body"
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	var visible string
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return 100 }}, View: &view.Port{
		Log: func(line view.Line, _, _ string) { visible = line.Text },
	}}
	k.reasoning(metishome.Reasoning{Domain: "agenda", Kind: "error", Line: "agenda error: " + raw})
	if visible == "" || strings.Contains(visible, raw) {
		t.Fatal("the voice's reasoning contained the diagnostic")
	}
	ctx := context.Background()
	if ev, ok, err := L.Latest(ctx, "reasoning", "error"); err != nil || !ok || strings.Contains(string(ev.Data), raw) {
		t.Fatal("the narration source contained the diagnostic")
	}
	if ev, ok, err := L.Latest(ctx, nlog.DiagnosticStream, "error"); err != nil || !ok || !strings.Contains(string(ev.Data), raw) {
		t.Fatal("the raw error was missing from the local diagnostics log")
	}
}

// A result that waits on the person says beside its words that nothing is done yet (case 9: "I have drafted the
// email" for a call that waited on the which-address card); one refused or failed says it did not happen (F7); a
// done one says nothing of it.
func TestAResultWaitingOnThePersonSaysNothingIsDoneYet(t *testing.T) {
	if r := ToolResult("pending", "Not done yet: which address?"); r[WaitingField] != WaitingWords || r["text"] != "Not done yet: which address?" {
		t.Fatalf("waiting: %v", r)
	}
	for _, status := range []string{"refused", "error", "failed"} { // F7: did not happen
		if r := ToolResult(status, "I have drafted the email."); r[WaitingField] != NotDoneWords {
			t.Fatalf("%s says %v", status, r[WaitingField])
		}
	}
	if r := ToolResult("done", "Drafted."); r[WaitingField] != nil {
		t.Fatalf("CONTROL: done says %v", r[WaitingField])
	}
}
