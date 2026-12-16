package core

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// X2's one migration (s-30d5fdc4): a store whose three told relations are under their old keys keeps each statement
// across the upgrade, under its term, with its value; the old keys are gone; CONTROL: a second open rewrites nothing.
func TestOldToldKeysMoveToTheirTermsOnceWhenTheWorldOpens(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	old := map[string][2]string{ // old key → its term, its value
		"receipt_begin_heating":            {"receipt(begin,heating)", "1000"},
		"supposed_air_conditioner_noise":   {"supposed(air_conditioner,noise)", "high"}, // a class's name holds "_"
		"again_alert_presence_low_cooking": {"again_alert(cooking,presence,low)", "1001"},
		"budget_wish_noise":                {"budget(wish,noise)", "5"}, // a pursuit's keys (the last of X2's kind)
		"asker_question_noise":             {"asker(question,noise)", "person"},
		"serves_noise":                     {"serves(noise)", "freshness"},
	}
	for rel, x := range old {
		r.k.loopTellAs(herModel, rel, x[1], 3600)
		if r.k.placeSaid(rel) != x[1] {
			t.Fatalf("the old store: %s not told", rel)
		}
	}
	stopped(r)
	again := h.open(t)
	moved := migrations(t, again)
	if len(moved) != 1 || len(moved[0]) != len(old) {
		t.Fatalf("migrations logged: %v", moved)
	}
	for rel, x := range old {
		if !slices.Contains(moved[0], rel+" -> "+x[0]) {
			t.Errorf("%s not moved to %s: %v", rel, x[0], moved[0])
		}
		if again.k.placeSaid(rel) != "" {
			t.Errorf("the old key %s still told", rel)
		}
	}
	if got := again.k.placeSaid("supposed(air_conditioner,noise)"); got != "high" { // no beat of hers takes it back
		t.Errorf("supposed(air_conditioner,noise) is %q after the upgrade", got)
	}
	if a, ok := supposedAtom("supposed(air_conditioner,noise)", "high"); !ok || a != "supposed(air_conditioner,noise,high)" {
		t.Errorf("her rules read %q %v", a, ok)
	}
	stopped(again)
	third := h.open(t)
	if n := third.k.migrateToldKeys(); n != 0 || len(migrations(t, third)) != 1 {
		t.Errorf("CONTROL: a second open rewrote %d; migrations logged %d", n, len(migrations(t, third)))
	}
	if got := third.k.placeSaid("supposed(air_conditioner,noise)"); got != "high" {
		t.Errorf("a second open lost it: %q", got)
	}
}

// oldToldKey reads each old key as its reader read it; any other relation is none of them.
func TestOldToldKeysAreReadAsTheirReadersReadThem(t *testing.T) {
	for old, want := range map[string]string{
		"receipt_begin_air_conditioner":       "receipt(begin,air_conditioner)",
		"supposed_unnamed_a_noise":            "supposed(unnamed_a,noise)",
		"again_alert_freshness_low_unnamed_b": "again_alert(unnamed_b,freshness,low)",
		"receipt(begin,heating)":              "",
		"level_temperature_here":              "",
		"receipt_":                            "",
		"supposed_noise":                      "",
		"again_alert_freshness_low":           "",
		"pursuit_wish_freshness":              "pursuit(wish,freshness)",
		"patience_question_noise":             "patience(question,noise)",
		"awaits_wish_temperature":             "awaits(wish,temperature)",
		"asker_wish_light":                    "asker(wish,light)",
		"serves_noise":                        "serves(noise)",
		"budget_wish":                         "",
		"serves_":                             "",
		"pursuit(wish,freshness)":             "",
	} {
		if got := oldToldKey(old); got != want {
			t.Errorf("%s: %q, not %q", old, got, want)
		}
	}
}

func migrations(t *testing.T, r *rig) [][]string {
	t.Helper()
	var out [][]string
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Stream == "sys" && e.Kind == "told_keys_migrated" {
			var d struct{ Moved []string }
			json.Unmarshal(e.Data, &d)
			out = append(out, d.Moved)
		}
		return nil
	})
	return out
}
