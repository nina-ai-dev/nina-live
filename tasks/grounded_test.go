package tasks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
)

// faketravel's departures, as the release check's P5 travel read them (2026-12-18)
const departures = `done: {"departures":[{"means":"train","line":"RE 5","direction":"Neustadt","carrier":"Invented Rail","planned":"2026-12-18T14:31:00Z","expected":"2026-12-18T14:31:00Z","platform":"2","delay_minutes":0,"cancelled":false}],"stop":"Altstadt Hbf","times":"UTC"}`

func TestGroundedNamesAndTimesComeFromTheEvidence(t *testing.T) {
	hers := time.FixedZone("hers", 2*3600)
	g := newGrounding([]string{"When is the next train from here to the city?", "HOME now: Fri 18 Dec 2026 16:18", departures}, hers)
	cases := []struct {
		answer string
		miss   []string
	}{
		{"Here’s the next train from Bucharest Centru: the 16:31 RE 5 bound for Neustadt.", []string{"Bucharest", "Centru"}}, // as recorded, a station not in the result
		{"The next train leaves at 2:31 p.m. local time.", []string{"14:31"}},                                                // the UTC digits said as hers
		{"The next train leaves Altstadt Hbf at 4:31 p.m. on the RE 5 to Neustadt, platform 2.", nil},                        // CONTROL: all in the result
		{"It leaves at 14:31 UTC from Altstadt Hbf.", nil},                                                                   // CONTROL: said as UTC, it is right
		{"It leaves at 16:31. I’ll tell you if it is late; the AC and API are not involved.", nil},                           // CONTROL: I, abbreviations
		{"On Friday, December 18, it leaves at 16:31.", nil},                                                                 // CONTROL: dates are not names
	}
	for _, c := range cases {
		got := g.missing(c.answer)
		if strings.Join(got, ",") != strings.Join(c.miss, ",") {
			t.Errorf("%q: missing %v, want %v", c.answer, got, c.miss)
		}
	}
	// ranges share their half of the day; a bare hour with it is a clock
	if got := clockTimes("from 1:00 – 1:15 PM, or 8pm to 9 p.m."); len(got) != 4 || got[0].at != "13:00" || got[1].at != "13:15" || got[2].at != "20:00" || got[3].at != "21:00" {
		t.Errorf("clock times: %+v", got)
	}
}

func TestGroundedAHeldAnswerIsSaidFromTheResult(t *testing.T) {
	hers := time.FixedZone("hers", 2*3600)
	// where they are from (its stop) before its items; its times' zone not said (they are said as hers); labels in words
	if got := plainLine(departures, hers); got != "stop Altstadt Hbf: carrier Invented Rail, delay minutes 0, direction Neustadt, expected 16:31, line RE 5, means train, planned 16:31, platform 2" {
		t.Errorf("plain line: %q", got)
	}
	// a result's own words, where it has them, in place of its fields
	if got := plainLine(`done: {"items":[{"summary":"Walk with Mara at 14:00","id":"e1"}],"calendar":"family"}`, hers); got != "calendar family: Walk with Mara at 14:00" {
		t.Errorf("its own words: %q", got)
	}
	if got := plainLine("done: added: Talk with Joana, 2024-10-15 13:00", hers); got != "added: Talk with Joana, 2024-10-15 13:00" {
		t.Errorf("a result in words: its own first line, got %q", got)
	}
	if got := plainLine("failed: no such stop", hers); got != "" {
		t.Errorf("CONTROL: a failed result is not said as done: %q", got)
	}
	// held, each tool that did something is said by its last result (a calendar entry and a draft: both, not the last),
	// with no tool's name: the line is the person's
	tr := func(n, r string) agentMessage {
		return ai.ToolResultMessage{ToolName: n, Content: ai.ContentList{ai.TextContent{Text: r}}}
	}
	said, miss := ground("Your walk with Mara is at 2:00 PM and the note to Oskarine is drafted.", "", []agentMessage{
		user("Add a walk with Mara at 2 PM and draft a note to her."),
		tr("calendar_add", "done: added: Walk with Mara, 2024-10-13 14:00"), tr("mail", "failed: no address"),
		tr("mail", "done: drafted (not sent)")}, hers, 0, -1)
	if strings.Join(miss, ",") != "Oskarine" || said != "added: Walk with Mara, 2024-10-13 14:00\ndrafted (not sent)" {
		t.Errorf("held: missing %v, said %q", miss, said)
	}
}

// Her task end to end: the model reports the departures with a station the result does not have; she says the
// result's own line instead. CONTROL: the model's answer from the result is said as it is.
func TestGroundedHerTaskHoldsAnUngroundedAnswer(t *testing.T) {
	local := time.Date(2026, 12, 18, 14, 31, 0, 0, time.UTC).In(time.Local).Format("15:04")
	for _, c := range []struct{ answer, want string }{
		{"Here’s the next train from Bucharest Centru: the " + local + " RE 5 bound for Neustadt.", "stop Altstadt Hbf: carrier Invented Rail"},
		{"The next train leaves Altstadt Hbf at " + local + " on the RE 5 to Neustadt.", "The next train leaves Altstadt Hbf at " + local}, // CONTROL
	} {
		key := filepath.Join(t.TempDir(), "key")
		os.WriteFile(key, []byte("faux"), 0o600)
		p := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: "faux-grounded"})
		p.SetResponses([]providers.FauxResponseStep{
			providers.FauxStatic(providers.FauxAssistantMessage(ai.ContentList{providers.FauxToolCall("travel_departures", map[string]any{})}, ai.StopToolUse)),
			say(c.answer),
		})
		tool := Tool{Name: "travel_departures", Description: "departures", Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
			Call: func(context.Context, map[string]any) (string, string) {
				s, b, _ := strings.Cut(departures, ": ")
				return s, b
			}}
		r, err := New(Config{ModelValue: p.GetModel(), KeyFile: key, System: "test", MaxTurns: 4, Timeout: 20 * time.Second, Tools: []Tool{tool}})
		if err != nil {
			t.Fatal(err)
		}
		task := r.Delegate("When is the next train?", "quiet")
		<-task.Done
		p.Unregister()
		if task.Err != nil || !strings.HasPrefix(task.Result, c.want) {
			t.Errorf("model said %q: she says %q (err %v), want it to begin %q", c.answer, task.Result, task.Err, c.want)
		}
	}
}
