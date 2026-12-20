package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// clock is a test's Sleeper: it records each wait and returns at once.
type clock struct{ waits []time.Duration }

func (c *clock) sleep(ctx context.Context, d time.Duration) error {
	c.waits = append(c.waits, d)
	return ctx.Err()
}

func (c *clock) total() (t time.Duration) {
	for _, w := range c.waits {
		t += w
	}
	return t
}

// The maintainer, 2026-12-08: a step that depends on what Google just made is tried again three times (1 s, 3 s,
// 6 s since 2026-12-20: 10 s in all), and not at all after a real refusal; ctx ending stops the waits.
func TestRetryThreeTimes(t *testing.T) {
	for _, c := range []struct {
		fails, tries int
		waited       time.Duration
	}{{0, 1, 0}, {1, 2, 1 * time.Second}, {3, 4, 10 * time.Second}, {100, 4, 10 * time.Second}} {
		var cl clock
		n := 0
		got := Retry(context.Background(), cl.sleep, nil, func() bool { n++; return n <= c.fails })
		if got != c.tries || n != c.tries || cl.total() != c.waited {
			t.Errorf("%d failures: %d tries (%d calls), waited %v; want %d, %v", c.fails, got, n, cl.waits, c.tries, c.waited)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var cl clock
	if n := Retry(ctx, cl.sleep, nil, func() bool { return true }); n != 1 {
		t.Errorf("ctx ended: %d tries", n)
	}
}

// What Google says while what was just made settles (tried again), and what it says for good (said at once).
func TestPropagatingOrRefused(t *testing.T) {
	e := func(code int, status, reason, msg string) []byte {
		return []byte(fmt.Sprintf(`{"error":{"code":%d,"status":%q,"message":%q,"details":[{"reason":%q}]}}`, code, status, msg, reason))
	}
	for name, c := range map[string]struct {
		code int
		body []byte
		want bool
	}{
		"service just enabled": {403, e(403, "PERMISSION_DENIED", "SERVICE_DISABLED", "Google Calendar API has not been used in project p before or it is disabled. If you enabled this API recently, wait a few minutes"), true},
		"quota project":        {403, e(403, "PERMISSION_DENIED", "USER_PROJECT_DENIED", "Caller does not have required permission to use project p"), true},
		"project not seen yet": {404, e(404, "NOT_FOUND", "", "Requested entity was not found."), true},
		"key just made":        {400, e(400, "INVALID_ARGUMENT", "API_KEY_INVALID", "API key not valid. Please pass a valid API key."), true},
		"per-minute rate":      {429, e(429, "RESOURCE_EXHAUSTED", "RATE_LIMIT_EXCEEDED", "Quota exceeded for requests per minute"), true},
		"Google busy":          {503, e(503, "UNAVAILABLE", "", "try later"), true},
		"scopes not granted":   {403, e(403, "PERMISSION_DENIED", "ACCESS_TOKEN_SCOPE_INSUFFICIENT", "Request had insufficient authentication scopes."), false},
		"billing":              {403, e(403, "PERMISSION_DENIED", "BILLING_DISABLED", "This API method requires billing to be enabled"), false},
		"quota spent":          {429, e(429, "RESOURCE_EXHAUSTED", "", "You have exceeded your project creation quota"), false},
		"sign-in ended":        {401, e(401, "UNAUTHENTICATED", "", "Request had invalid authentication credentials."), false},
		"bad request":          {400, e(400, "INVALID_ARGUMENT", "", "display name contains invalid characters"), false},
	} {
		if got := Propagating(c.code, c.body); got != c.want {
			t.Errorf("%s: propagating %v, want %v", name, got, c.want)
		}
	}
}

// A Gemini key just made: Google answers API_KEY_INVALID for its first calls, then it works (three calls, 1 s and
// 3 s waited); a key that never settles: four calls, 10 s, the refusal said; a key refused for good (its project's
// billing): one call. The key is never in what is said.
func TestAGeminiKeyJustMade(t *testing.T) {
	var calls, refuse int32
	permanent := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if permanent.Load() {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"code":403,"status":"PERMISSION_DENIED","message":"billing must be enabled","details":[{"reason":"BILLING_DISABLED"}]}}`)
			return
		}
		if atomic.AddInt32(&refuse, -1) >= 0 {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"API key not valid. Please pass a valid API key.","details":[{"reason":"API_KEY_INVALID"}]}}`)
			return
		}
		fmt.Fprint(w, `{"models":[]}`)
	}))
	defer srv.Close()
	var cl clock
	s := New(Paths{})
	s.E.Gemini, s.Sleep = srv.URL, cl.sleep
	const key = "AIza-just-made"
	refuse = 2
	r, later, tries := CheckGeminiSettled(context.Background(), s, key, nil)
	if !r.OK || later || tries != 3 || calls != 3 || cl.total() != 4*time.Second {
		t.Fatalf("settles: %+v, %d tries, %d calls, waited %v", r, tries, calls, cl.waits)
	}
	calls, refuse, cl.waits = 0, 100, nil
	r, later, tries = CheckGeminiSettled(context.Background(), s, key, nil)
	if r.OK || !later || tries != 4 || calls != 4 || cl.total() != 10*time.Second || !strings.Contains(r.Detail, "API_KEY_INVALID") && !strings.Contains(r.Detail, "API key not valid") {
		t.Fatalf("never settles: %+v, %d tries, %d calls, waited %v", r, tries, calls, cl.waits)
	}
	calls, cl.waits = 0, nil
	permanent.Store(true)
	r, later, tries = CheckGeminiSettled(context.Background(), s, key, nil)
	if r.OK || later || tries != 1 || calls != 1 || len(cl.waits) != 0 {
		t.Fatalf("refused for good: %+v, %d tries, waited %v", r, tries, cl.waits)
	}
	if strings.Contains(r.Detail, key) {
		t.Fatalf("the key said: %q", r.Detail)
	}
}

// Her setup's state says each part: ready, not ready yet, refused (the JSON her screens get, and the line).
func TestPartsSaid(t *testing.T) {
	r := Result{OK: true, Parts: []Part{{ID: "calendar", Title: "Calendar", OK: true, Tries: 2}, {ID: "tasks", Title: "Tasks", OK: true},
		{ID: "photos", Title: "Photos", Later: true}, {ID: "gmail", Title: "Gmail", Detail: "not allowed"}}}
	if l := PartsLine(r.Parts); l != "Calendar and Tasks are ready; Photos is not ready yet: Google is still turning it on; Gmail refused me: not allowed" {
		t.Errorf("the line: %q", l)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"parts":[{"id":"calendar","title":"Calendar","ok":true,"tries":2}`) || !strings.Contains(string(b), `"later":true`) {
		t.Errorf("the state: %s", b)
	}
}
