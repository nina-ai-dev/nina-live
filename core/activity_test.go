package core

import (
	"context"
	"strings"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/persona"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// heldMood: a light that holds the home in a mood.
type heldMood struct{ m string }

func (heldMood) MoodKind() string             { return "colour" }
func (heldMood) SetMoods(map[string][]string) {}
func (heldMood) HerMood(string)               {}
func (h heldMood) MoodNow() string            { return h.m }

// What the home is doing, for her temperament: one of its moods that the temperament's own table has a row for (sleep
// and wake, as her catalog ships it). CONTROLS: a mood with no row (calm) is no activity, nor none; a mood given a row
// is one, with no word of it in her code.
func TestAMoodOfTheHomeIsAnActivityWhereHerTemperamentHasItsRow(t *testing.T) {
	c, err := persona.Load("../catalog/persona.yaml")
	if err != nil {
		t.Fatal(err)
	}
	k := &Core{mood: &persona.Selector{C: c}}
	for m, want := range map[string]string{"sleep": "sleep", "wake": "wake", "calm": "", "cozy": "", "": ""} {
		k.moody = []Moody{heldMood{m}}
		if got := k.activity(); got != want {
			t.Errorf("the home in its %q mood: activity %q, want %q", m, got, want)
		}
	}
	c.Activity["calm"] = "cozy"
	if k.moody = []Moody{heldMood{"calm"}}; k.activity() != "calm" {
		t.Error("a mood given a row in her temperament is no activity")
	}
}

// The ventilation's card tells her models it can be read (a person's "is it running?" went to the heavier task, or was
// answered from nowhere), and a reading is neither sent to a device nor a habit to repeat.
func TestTheVentilationIsReadByItsCard(t *testing.T) {
	r := newRig(t, tasks.All)
	found := false
	for _, h := range r.k.HomeTools() {
		if h.Name != "home_air" {
			continue
		}
		found = true
		if !strings.Contains(h.Description, "running") || !strings.Contains(h.Description, "speed mode") || !strings.Contains(h.Description, "QUERY") {
			t.Errorf("its card does not say it can be read: %s", h.Description)
		}
	}
	if !found {
		t.Fatal("no ventilation card")
	}
	calls := func() (n int) {
		_ = r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error { n++; return nil }, "call")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	o := r.k.Call(ctx, "home_air", map[string]any{"intent": "QUERY", "device": "bedroom ventilation"})
	if o.Status == "error" || strings.Contains(o.Text, SentNote) || calls() != 0 {
		t.Errorf("a reading: %s %q, %d habits", o.Status, o.Text, calls())
	}
}
