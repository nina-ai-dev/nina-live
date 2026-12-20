package setup

// Google settles: what her setup has just made in the person's Google account (a project, its APIs turned on, a key)
// is done when Google's operation says so, but not yet everywhere: for a while the same project answers 403 or 404,
// the API just turned on answers SERVICE_DISABLED, and the key just made answers API_KEY_INVALID (the maintainer,
// 2026-12-08: a glitch enrolling the spouse, the step after the project's creation too early). So a step that
// depends on what was just made is tried again a few times when Google's answer is one of these, and at once said
// when it is a real refusal (quota, billing, consent); then each service is checked, and what answers and what does
// not yet is said per service (Result.Parts), never one failure for all.

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Settle: the waits before each try again of a step Google has not propagated yet: three retries, 10 s of waits in all
// (the maintainer, 2026-12-20: "3 retries within 10 seconds"; a try under way is never cut by them: each wait begins
// when the try before it has answered, and only her check's own limit, 20 s, ends one).
// Google's operations are already polled to done before (a project, a batchEnable, a key): what is left is the
// propagation of the owner's permission and of the service's state to Google's front ends, seen live at 1 to 3 s
// (2026-12-05: an operation refused at +2 s answered at +3 s); Google's own words are "may take a few minutes". 2 s
// covers the common case, 3 s and 6 s the slow one; past that the person is told what is not ready yet, per
// service, and Check tries again (nothing is made twice). Before 2026-12-20 they were 2, 5 and 10 s: 17 s, more than
// her check's 15 s, so an invalid key retried after a sign-in left her services no time, each "context deadline
// exceeded" (the maintainer's tablet).
var Settle = []time.Duration{1 * time.Second, 3 * time.Second, 6 * time.Second}

// Sleeper waits d, or less when ctx ends first (its error then).
type Sleeper func(ctx context.Context, d time.Duration) error

// Sleep is the real Sleeper.
func Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Retry calls try; while it answers again (a refusal Google's propagation explains), it waits each of waits in turn
// (nil: Settle) with sleep (nil: Sleep) and calls it once more: at most len(waits) retries. It returns the tries
// made. A real refusal (again false) or ctx ending stops it.
func Retry(ctx context.Context, sleep Sleeper, waits []time.Duration, try func() (again bool)) int {
	if waits == nil {
		waits = Settle
	}
	if sleep == nil {
		sleep = Sleep
	}
	n := 1
	if !try() {
		return n
	}
	for _, w := range waits {
		if sleep(ctx, w) != nil {
			return n
		}
		n++
		if !try() {
			return n
		}
	}
	return n
}

// Part is one thing an integration gives her, as it answers now (her Google services each: Calendar, Tasks, her
// keys): her setup's screen says per part what is ready and what is not yet.
type Part struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"` // what it said, in plain words (never a secret)
	// Later: not ready yet, Google still settling what was just made (not a refusal: Check again in a minute)
	Later bool `json:"later,omitempty"`
	Tries int  `json:"tries,omitempty"` // the calls it took
}

// PartsLine: the parts said in a line ("Calendar and Tasks are ready; Photos is not ready yet: …; Gmail refused me: …").
func PartsLine(parts []Part) string {
	var ok, later, bad []string
	for _, p := range parts {
		switch {
		case p.OK:
			ok = append(ok, p.Title)
		case p.Later:
			later = append(later, p.Title)
		default:
			d := p.Title + " refused me"
			if p.Detail != "" {
				d += ": " + p.Detail
			}
			bad = append(bad, d)
		}
	}
	var out []string
	if len(ok) > 0 {
		out = append(out, andWords(ok)+" "+are(len(ok))+" ready")
	}
	if len(later) > 0 {
		out = append(out, andWords(later)+" "+are(len(later))+" not ready yet: Google is still turning "+them(len(later))+" on")
	}
	out = append(out, bad...)
	l := strings.Join(out, "; ")
	if l != "" { // a sentence's start ("my voice's key is ready")
		l = strings.ToUpper(l[:1]) + l[1:]
	}
	return l
}

