package core

import (
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin's tool as a deed, asked of her real rules: a mild deed the ontology knows (begin a function) is admitted
// and its outcome taken; CONTROL: a deed that makes no sense on the class (open a function) is refused, with words
// for the task.
func TestAToolsDeedIsAskedOfHerRules(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	done, refusal := r.k.JudgeDeed("tuya", "tuya_control", "begin", "function")
	if refusal != "" || done == nil {
		t.Fatalf("begin function: refused %q", refusal)
	}
	done(true)
	if done, refusal := r.k.JudgeDeed("tuya", "tuya_control", "begin", "function"); refusal != "" { // asked again: the same offer
		t.Fatalf("a second time: %q", refusal)
	} else {
		done(false)
	}
	// the same deed in a task a question started is only mentioned: left, not carried out (2026-12-11)
	if done, refusal := r.k.JudgeDeedAs("tuya", "tuya_control", "begin", "function", "question"); refusal == "" || done != nil {
		t.Fatalf("a question's task began a function: refused %q", refusal)
	}
	if _, refusal := r.k.JudgeDeed("tuya", "tuya_pry", "open", "function"); !strings.Contains(refusal, "Not done") {
		t.Fatalf("CONTROL: open a function was let through (%q)", refusal)
	}
}
