package nina

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-google-plugin/creds"

	"github.com/nina-ai-dev/nina-live/mobile/playauth"
)

// The adapter her Google setup sees (PROTOTYPE): playauth's grant as a token, its scopes, the account and its life;
// playauth's errors as the plugin's codes (unavailable: the browser's sign-in; consent_required: sign in again).
func TestPlayAuthForHerGoogleSetup(t *testing.T) {
	old := playauth.Act
	defer func() { playauth.Act = old }()
	code := ""
	playauth.Act = func(kind string, args map[string]any) (map[string]any, error) {
		switch kind {
		case "google.available":
			return map[string]any{"available": true}, nil
		case "google.authorize":
			if code == "unavailable" {
				return map[string]any{"status": "error", "code": code, "error": "no Play services"}, errors.New("google.authorize: no Play services")
			}
			id, r := args["id"].(string), `{"status":"done","access_token":"tok","scopes":["email"],"account":"ana@example.com","expires_in":"3599"}`
			if code != "" {
				r = `{"status":"error","code":"` + code + `","error":"test"}`
			}
			go func() { time.Sleep(5 * time.Millisecond); playauth.Deliver(id, r) }()
			return map[string]any{"status": "started"}, nil
		}
		return map[string]any{"status": "done"}, nil
	}
	p := playAuth{}
	if !p.Available() {
		t.Fatal("not available")
	}
	tok, sc, acct, exp, err := p.Authorize(context.Background(), []string{"email"}, true, "")
	if err != nil || tok != "tok" || len(sc) != 1 || acct != "ana@example.com" || exp < 3400 || exp > 3540 {
		t.Fatalf("granted: %q %v %q %d %v", tok, sc, acct, exp, err)
	}
	for _, code = range []string{"unavailable", "consent_required", "canceled"} {
		_, _, _, _, err := p.Authorize(context.Background(), []string{"email"}, false, "ana@example.com")
		if c := creds.PlatformCode(err); c != code {
			t.Errorf("%s: %q (%v)", code, c, err)
		}
	}
}
