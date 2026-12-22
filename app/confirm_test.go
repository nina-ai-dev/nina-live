package app

import (
	"context"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/tasks"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// A provider's confirmation reaches her registry with the deed of the plugin's tool behind it (its ontology.yaml, put
// on the call by tied). No words of the person's turn are its yes (step 6 slice 2: A1's deed words went; a task's
// lasting deed is never requested from its turn's force alone): her registry decides, and what it decides at once is
// carried out in the call; a question leaves it waiting. CONTROLS: a call no deed covers is declined, never asked;
// with no registry nothing held goes.
func TestAProvidersConfirmationGoesToHerRegistryWithItsDeed(t *testing.T) {
	var got []core.Held
	decide := "asked"
	p := &procs{logf: t.Logf, confirm: func(h core.Held) string { got = append(got, h); return decide }}
	confirm := p.confirmFor("google", func() *wasmplug.Plugin { return nil })
	cf := wasmplug.Confirmation{ID: "c-1", Server: "drivemcp.googleapis.com", Tool: "trash_file", Question: "Allow nina to use trash_file?"}
	call := func(task, deed string) context.Context {
		return withDeed(tasks.WithTask(context.Background(), task), heldDeed{plugin: "google", tool: "google_doc_" + deed, deed: deed, class: "record", args: map[string]any{"id": "f1", "evidence": "x"}})
	}

	if c, now := confirm(context.Background(), cf); !now || c != wasmplug.No || len(got) != 0 {
		t.Fatalf("CONTROL: a call no deed covers: %v %v, asked %d", c, now, len(got))
	}
	if c, now := confirm(call("t1", "remove"), cf); now || got[0].Deed != "remove" || got[0].Class != "record" {
		t.Fatalf("a trash a task makes: %v %v %+v, want asked", c, now, got)
	}
	if !strings.Contains(got[0].What, `id "f1"`) || strings.Contains(got[0].What, "evidence") || !strings.Contains(got[0].What, "Allow nina to use trash_file?") {
		t.Errorf("what she names: %q", got[0].What)
	}
	decide = "released"
	if c, now := confirm(call("t1", "publish"), cf); !now || c != wasmplug.Once {
		t.Fatalf("released by her registry: %v %v", c, now)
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
