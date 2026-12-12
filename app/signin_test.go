package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/setup"
)

// linkedGoogle is an old binary's linked google-services binding: its own Google card.
type linkedGoogle struct{}

func (linkedGoogle) Name() string { return "google-services" }
func (linkedGoogle) Integrations() []setup.Integration {
	return []setup.Integration{{ID: "google", Title: "the binding's"}}
}

// Her setup's Google card is hers where google-services is among her plugins, and not where a linked binding of that
// name gives its own (no two cards); without google-services, none.
func TestHerGoogleCardWhereGoogleServicesIsHers(t *testing.T) {
	c := Config{Log: filepath.Join(t.TempDir(), "nina.log")}
	c.Services.Google.Token = filepath.Join(t.TempDir(), "google-token.json")
	listed := []Plugin{{Name: "tuya"}, {Name: "google-services", Path: "~/plugins/nina-google-plugin"}}
	card := googleCard(c, listed, nil)
	if len(card) != 1 || card[0].ID != "google" || len(card[0].Steps) == 0 {
		t.Fatalf("her own card: %+v", card)
	}
	if got := googleCard(c, listed, []registry.Active{{Plugin: linkedGoogle{}}}); got != nil {
		t.Fatalf("a linked binding's card is the one shown, not hers too: %+v", got)
	}
	if got := googleCard(c, listed[:1], nil); got != nil {
		t.Fatalf("no google-services, no card: %+v", got)
	}
}

// The token facility's Store: the module's data folder's sign-in file first (where it was put for the module), else
// her config's; the same Store as her setup card's.
func TestHerGoogleSignInsFile(t *testing.T) {
	dir := t.TempDir()
	c := Config{Log: filepath.Join(dir, "nina.log")}
	c.Services.Google.Token = filepath.Join(dir, "config-google-token.json")
	if st := GoogleSignIn(c); st.Path != c.Services.Google.Token {
		t.Fatalf("her config's file: %s", st.Path)
	}
	own := filepath.Join(dir, "plugins-data", "google-services", "google-token.json")
	if err := os.MkdirAll(filepath.Dir(own), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte(`{"client_id":"id","client_secret":"s","refresh_token":"r"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st := GoogleSignIn(c)
	if st.Path != own {
		t.Fatalf("the plugin's data folder's file first: %s", st.Path)
	}
	if ninaGoogle.Creds() != st || GoogleSignIn(c) != st {
		t.Fatal("one Store for her setup card and the module's tokens")
	}
	if tok := st.Token(); tok == nil || tok.RefreshToken != "r" {
		t.Fatalf("its sign-in read: %+v", tok)
	}
}

// A module's token facility gets its access tokens from her Google sign-in (the Store her setup's card keeps): the
// plugin's data folder's file, refreshed by Nina; renewed on asking. CONTROL: a name she holds no sign-in of.
func TestAModulesGoogleTokenIsHerSignIns(t *testing.T) {
	var grants int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.URL.Path != "/token" || r.Form.Get("refresh_token") != "rt-1" {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		grants++
		fmt.Fprintf(w, `{"access_token":"at-%d","expires_in":3600}`, grants)
	}))
	defer srv.Close()
	dir := t.TempDir()
	var c Config
	c.Log = filepath.Join(dir, "nina.db")
	c.Services.Google.Endpoint = srv.URL
	own := filepath.Join(dir, "plugins-data", "google-services")
	os.MkdirAll(own, 0o700)
	os.WriteFile(filepath.Join(own, "google-token.json"), []byte(`{"client_id":"cid","client_secret":"cs","refresh_token":"rt-1"}`), 0o600)
	UseSignIn("google", GoogleSignIn(c))
	defer UseSignIn("google", nil)
	ctx := context.Background()
	if tok, err := signInToken(ctx, "google", false); err != nil || tok != "at-1" {
		t.Fatalf("token: %q %v", tok, err)
	}
	if tok, _ := signInToken(ctx, "google", false); tok != "at-1" || grants != 1 {
		t.Fatalf("kept for its hour: %q after %d grants", tok, grants)
	}
	if tok, _ := signInToken(ctx, "google", true); tok != "at-2" {
		t.Fatalf("renewed: %q", tok)
	}
	if _, err := signInToken(ctx, "github", false); err == nil || !strings.Contains(err.Error(), "no github sign-in") {
		t.Fatalf("CONTROL: %v", err)
	}
}

// A module's calls count on the person's own project (the token facility's `google project`): the one her setup's
// cloud step keeps with her sign-in (SetQuotaProject on the Store her setup's card keeps), read from its file; none
// kept (a sign-in from before that step: Pascal's), nothing. CONTROL: a name she holds no sign-in of.
func TestAModulesGoogleProjectIsTheOneHerSetupKept(t *testing.T) {
	dir := t.TempDir()
	var c Config
	c.Log = filepath.Join(dir, "nina.db")
	own := filepath.Join(dir, "plugins-data", "google-services")
	os.MkdirAll(own, 0o700)
	file := filepath.Join(own, "google-token.json")
	os.WriteFile(file, []byte(`{"client_id":"cid","client_secret":"cs","refresh_token":"rt-1"}`), 0o600)
	st := GoogleSignIn(c)
	UseSignIn("google", st)
	defer UseSignIn("google", nil)
	if p := signInProject("google"); p != "" {
		t.Fatalf("a sign-in from before the cloud step names a project: %q", p)
	}
	if err := st.SetQuotaProject("p-tasks"); err != nil { // her setup's cloud step (setup/google cloud.go)
		t.Fatal(err)
	}
	if p := signInProject("google"); p != "p-tasks" {
		t.Fatalf("the project her setup kept does not reach a module: %q", p)
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), `"quota_project": "p-tasks"`) && !strings.Contains(string(b), `"quota_project":"p-tasks"`) {
		t.Fatalf("kept beside her sign-in, not in its file: %s", b)
	}
	if p := signInProject("github"); p != "" {
		t.Fatalf("CONTROL: a sign-in she does not hold names %q", p)
	}
}
