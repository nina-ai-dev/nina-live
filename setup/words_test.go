package setup

import (
	"strings"
	"testing"
)

// Her setup's checks said in words (the user, 2026-12-20: "a bunch of URLs which cannot reach, it's not really user
// friendly"): what happened, never an address or a Go error. CONTROL: a sentence with nothing to take out is kept.
func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		`Get "https://tasks.googleapis.com/tasks/v1/users/@me/lists?maxResults=100": context deadline exceeded`:                                                                                                "did not answer in time",
		`Post "https://gmailmcp.googleapis.com/mcp/v1": dial tcp: lookup gmailmcp.googleapis.com: no such host`:                                                                                                "could not be reached: is the network up?",
		"YouTube refused the key: 400 INVALID_ARGUMENT: API key not valid. Please pass a valid API key.":                                                                                                       "Google does not know this key: it was deleted, or it is from an older project",
		`Get "https://www.googleapis.com/calendar/v3/calendars/primary/events?maxResults=1&orderBy=startT…`:                                                                                                    "failed",
		"403 PERMISSION_DENIED: Gmail API has not been used in project 123 before. Enable it by visiting https://console.developers.google.com/apis/api/gmail.googleapis.com/overview?project=123 then retry.": "Gmail API has not been used in project 123 before. Enable it by visiting then retry.",
		"Photos refused me: the album is not shared": "Photos refused me: the album is not shared", // CONTROL: kept
		"": "",
	} {
		got := Words(in)
		if got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
		if strings.Contains(got, "http") || strings.Contains(got, "googleapis") {
			t.Errorf("an address left in %q", got)
		}
	}
}
