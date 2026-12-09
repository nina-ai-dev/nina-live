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
	if _, refusal := r.k.JudgeDeed("tuya", "tuya_pry", "open", "function"); !strings.Contains(refusal, "Not done") {
		t.Fatalf("CONTROL: open a function was let through (%q)", refusal)
	}
}
