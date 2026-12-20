package setup

import (
	"regexp"
	"strings"
)

// Words: what a check's far end answered, in the person's words, never an address or a Go error (the user,
// 2026-12-20: "when Google configuration shows a bunch of URLs which cannot reach, it's not really user friendly.
// Parse it and basically say which key didn't work"). The caller names what was checked (a key, a service); this
// says what happened to it: unknown to Google, not answering in time, not reachable, or Google's own sentence with
// its status code and addresses taken out.
func Words(detail string) string {
	l := strings.ToLower(detail)
	has := func(xs ...string) bool {
		for _, x := range xs {
			if strings.Contains(l, x) {
				return true
			}
		}
		return false
	}
	switch {
	case detail == "":
		return ""
	case has("api key not valid", "api_key_invalid"):
		return "Google does not know this key: it was deleted, or it is from an older project"
	case has("api key expired", "api_key_expired"):
		return "this key has expired"
	case has("context deadline exceeded", "client.timeout", "i/o timeout", "tls handshake timeout"):
		return "did not answer in time"
	case has("no such host", "network is unreachable", "connection refused", "connection reset", "no route to host"):
		return "could not be reached: is the network up?"
	case has("context canceled"):
		return "not checked: the check was stopped"
	}
	d := callRE.ReplaceAllString(detail, "")
	d = urlRE.ReplaceAllString(d, "")
	d = statusRE.ReplaceAllString(d, "")
	d = strings.Join(strings.Fields(d), " ")
	d = strings.TrimRight(strings.TrimSpace(d), " :;,")
	if d == "" {
		return "failed"
	}
	return d
}

var (
	callRE   = regexp.MustCompile(`(?i)\b(Get|Post|Put|Patch|Delete|Head) "([^"]*":\s*|[^"]*$)`) // Go's url.Error: the call and its address (cut short: to the end)
	urlRE    = regexp.MustCompile(`\(?https?://[^\s)"]+\)?`)                                     // an address anywhere else (Google's "visit …")
	statusRE = regexp.MustCompile(`\b[1-5]\d\d [A-Z][A-Z_]+:\s*`)                                // googleError's "403 PERMISSION_DENIED: "
)