func andWords(x []string) string {
	if len(x) < 2 {
		return strings.Join(x, "")
	}
	return strings.Join(x[:len(x)-1], ", ") + " and " + x[len(x)-1]
}

func are(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func them(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

// GoogleReason is a Google API error's status and ErrorInfo reason ("PERMISSION_DENIED", "SERVICE_DISABLED"), and its
// message lower-cased.
func GoogleReason(b []byte) (status, reason, message string) {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	json.Unmarshal(b, &e)
	for _, d := range e.Error.Details {
		if d.Reason != "" {
			reason = d.Reason
			break
		}
	}
	return e.Error.Status, reason, strings.ToLower(e.Error.Message)
}

// Refused: Google's answer is a real refusal that waiting does not change: the sign-in (401, scopes not granted,
// consent withdrawn), billing, a quota spent (not a per-minute rate), terms not accepted, a bad request.
func Refused(code int, b []byte) bool {
	status, reason, m := GoogleReason(b)
	switch reason {
	case "ACCESS_TOKEN_SCOPE_INSUFFICIENT", "BILLING_DISABLED", "ACCESS_TOKEN_EXPIRED", "CREDENTIALS_MISSING":
		return true
	}
	switch {
	case code == 401:
		return true
	case strings.Contains(m, "insufficient authentication scopes"), strings.Contains(m, "billing"),
		strings.Contains(m, "terms of service"), strings.Contains(m, "consent"):
		return true
	case code == 429 || status == "RESOURCE_EXHAUSTED":
		return reason != "RATE_LIMIT_EXCEEDED" && !strings.Contains(m, "per minute") && !strings.Contains(m, "rate")
	case code == 400:
		return reason != "API_KEY_INVALID" && !strings.Contains(m, "api key not valid")
	}
	return false
}

// Propagating: Google's answer is one a thing just made gives while it settles (try again a little later): 403, 404,
// a service still disabled, a quota project not usable yet, a key not known yet (400 API_KEY_INVALID: only for a key
// just made; a key pasted wrong answers the same, so a pasted key is never retried), a per-minute rate, 5xx.
func Propagating(code int, b []byte) bool {
	if Refused(code, b) {
		return false
	}
	return code == 400 || code == 403 || code == 404 || code == 429 || code >= 500
}

// CheckGeminiSettled: a Gemini key just made (her setup made it in the person's project) answers, tried again while
// Google settles it (Retry with s.Sleep; waits nil: s.Waits, else Settle; empty: one try); tries: the calls made.
// later: it still answers as a key Google has not settled yet. Never for a key pasted: a key pasted wrong answers as a
// new one does (API_KEY_INVALID), and is said at once.
func CheckGeminiSettled(ctx context.Context, s *Setup, key string, waits []time.Duration) (r Result, later bool, tries int) {
	if waits == nil {
		waits = s.Waits
	}
	tries = Retry(ctx, s.Sleep, waits, func() bool {
		var code int
		var b []byte
		r, code, b = checkGeminiCode(ctx, s, key)
		later = !r.OK && code != 0 && code != 503 && Propagating(code, b)
		return later
	})
	return r, later, tries
}

// checkGeminiCode: what Gemini's models list answered a key (its status and answer, 0: not reachable)
func checkGeminiCode(ctx context.Context, s *Setup, key string) (Result, int, []byte) {
	if key == "" {
		return Result{Detail: "the Gemini key: not set"}, 0, nil
	}
	code, b, err := s.get(ctx, s.E.Gemini+"/v1beta/models?pageSize=1", map[string]string{"x-goog-api-key": key})
	switch {
	case err != nil:
		return Result{Detail: "Gemini is not reachable: " + err.Error()}, 0, nil
	case code == 200:
		return Result{OK: true, Detail: "the new Gemini key works"}, code, b
	}
	return Result{Detail: "Gemini refused the key: " + googleError(code, b)}, code, b
}
