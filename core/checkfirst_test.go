package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/agenda"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// checkedCal: herCal whose backend can say, doing nothing, what a removal would do (agenda.EventChecker).
type checkedCal struct {
	herCal
	checked int
}

func (c *checkedCal) CheckHerEvent(_ context.Context, _, words, _, _, _ string) (agenda.Removal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.checked++
	if c.answer == string(agenda.LeftTheirs) {
		return agenda.Removal{Left: agenda.LeftTheirs, Event: words}, nil
	}
	return agenda.Removal{Event: words}, nil
}

// A question for the person's yes is never asked of what would be refused anyway (nina-controller 2026-12-19,
// claudia's S5e: on the office's premises the person's own event was held for consent, then its calendar left it).
// Her rules doubt a removal (here: no words of the person's heard for it); her agenda's backend says, doing nothing,
// the event is the person's own: refused at once, in the write's own words, with no card and nothing removed.
// CONTROLs: her own event is still held for the yes; a backend that cannot say is held as before.
func TestARemovalHerCalendarWouldRefuseIsRefusedBeforeAnyQuestion(t *testing.T) {
	ask := func(t *testing.T, b agenda.Backend) (string, string, int) {
		t.Helper()
		rigAgenda = &agenda.Host{Entities: testHandles, Backend: b}
		defer func() { rigAgenda = nil }()
		r := newRig(t, tasks.All)
		if r.k.gate == nil {
			t.Skip("no ontology")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		o := r.k.Call(ctx, "home_agenda", map[string]any{"intent": "REMOVE", "summary": "Invented review", "calendar": "nina",
			"force": "request", "quote": "none"})
		time.Sleep(300 * time.Millisecond) // a hold's card opens off the service's lock (askRules)
		return o.Status, o.Text, len(r.k.ConfirmCards())
	}

	theirs := &checkedCal{herCal: herCal{answer: string(agenda.LeftTheirs)}}
	st, text, cards := ask(t, theirs)
	if st != "refused" || !strings.Contains(text, "is yours, not one I put there") || cards != 0 || theirs.checked != 1 || len(theirs.removed) != 0 {
		t.Fatalf("the person's own: %s %q, %d cards, checked %d, removed %v", st, text, cards, theirs.checked, theirs.removed)
	}
	hers := &checkedCal{}
	if st, text, cards := ask(t, hers); st != "doubted" || cards != 1 || len(hers.removed) != 0 {
		t.Fatalf("CONTROL: her own is held for the yes: %s %q, %d cards", st, text, cards)
	}
	if st, text, cards := ask(t, &herCal{answer: string(agenda.LeftTheirs)}); st != "doubted" || cards != 1 {
		t.Fatalf("CONTROL: a backend that cannot say is held as before: %s %q, %d cards", st, text, cards)
	}
}
