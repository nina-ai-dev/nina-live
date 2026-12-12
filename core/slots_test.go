package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// The rules name fixed slots, one image for every home (the user, 2026-11-29: discover the apartment): the map binds
// the slots, and the host gives the rules the topology and the cards their words. A device named without its room,
// in a home with more than one, is refused with the rooms that have one, said from the map.
func TestADeviceWithoutItsRoomIsAskedWhichRoomFromTheMap(t *testing.T) {
	r := newRig(t, tasks.All)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, c := range []struct {
		tool, device, rooms string
	}{
		// (the lights' row went with the lights card: her member devices takes a kind with no room as the home's of
		// that kind, and a device by its name; HOME-MODEL.md §10 step 7)
		{"home_air", "ventilation", "the bedroom and the living room"},
	} {
		o := r.k.Call(ctx, c.tool, map[string]any{"intent": "OFF", "device": c.device})
		if o.Status != "refused" || !strings.Contains(o.Text, "there is one in "+c.rooms+". Which room?") {
			t.Errorf("%s %q: %s %q", c.tool, c.device, o.Status, o.Text)
		}
	}
	// a device the map names is the map's slot (its words from the map, not the card's)
	if o := r.k.Call(ctx, "home_air", map[string]any{"intent": "OFF", "device": "lab vent"}); strings.Contains(o.Text, "no such") {
		t.Errorf("the map's words: %s %q", o.Status, o.Text)
	}
}
