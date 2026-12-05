package playauth

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// fakeApp answers the app's actions as PlayAuth.java does: authorize answers "started", then Deliver later.
type fakeApp struct {
	available bool
	answer    func(args map[string]any) string // the later answer to an authorization
	calls     []string
	cleared   []string
}

func (f *fakeApp) act(kind string, args map[string]any) (map[string]any, error) {
	f.calls = append(f.calls, kind)
	switch kind {
	case "google.available":
		return map[string]any{"status": "done", "available": f.available}, nil
	case "google.clear":
		f.cleared = append(f.cleared, args["token"].(string))
		return map[string]any{"status": "done"}, nil
	case "google.authorize":
		if !f.available {
			out := map[string]any{"status": "error", "code": "unavailable", "error": "no Google Play services in this build"}
			return out, fmt.Errorf("google.authorize: %s", out["error"])
		}
		id, r := args["id"].(string), f.answer(args)
		go func() { time.Sleep(5 * time.Millisecond); Deliver(id, r) }()
		return map[string]any{"status": "started"}, nil
	}
	return nil, fmt.Errorf("no such action: %s", kind)
}

func TestNoPlayServices(t *testing.T) {
	f := &fakeApp{}
	Act = f.act
	if Available() {
		t.Fatal("available without Play services")
	}
	_, err := Authorize(context.Background(), []string{"https://www.googleapis.com/auth/cloud-platform"}, Options{Interactive: true})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err %v, want unavailable (the browser sign-in then)", err)
	}
}

func TestAuthorizeAndSilentRenewal(t *testing.T) {
	n := 0
	f := &fakeApp{available: true, answer: func(args map[string]any) string {
		n++
		if n > 1 && args["interactive"] == true {
			t.Error("the renewal was interactive")
		}
		if n > 1 && args["account"] != "ana@example.com" {
			t.Errorf("the renewal's account %v", args["account"])
		}
		return fmt.Sprintf(`{"status":"done","access_token":"tok%d","scopes":["https://www.googleapis.com/auth/cloud-platform","email"],"account":"ana@example.com","expires_in":"3599"}`, n)
	}}
	Act = f.act
	clock := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	now = func() time.Time { return clock }
	defer func() { now = time.Now }()
	scopes := []string{"https://www.googleapis.com/auth/cloud-platform", "email"}
	g, err := Authorize(context.Background(), scopes, Options{Interactive: true})
	if err != nil || g.AccessToken != "tok1" || g.Account != "ana@example.com" || !g.Expiry.Equal(clock.Add(3539*time.Second)) {
		t.Fatalf("grant %+v, %v", g, err)
	}
	s := NewSource(g, scopes)
	if tok, _ := s.AccessToken(context.Background()); tok != "tok1" {
		t.Fatalf("before its end: %s", tok)
	}
	clock = clock.Add(time.Hour)
	if tok, err := s.AccessToken(context.Background()); tok != "tok2" || err != nil {
		t.Fatalf("after its end: %s %v", tok, err)
	}
	if len(f.cleared) != 1 || f.cleared[0] != "tok1" {
		t.Fatalf("cleared %v: the old token is forgotten first", f.cleared)
	}
	s.Refused()
	if tok, _ := s.AccessToken(context.Background()); tok != "tok3" {
		t.Fatalf("after a 401: %s", tok)
	}
}

func TestConsentRequiredAndCanceled(t *testing.T) {
	f := &fakeApp{available: true, answer: func(args map[string]any) string {
		if args["interactive"] == true {
			return `{"status":"error","code":"canceled","error":"the consent screen was closed"}`
		}
		return `{"status":"error","code":"consent_required","error":"Google asks the person's consent on the screen"}`
	}}
	Act = f.act
	_, err := Authorize(context.Background(), []string{"x"}, Options{})
	if e, ok := err.(*Error); !ok || e.Code != "consent_required" {
		t.Fatalf("silent: %v", err)
	}
	_, err = Authorize(context.Background(), []string{"x"}, Options{Interactive: true})
	if e, ok := err.(*Error); !ok || e.Code != "canceled" {
		t.Fatalf("interactive: %v", err)
	}
}

func TestContextEnds(t *testing.T) {
	Act = func(kind string, args map[string]any) (map[string]any, error) {
		return map[string]any{"status": "started"}, nil
	} // never answers
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := Authorize(ctx, []string{"x"}, Options{Interactive: true}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(waiting) != 0 {
		t.Fatalf("%d authorizations still waiting", len(waiting))
	}
}
