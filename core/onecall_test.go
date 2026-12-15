package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
)

// ONE SENTENCE, TWO CALLS (finding 6, rules-run-on step 4): "It's damp in here; I'd like it drier." Her voice calls
// consider with the statement first; its answer says the person's words also want something, so the voice (scripted
// here) calls again with the wish, and the unit takes it up (finding 5: drier with the humidity high is wish(humidity)).
// CONTROL: the statement alone ("It's damp in here.") has no such nudge; neither has a statement from her own task.
func TestOneSentenceWithAWishIsTwoCalls(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	tool, ok := r.k.ConsiderTool()
	if !ok || !strings.Contains(tool.Description, "once for each thing said") {
		t.Fatalf("consider's description says nothing of one call for each thing said")
	}
	said := func(words string) context.Context {
		return dialoguegate.WithPersonWords(context.Background(), words)
	}
	nudge := "call consider again for it, what=wanted"
	// CONTROL: a statement alone
	if _, txt := tool.Call(said("It's damp in here."), map[string]any{"what": "is", "quality": "humidity", "level": "high", "words": "damp in here"}); strings.Contains(txt, nudge) {
		t.Errorf("a statement alone was nudged: %s", txt)
	}
	// CONTROL: her own task's statement is no person's wish
	if _, txt := tool.Call(context.WithValue(said("I'd like it drier"), herOwnTask{}, true), map[string]any{"what": "is", "quality": "humidity", "level": "high"}); strings.Contains(txt, nudge) {
		t.Errorf("her own task's statement was nudged: %s", txt)
	}
	sentence := said("It's damp in here; I'd like it drier.")
	st, txt := tool.Call(sentence, map[string]any{"what": "is", "quality": "humidity", "level": "high", "words": "damp in here"})
	if st != "done" || !strings.Contains(txt, nudge) || !strings.Contains(txt, `"I'd like"`) {
		t.Fatalf("the statement's answer: %s %s", st, txt)
	}
	// the voice calls again, as told: the wish
	if st, txt := tool.Call(sentence, map[string]any{"what": "wanted", "quality": "humidity", "level": "low", "words": "drier"}); st != "done" {
		t.Fatalf("the wish: %s %s", st, txt)
	}
	var told []string
	for _, row := range rows(r, "lift") {
		if row["what"] == "wanted" && row["atoms"] != nil {
			for _, a := range row["atoms"].([]any) {
				told = append(told, fmt.Sprint(a))
			}
		}
	}
	if !slices.Contains(told, "wish(humidity)") {
		t.Errorf("the wish told %v (want wish(humidity))", told)
	}
}

// THE SIDE OF A RELATIVE WISH (rules-run-on step 5, claudia's measure): of 22 "drier" wishes on the harness her voice
// lifted 3 as humidity direction MORE, and the home answered that more humidity was beyond where it was, and refused
// the person. consider's direction names its humidity and freshness sides, as it names temperature's and noise's.
// CONTROL: the description before (temperature and noise only) fails it.
func TestConsiderNamesTheSidesOfDrierAndFresher(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	tool, ok := r.k.ConsiderTool()
	if !ok {
		t.Fatal("no consider tool")
	}
	b, _ := json.Marshal(tool.Parameters)
	// and the levels of a stale room (claudia, integration run 2026-12-15: "The air is stale in here" lifted as
	// freshness high in 2 of 19 records; "stuffy" was named, "stale" not)
	for _, side := range []string{"drier = humidity LESS", "more humid = humidity more", "fresher = freshness more",
		"stuffy or stale air is freshness LOW", "stuffy, stale, dry: low"} {
		if !strings.Contains(string(b), side) {
			t.Errorf("consider's direction does not say %q", side)
		}
	}
}
