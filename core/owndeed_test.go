package core

import (
	"context"
	"testing"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// One path for every deed of hers (nina-controller, 2026-12-19; decided 2026-12-15: a task acts under her role, a
// lasting deed by the card): a plugin's deed in her own acting task (a wish's, pursuit.go) is her own idea, and is
// asked as her agency's nina, as her home's tools in that task are. A lasting one is not done on her idea: it is put
// to the person. Before, it was asked as the owner's request and weighed as theirs. CONTROLs: the same deed asked for
// the person (a task carrying their request) is weighed as theirs, as before; a mild deed of her own idea is done.
func TestAPluginDeedInHerOwnTaskIsAskedAsHers(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	heard := dialoguegate.Said{Force: "request", Quote: "Take the invented rehearsal off my calendar."}
	own := context.WithValue(context.Background(), herOwnTask{}, true)
	const plugin, tool = "google-services", "google_calendar_remove"

	if done, refusal := r.k.JudgeDeedIn(own, plugin, tool, "remove", "appointment", heard); done != nil || refusal == "" {
		t.Fatalf("a lasting deed on her own idea was admitted (asked as the owner?): %q", refusal)
	}
	if done, refusal := r.k.JudgeDeedIn(context.Background(), plugin, tool, "remove", "appointment", heard); done == nil || refusal != "" {
		t.Fatalf("CONTROL: the person's own request, heard, is weighed as theirs and admitted: %q", refusal)
	}
	if done, refusal := r.k.JudgeDeedIn(own, "tuya", "tuya_control", "begin", "function", heard); done == nil || refusal != "" {
		t.Fatalf("CONTROL: a mild deed of her own idea is done: %q", refusal)
	}
}
