package core

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
)

// unreadHome: a member home whose map is changed first (the lights, the radars), and the person's wish for light, said
// in their words, with nothing that reads the light (rules-run-on step5-answers.md, O2).
func unreadHome(t *testing.T, change func(m map[string]any)) (*memberHome, *rig) {
	t.Helper()
	h := newMemberHome(t)
	if change != nil {
		b, _ := os.ReadFile(h.mapAt)
		var m map[string]any
		json.Unmarshal(b, &m)
		change(m)
		b, _ = json.Marshal(m)
		os.WriteFile(h.mapAt, b, 0o600)
	}
	return h, h.open(t)
}

func wishLight(t *testing.T, r *rig, said string) {
	t.Helper()
	tool, _ := r.k.ConsiderTool()
	if st, txt := tool.Call(dialoguegate.WithPersonWords(context.Background(), said),
		map[string]any{"what": "wanted", "quality": "light", "direction": "more", "words": "brighter"}); st != "done" {
		t.Fatalf("the wish: %s %s", st, txt)
	}
}

// lightCalls: the lights her home's devices were told to switch, within a while.
func lightCalls(h *memberHome) []string {
	var out []string
	for deadline := time.After(3 * time.Second); ; {
		select {
		case c := <-h.calls.calls:
			if strings.HasPrefix(c, "light ") {
				out = append(out, c)
			}
		case <-deadline:
			return out
		}
	}
}

// A WISH FOR A QUALITY NOTHING READS TAKES ITS ROOM FROM THE PERSON (O2, 1): the room they named; else the one room
// where somebody is; else the one room with a device of the deed's class. CONTROL: none of these (two rooms with a
// light, nobody seen, no room named): no room is guessed, and no light is switched.
func TestAWishNothingReadsTakesItsRoom(t *testing.T) {
	for _, c := range []struct {
		name, said string
		change     func(m map[string]any)
		present    string // a radar's entity that sees somebody
		want       []string
	}{
		{"the room named", "make the bedroom brighter", nil, "", []string{"light l2 on"}},
		{"where somebody is", "make it brighter", func(m map[string]any) {
			m["radar"].(map[string]any)["r2"] = "binary_sensor.test_living_motion"
		}, "binary_sensor.test_living_motion", []string{"light l1 on"}},
		{"the one room with a light", "make it brighter", func(m map[string]any) {
			delete(m["lights"].(map[string]any), "l2")
		}, "", []string{"light l1 on"}},
		{"CONTROL: nothing says which room", "make it brighter", nil, "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, r := unreadHome(t, c.change)
			if c.present != "" {
				h.clock.pass(1)
				for _, ev := range []semhome.Event{{At: h.clock.now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: c.present, State: "on"}},
					{At: h.clock.now() + 1, Kind: "settle"}} {
					r.k.World.Apply(ev)
				}
				waitFor(t, "somebody seen in the living room", func() bool {
					return slices.Equal(r.k.levelRooms("presence", "here", "high"), []string{"r2"})
				})
			}
			wishLight(t, r, c.said)
			if got := lightCalls(h); !slices.Equal(got, c.want) {
				t.Errorf("lights switched %v, want %v", got, c.want)
			}
		})
	}
}

// A DEED FOR A QUALITY NOTHING READS, ITS TIME OVER, ASKS THE PERSON WHETHER IT IS RIGHT NOW (O2, 2; on the member what
// TestAWishsActingTasksEndReachesThePerson keeps on the old path): her rules are told a round that asked (it awaits
// them), and no round of no effect is counted from their word for how it was. Their yes ("that is enough") ends it;
// their no, said as how it is, is a round. CONTROLS: a wish whose quality is read is not asked (its reading answers);
// a wish over before the deed's time was is not asked.
func TestADeedForAQualityNothingReadsAsksWhetherItIsRight(t *testing.T) {
	asked := func(r *rig) int {
		n := 0
		for _, row := range rows(r, "said") {
			if row["kind"] == "asked right" {
				n++
			}
		}
		return n
	}
	open := func(t *testing.T) (*memberHome, *rig) {
		h, r := unreadHome(t, nil)
		wishLight(t, r, "make the bedroom brighter")
		if got := lightCalls(h); !slices.Equal(got, []string{"light l2 on"}) {
			t.Fatalf("lights switched %v", got)
		}
		if asked(r) != 0 {
			t.Fatal("asked before the deed had its time")
		}
		h.clock.pass(3) // lighting shows within a moment
		r.k.memberBeat()
		waitFor(t, "the person asked whether it is right", func() bool { return asked(r) == 1 })
		if p, ok := r.k.pursuitOf("wish", "light"); !ok || !p.awaits {
			t.Fatalf("the wish awaits their word: %+v (stands %v)", p, ok)
		}
		if n := len(toldHer(r, "closed(begin,lighting,light,no_effect)")); n != 0 {
			t.Fatalf("a round of no effect counted from their word for how it was")
		}
		return h, r
	}
	t.Run("their yes", func(t *testing.T) {
		_, r := open(t)
		r.k.liftWith(thePerson, "wanted", "light", "", "here", "", "that is enough", "enough", "", "")
		if _, ok := r.k.pursuitOf("wish", "light"); ok {
			t.Errorf("their yes did not end the wish")
		}
	})
	t.Run("their no", func(t *testing.T) {
		_, r := open(t)
		r.k.lift(thePerson, "is", "light", "low", "here", "", "still too dark")
		waitFor(t, "a round of no effect", func() bool {
			for _, row := range rows(r, "lift") { // their word is a question of its own: its conclusions are the lift's
				if c, ok := row["concluded"].([]any); ok && slices.ContainsFunc(c, func(a any) bool { return a == "closed(begin,lighting,light,no_effect)" }) {
					return true
				}
			}
			return len(concludedHer(r, "closed(begin,lighting,light,no_effect)")) > 0
		})
	})
	t.Run("CONTROL: a quality that is read", func(t *testing.T) {
		h := newMemberHome(t)
		r := h.open(t)
		h.cold(t, r)
		r.k.lift(thePerson, "wanted", "temperature", "fair", "here", "", "")
		h.heaterOn(t)
		h.clock.pass(61) // heating shows within an hour
		r.k.memberBeat()
		waitFor(t, "done(begin,heating)", func() bool { return len(toldHer(r, "done(begin,heating)")) == 1 })
		if asked(r) != 0 {
			t.Errorf("a wish whose quality is read was asked about")
		}
	})
	t.Run("CONTROL: a wish over before the deed's time", func(t *testing.T) {
		h, r := unreadHome(t, nil)
		wishLight(t, r, "make the bedroom brighter")
		lightCalls(h)
		r.k.liftWith(thePerson, "wanted", "light", "", "here", "", "that is enough", "enough", "", "")
		h.clock.pass(3)
		r.k.memberBeat()
		time.Sleep(time.Second)
		if asked(r) != 0 {
			t.Errorf("a wish that was over was asked about")
		}
	})
}
