package core

import (
	"fmt"
	"slices"
	"testing"
)

// A WISH FOR COMFORT IS THE UNIT'S (finding 5, rules-run-on step 4): a level wanted on the other side of fair from what
// is read here is the wish for fair, wish(Q), whatever the voice lifted it as (claudia's wordings, step4-report.md). A
// direction against it is the voice's error, ignored. CONTROL: a level on the same side ("even warmer" when it is
// warm) is no wish of the unit's: it stays the fallback.
func TestAWishOnTheOtherSideOfFairIsTheUnits(t *testing.T) {
	for _, c := range []struct {
		said, q, read, level, direction string
		wish                            bool
	}{
		{"I'd like it fresh", "freshness", "low", "high", "", true},
		{"drier", "humidity", "high", "low", "", true},
		{"drier (direction more)", "humidity", "high", "low", "more", true},
		{"warm, when it is cold", "temperature", "low", "high", "", true},
		{"more humid, when it is dry", "humidity", "low", "high", "", true},
		{"CONTROL: even warmer, when it is warm", "temperature", "high", "high", "", false},
	} {
		t.Run(c.said, func(t *testing.T) {
			h := newMemberHome(t)
			r := h.open(t)
			r.k.lift(thePerson, "is", c.q, c.read, "here", "", "")
			r.k.liftWith(thePerson, "wanted", c.q, c.level, "here", "", c.said, c.direction, "", "", "")
			var told []string
			for _, row := range rows(r, "lift") {
				if row["what"] == "wanted" && row["atoms"] != nil {
					for _, a := range row["atoms"].([]any) {
						told = append(told, fmt.Sprint(a))
					}
				}
			}
			if got := slices.Contains(told, "wish("+c.q+")"); got != c.wish {
				t.Errorf("wish(%s) told: %v (want %v); told %v", c.q, got, c.wish, told)
			}
			if c.direction != "" {
				ignored := false
				for _, row := range rows(r, "lift") {
					ignored = ignored || row["ignored"] != nil && row["direction"] == c.direction
				}
				if !ignored {
					t.Errorf("the direction %s against the level was not logged as ignored", c.direction)
				}
			}
		})
	}
}
