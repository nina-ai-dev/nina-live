package core

import (
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// Her open question holds her voice's attention (QuestionOpen): a held deed's card open is one; CONTROLs: none open is
// none, and a card past its own lapse is none, before her lapse has closed it as after.
func TestAHeldDeedsCardIsAnOpenQuestion(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	if r.k.QuestionOpen() {
		t.Fatal("CONTROL: nothing asked, a question open")
	}
	h := Held{ID: "q-1", Demander: "provider", Plugin: "google", Tool: "google_doc_share", Deed: "publish", Class: "record",
		What: "share the document Nina archive test with one person, to read", Answer: func(string) (string, error) { return "done", nil }}
	if got := r.k.HoldForConfirmation(h); got != "asked" || !r.k.QuestionOpen() {
		t.Fatalf("a held deed asked (%s): no question open", got)
	}
	r.k.confirm.mu.Lock()
	r.k.confirm.open[0].at -= confirmOpen
	r.k.confirm.mu.Unlock()
	if r.k.QuestionOpen() {
		t.Fatal("CONTROL: past its lapse, still a question open")
	}
	r.k.confirmLapse()
	if r.k.QuestionOpen() {
		t.Fatal("CONTROL: lapsed, still a question open")
	}
}
