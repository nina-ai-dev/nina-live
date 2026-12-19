package core

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// keyedVoice: a voice whose notes have keys (fsttm-live Dialogue.NoteKey, Withdraw).
type keyedVoice struct {
	voice
	mu        sync.Mutex
	keyed     map[string]string
	withdrawn []string
}

func (v *keyedVoice) NoteKey(key, level, text string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.keyed[key] = level + ": " + text
	return nil
}

func (v *keyedVoice) Withdraw(key string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.withdrawn = append(v.withdrawn, key)
	delete(v.keyed, key)
}

// An answered question leaves her voice (claudia's addendum 2: a held FORGET's note reached her voice after the hold
// was answered, and she called FORGET on the note alone; a note the person spoke over is queued again). Her hold's
// question goes to her voice under its key; the person's answer, on the card or in words, or its lapse, withdraws it.
// CONTROL: an open question is not withdrawn.
func TestAnAnsweredQuestionLeavesHerVoice(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	v := &keyedVoice{keyed: map[string]string{}}
	r.k.SetVoice(v)
	const plugin, tool, deed, class = "google-services", "google_calendar_remove", "remove", "appointment"
	if done, refusal := r.k.JudgeDeedAs(plugin, tool, deed, class, dialoguegate.Said{Force: "request", Quote: "none"}); done != nil || refusal == "" {
		t.Fatalf("not doubted: %q", refusal)
	}
	carry := func() metishome.Outcome {
		return metishome.Outcome{Status: "done", Text: "Removed the invented rehearsal."}
	}
	// HoldDoubted speaks its question in her tool's answer when words were heard; here none were: her note asks it
	if _, asked := r.k.HoldDoubted(context.Background(), plugin, tool, deed, class, map[string]any{"summary": "invented rehearsal"}, carry); !asked {
		t.Fatal("not held")
	}
	cards := r.k.ConfirmCards()
	if len(cards) != 1 {
		t.Fatalf("cards %v", cards)
	}
	key := askKey(cards[0].Generation) // the hold's own id (its card is ConfirmCard + it)
	v.mu.Lock()
	note, open := v.keyed[key]
	none := len(v.withdrawn) == 0
	v.mu.Unlock()
	if !open || !strings.Contains(note, "ask the person now") || !none {
		t.Fatalf("its question under its key, not withdrawn while open (CONTROL): %q, withdrawn %v", note, v.withdrawn)
	}
	if err := r.k.ConfirmTap(cards[0].ID, ConfirmNo); err != nil {
		t.Fatal(err)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, still := v.keyed[key]; still || !slices.Contains(v.withdrawn, key) {
		t.Fatalf("answered, its question still with her voice: withdrawn %v", v.withdrawn)
	}
}
