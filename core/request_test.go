package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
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
			st, txt := r.k.liftWith(thePerson, "wanted", c.q, c.level, "here", "", c.said, c.direction, "", "", "")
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
