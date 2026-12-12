package app

import (
	"context"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// A provider's confirmation reaches her registry with the deed of the plugin's tool behind it (its ontology.yaml, put
// on the call by tied), and the person's own request is the yes only for the deed their turn names: "trash the two
// test documents" releases a trash in the call itself, not a share the same task makes. What her registry decides at
// once is carried out in the call; a question leaves it waiting. CONTROLS: a call no deed covers is declined, never
// asked; with no registry nothing held goes; a task with no person's turn behind it asked for nothing.
func TestAProvidersConfirmationGoesToHerRegistryWithItsDeed(t *testing.T) {
	var got []core.Held
	decide := "asked"
	p := &procs{logf: t.Logf,
		confirm: func(h core.Held) string { got = append(got, h); return decide },
		turnOf: func(task string) (string, bool) {
			return "Nina, trash the two test documents", task == "t1"
		}}
	confirm := p.confirmFor("google", func() *wasmplug.Plugin { return nil })
	cf := wasmplug.Confirmation{ID: "c-1", Server: "drivemcp.googleapis.com", Tool: "trash_file", Question: "Allow nina to use trash_file?"}
	call := func(task, deed string) context.Context {
		return withDeed(tasks.WithTask(context.Background(), task), heldDeed{plugin: "google", tool: "google_doc_" + deed, deed: deed, class: "record", args: map[string]any{"id": "f1", "evidence": "x"}})
	}

	if c, now := confirm(context.Background(), cf); !now || c != wasmplug.No || len(got) != 0 {
		t.Fatalf("CONTROL: a call no deed covers: %v %v, asked %d", c, now, len(got))
	}
	decide = "released"
	if c, now := confirm(call("t1", "remove"), cf); !now || c != wasmplug.Once || !got[0].Requested || got[0].Deed != "remove" || got[0].Class != "record" {
		t.Fatalf("a trash the person asked for: %v %v %+v", c, now, got)
	}
	if !strings.Contains(got[0].What, `id "f1"`) || strings.Contains(got[0].What, "evidence") || !strings.Contains(got[0].What, "Allow nina to use trash_file?") {
		t.Errorf("what she names: %q", got[0].What)
	}
	decide = "asked"
	if c, now := confirm(call("t1", "publish"), cf); now || got[1].Requested {
		t.Fatalf("a share in the same task: %v %v requested %v: the turn named a trash", c, now, got[1].Requested)
	}
	if confirm(call("t2", "remove"), cf); got[2].Requested {
		t.Errorf("CONTROL: a task with no person's turn behind it: requested")
	}
	decide = "dropped"
	if c, now := confirm(call("t1", "remove"), cf); !now || c != wasmplug.No {
		t.Errorf("dropped: %v %v", c, now)
	}
	if _, err := got[1].Answer(core.ConfirmYes); err == nil {
		t.Errorf("an answer with no module loaded: no error")
	}
	var none *procs
	if c, now := none.confirmFor("google", nil)(call("t1", "remove"), cf); !now || c != wasmplug.No {
		t.Errorf("CONTROL: no registry: %v %v", c, now)
	}
}

// TestTheAgendaHostsAdmittedDeedAnswersTheProvider: her agenda host's call to its provider (a removal her rules let
// through) carries its deed as admitted, so Google's prompt to confirm delete_event is answered yes at once and her
// registry is not asked a second time (Pascal, 2026-12-13: the prompt was declined as uncovered, and her event stayed).
// CONTROL: the same deed not admitted (a task's, with no person's turn behind it) goes to her registry.
func TestTheAgendaHostsAdmittedDeedAnswersTheProvider(t *testing.T) {
	var asked int
	p := &procs{logf: t.Logf, confirm: func(core.Held) string { asked++; return "asked" }}
	confirm := p.confirmFor("google-services", func() *wasmplug.Plugin { return nil })
	cf := wasmplug.Confirmation{ID: "c-2", Server: "calendarmcp.googleapis.com", Tool: "delete_event"}
	a := &procAgenda{procSkill: procSkill{name: "google-services"}}
	ctx := a.admit(context.Background(), "nina_agenda_unevent", "remove", "appointment", map[string]any{"id": "primary"})
	if d, ok := deedOf(ctx); !ok || !d.admitted || d.plugin != "google-services" || d.deed != "remove" || d.class != "appointment" {
		t.Fatalf("the host's call carries: %+v %v", d, ok)
	}
	if c, now := confirm(ctx, cf); !now || c != wasmplug.Once || asked != 0 {
		t.Fatalf("an admitted removal: %v %v, her registry asked %d times", c, now, asked)
	}
	d, _ := deedOf(ctx)
	d.admitted = false
	if c, now := confirm(withDeed(context.Background(), d), cf); now || c == wasmplug.Once || asked != 1 {
		t.Fatalf("CONTROL: the same deed not admitted: %v %v, asked %d", c, now, asked)
	}
}
