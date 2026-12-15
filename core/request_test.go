package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
)

// A LEVEL PAST WHAT IS READ IS THE PERSON'S OWN REQUEST (O1 / O9, rules-run-on step5-answers.md): under the member, a
// level wanted on the same side as the reading ("even warmer" when it is warm; "warmer" when it reads fair), or a
// relative word past fair ("even more" once fair is read), is carried by her voice on the device's card as they ask:
// lift says how it reads, and nothing of her rules takes it up (no pursuit, no wish). A level where nothing reads takes
// the word's side (O1): "drier" with no humidity read is the wish(humidity), the person's word saying it is high.
// CONTROL: the other side of fair from the reading is the unit's wish (finding 5), or for a relative word its
// pursuit (relative_read).
func TestALevelPastTheReadingIsTheirOwnRequest(t *testing.T) {
	wished := func(r *rig, q string) bool {
		for _, row := range rows(r, "lift") {
			if row["what"] == "wanted" && row["atoms"] != nil {
				for _, a := range row["atoms"].([]any) {
					if fmt.Sprint(a) == "wish("+q+")" {
						return true
					}
				}
			}
		}
		return false
	}
	for _, c := range []struct {
		said, q, read, level, direction string
		request                         bool
	}{
		{"even warmer, when it is warm", "temperature", "high", "high", "", true},
		{"warmer, when it reads fair", "temperature", "fair", "high", "", true},
		{"even more, once fair is read", "temperature", "fair", "", "more", true},
		{"more, when it is warm", "temperature", "high", "", "more", true},
		{"CONTROL: warm, when it is cold", "temperature", "low", "high", "", false},
		{"CONTROL: more, when it is cold", "temperature", "low", "", "more", false},
		{"drier, where nothing reads", "humidity", "", "low", "", false},
	} {
		t.Run(c.said, func(t *testing.T) {
			h := newMemberHome(t)
			r := h.open(t)
			if c.read != "" {
				r.k.lift(thePerson, "is", c.q, c.read, "here", "", "")
			}
			if got := r.k.loopLevel(c.q, "here"); got != c.read {
				t.Fatalf("read %q here, want %q", got, c.read)
			}
			st, txt := r.k.liftWith(thePerson, "wanted", c.q, c.level, "here", "", c.said, c.direction, "", "")
			_, pursued := r.k.pursuitOf("wish", c.q)
			switch {
			case c.request:
				if st != "done" || !strings.Contains(txt, "their own request") || !strings.Contains(txt, "is "+c.read+" here already") {
					t.Errorf("not answered as their own request: %s %s", st, txt)
				}
				if pursued || wished(r, c.q) {
					t.Errorf("her rules took their own request up (pursued %v, wish told %v)", pursued, wished(r, c.q))
				}
			default:
				if strings.Contains(txt, "their own request") || !wished(r, c.q) && !pursued { // relative_read: pursued at once
					t.Errorf("want the unit's wish(%s): %s", c.q, txt)
				}
			}
			if c.read == "" { // the word's side: to them it is high (drier)
				said, _ := r.k.loopStanding()
				if !slices.Contains(said, "level_is(humidity,here,high)") {
					t.Errorf("their word says nothing of how it is: %v", said)
				}
			}
		})
	}
}

// A LEVEL WANTED PAST WHAT IS READ ENDS THE QUESTION WHY, AND NAMES THE ROOM'S DEVICE (flip blocker 15, step 5 case 15:
// "It's warm in here; I'd like it even warmer"). The statement asks why it is so (a question of the person's); the
// request is their own (O1), and her rules' beyond ends the question, moot (pursuit beyond_unasked): no pursuit stands.
// Lift's answer names the device of the room where it reads so (on main it named none, and the voice asked which).
// Two types: the warmth and the damp (more when high; dryness, less when low, is pursuit trace 37: no sensor here reads
// dry). CONTROL: "cooler" when warm is the unit's
// wish, and the question why goes on.
func TestALevelWantedPastEndsItsQuestion(t *testing.T) {
	for _, c := range []struct {
		name, q, sensor, bent string
		reads                 []float64
		read                  string
		past                  bool
	}{
		{"even warmer, when it is warm", "temperature", "sensor.test_bedroom_temperature", "more", []float64{21, 22, 23, 24, 25, 26, 27, 28, 29, 30}, "high", true},
		{"damper still, when it is humid", "humidity", "sensor.test_bedroom_humidity", "more", []float64{55, 70, 80, 82}, "high", true},
		{"CONTROL: cooler, when it is warm", "temperature", "sensor.test_bedroom_temperature", "less", []float64{21, 22, 23, 24, 25, 26, 27, 28, 29, 30}, "high", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newMemberHome(t)
			r := h.open(t)
			for _, v := range c.reads {
				h.reads(t, r, c.sensor, v)
			}
			waitFor(t, "it read "+c.read+" here", func() bool { return r.k.loopLevel(c.q, "here") == c.read })
			considerSaid(t, r, "It is so in here; I'd like it "+c.bent+".", map[string]any{"what": "is", "quality": c.q, "level": c.read})
			waitFor(t, "the question why it is "+c.read, func() bool { _, ok := r.k.pursuitOf("question", c.q); return ok })
			tool, _ := r.k.ConsiderTool()
			st, txt := tool.Call(dialoguegate.WithPersonWords(context.Background(), "I'd like it "+c.bent+"."),
				map[string]any{"what": "wanted", "quality": c.q, "direction": c.bent})
			if st != "done" {
				t.Fatalf("the request: %s %s", st, txt)
			}
			if !c.past {
				if strings.Contains(txt, "their own request") {
					t.Errorf("CONTROL: answered as their own request: %s", txt)
				}
				waitFor(t, "the unit's wish taken up", func() bool {
					return slices.ContainsFunc(rows(r, "pursuit"), func(row map[string]any) bool { return row["aim"] == "wish" && row["quality"] == c.q })
				})
				if _, ok := r.k.pursuitOf("question", c.q); !ok {
					t.Errorf("CONTROL: the question why ended")
				}
				return
			}
			if !strings.Contains(txt, "their own request") || !strings.Contains(txt, "the device in the bedroom") {
				t.Errorf("not their own request on the bedroom's device: %s", txt)
			}
			waitFor(t, "the question why ended", func() bool { _, ok := r.k.pursuitOf("question", c.q); return !ok })
			if _, ok := r.k.pursuitOf("wish", c.q); ok {
				t.Errorf("her rules took their own request up as a wish")
			}
			for _, row := range rows(r, "pursuit") {
				if row["aim"] == "question" && row["how"] != nil && row["how"] != "taken up" && row["how"] != "moot" {
					t.Errorf("the question ended %v, want moot", row["how"])
				}
			}
		})
	}
}
