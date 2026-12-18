package routines

import (
	"testing"
	"time"
)

// Her Agenda's "what's coming" lists today's runs of the routines that are on: each item says when it starts next by
// its time. CONTROLs: a routine turned off has none; one that starts on a change has none.
func TestARoutineThatIsOnSaysWhenItStartsNext(t *testing.T) {
	r := newRig(t, nil)
	r.now = float64(time.Date(2027, 3, 8, 9, 0, 0, 0, time.Local).Unix())
	if err := r.h.Install(Def{Name: "sleep", When: When{At: "22:00", Days: "daily", Cron: "0 22 * * *"},
		Steps: []Step{{Card: "home_scenes", Args: map[string]any{"intent": "MOOD", "mood": "sleep"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Install(Def{Name: "hall", When: When{Key: "hall.presence", To: "yes"},
		Steps: []Step{{Card: "home_lights", Args: map[string]any{"intent": "ON"}}}}); err != nil {
		t.Fatal(err)
	}
	next := map[string]time.Time{}
	for _, it := range r.h.Items() {
		next[it.Name] = it.Next
	}
	if want := time.Date(2027, 3, 8, 22, 0, 0, 0, time.Local); !next["sleep"].Equal(want) {
		t.Fatalf("sleep starts next %v, want %v", next["sleep"], want)
	}
	if !next["hall"].IsZero() {
		t.Fatalf("CONTROL: a routine on a change has a time: %v", next["hall"])
	}
	r.ask("OFF", map[string]any{"name": "sleep"})
	for _, it := range r.h.Items() {
		if it.Name == "sleep" && !it.Next.IsZero() {
			t.Fatalf("CONTROL: a routine turned off starts at %v", it.Next)
		}
	}
}
