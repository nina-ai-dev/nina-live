package googlesetup

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/setup"
	creds "github.com/nina-ai-dev/nina-live/signin"
	"io"
	"net/http/httputil"
	"time"
)

const (
	goodKey = "AIza-good-key-0123456789"
	newKey  = "AIza-new-key-9876543210"
	ytOnly  = "AIza-youtube-only-0000000" // a personal project's key: YouTube enabled, Generative Language not
	busyKey = "AIza-good-but-busy-000000" // a good key while Gemini is in high demand (503)
	orKey   = "sk-or-v1-good"
	haTok   = "ha-good-token"
)

// byDefault: the scopes of the services chosen on a fresh setup (Calendar, Tasks, Photos, Contacts: the first six
// and the last two of Scopes; Drive documents only by the person's choice), what a first sign-in asks for
var byDefault = append(append([]string(nil), Scopes[:6]...), Scopes[len(Scopes)-2:]...)

// far is every far end the checks call: Gemini, YouTube, OpenRouter, Home Assistant, SearXNG, Google's
// token service and its Calendar, Tasks and Photos.
func far(t *testing.T, scope string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-goog-api-key")
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch p := r.URL.Path; {
		case p == "/gemini/v1beta/models" && key == busyKey:
			w.WriteHeader(503)
			fmt.Fprint(w, `{"error":{"code":503,"status":"UNAVAILABLE","message":"The model is overloaded due to high demand. Please try again later."}}`)
			return
		case p == "/gemini/v1beta/models" && key == ytOnly:
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"status":"PERMISSION_DENIED","message":"Permission denied on the service."}}`)
			return
		case p == "/gemini/v1beta/models", p == "/youtube/videoCategories":
			if key != goodKey && key != newKey && key != ytOnly {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"status":"INVALID_ARGUMENT","message":"API key not valid."}}`)
				return
			}
			fmt.Fprint(w, `{"models":[]}`)
		case p == "/openrouter/key":
			if bearer != orKey {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"data":{"limit":20,"limit_remaining":11.92,"limit_reset":"weekly"}}`)
		case p == "/hass/api/":
			if bearer != haTok {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"message":"API running."}`)
		case p == "/searxng/search":
			fmt.Fprint(w, `{"results":[]}`)
		case p == "/token":
			r.ParseForm()
			if r.Form.Get("grant_type") == "authorization_code" {
				if r.Form.Get("code") != "the-code" || r.Form.Get("code_verifier") == "" { // PKCE: the verifier with the code
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":"invalid_grant"}`)
					return
				}
				if granted := r.Form.Get("client_id"); granted == "id-incremental" { // an incremental sign-in: Google's answer for the added scopes
					fmt.Fprintf(w, `{"refresh_token":"the-refresh-2","scope":%q,"id_token":%q}`, scope, idToken("person@example.com"))
					return
				}
				if false {
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":"invalid_grant"}`)
					return
				}
				fmt.Fprintf(w, `{"refresh_token":"the-refresh","scope":%q}`, scope)
				return
			}
			fmt.Fprint(w, `{"access_token":"the-access","expires_in":3600}`)
		case p == "/revoke":
			r.ParseForm()
			if r.Form.Get("token") == "" {
				w.WriteHeader(400)
			}
		case strings.HasPrefix(p, "/google/"):
			if bearer != "the-access" {
				w.WriteHeader(401)
				return
			}
			if p == "/google/calendar/calendars/primary" { // the account's own calendar: named by its address
				fmt.Fprint(w, `{"id":"person@example.com","summary":"person@example.com"}`)
				return
			}
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected call %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type wa struct{ linked bool }

func (w *wa) Linked() bool                        { return w.linked }
func (w *wa) StartLink(ctx context.Context) error { w.linked = true; return nil }

// machine: a home with the keys it has (the sunny day): Gemini, OpenRouter, Home Assistant; no YouTube
// key, no Google sign-in
func machine(t *testing.T, scope string) (*setup.Setup, string, *[]string) {
	dir := t.TempDir()
	srv := far(t, scope)
	put := func(name, data string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(data), 0o600)
		return p
	}
	p := setup.Paths{Gemini: put("gemini.key", goodKey+"\n"), YouTube: filepath.Join(dir, "youtube.key"),
		OpenRouter: put("openrouter.env", "OPENROUTER_API_KEY="+orKey+"\n"), Google: filepath.Join(dir, "google-token.json"),
		Client: filepath.Join(dir, "google-oauth-client.json"), Clients: dir,
		SearXNG: srv.URL + "/searxng"} // (HassURL, HassToken: gone from setup.Paths since nina-live v0.5: the Home Assistant plugin's)
	s := setup.New(p)
	g := New()
	// Nina's own sign-in client (the only one): a test's, never this machine's file
	nc := put("nina-signin-desktop.json", `{"installed":{"client_id":"nina-id.apps.googleusercontent.com","client_secret":"nina-sec","redirect_uris":["http://localhost"]}}`)
	g.ClientID, g.ClientFiles = "nina-id.apps.googleusercontent.com", []string{nc}
	s.List = plugged(s.List, g.Integrations())
	gOf[s] = g
	t.Cleanup(g.bg.Wait) // after the test, before its TempDir goes (cleanups run last first): her background writes there
	s.E = setup.Endpoints{Gemini: srv.URL + "/gemini", YouTube: srv.URL + "/youtube", OpenRouter: srv.URL + "/openrouter",
		GoogleAuth: srv.URL + "/auth", GoogleToken: srv.URL + "/token", GoogleRevoke: srv.URL + "/revoke", Google: srv.URL + "/google"}
	said := &[]string{}
	s.Say = func(t string) { *said = append(*said, t) }
	w := &wa{}
	s.WhatsApp = func() setup.WhatsApp { return w }
	ln, _ := net.Listen("tcp", "127.0.0.1:0") // a free port for the sign-in's redirect
	gOf[s].SignInPort = ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return s, dir, said
}

func do(t *testing.T, s *setup.Setup, action, arg string) {
	t.Helper()
	if ok, err := s.Action(action, arg); !ok || err != nil {
		t.Fatalf("%s %q: %v %v", action, arg, ok, err)
	}
}

func view(s *setup.Setup) map[string]any {
	b, _ := json.Marshal(s.View())
	var v map[string]any
	json.Unmarshal(b, &v)
	return v
}

func status(s *setup.Setup) map[string]bool {
	out := map[string]bool{}
	for _, e := range view(s)["integrations"].([]any) {
		m := e.(map[string]any)
		st, _ := m["status"].(map[string]any)
		out[m["id"].(string)] = st["ok"] == true
	}
	return out
}

func active(s *setup.Setup) map[string]any { a, _ := view(s)["active"].(map[string]any); return a }

// TestTheSunnyDay: what the machine has is found and checked; a key that works needs nothing but Next.
func TestTheSunnyDay(t *testing.T) {
	s, _, said := machine(t, "")
	do(t, s, "setup_status", "")
	// her settings page shows Google (not signed in on this machine); WhatsApp is the communication plugin's since
	// nina-live beb5880, not a step of her own setup
	want := map[string]bool{"google": false}
	if got := status(s); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("status %v\nwant %v", got, want)
	}
	do(t, s, "setup_add", "gemini")
	a := active(s)
	cur := a["current"].(map[string]any)
	if cur["url"] != "https://aistudio.google.com/apikey" || cur["input"] != "secret" {
		t.Errorf("the step: %v", cur)
	}
	if r := a["result"].(map[string]any); r["ok"] != true || !strings.Contains(r["detail"].(string), "I have works") {
		t.Errorf("the key she has, checked on entering: %v", a["result"])
	}
	// the key she has works: that is what she says, not how to make one (claudia's test, 2026-11-28)
	if len(*said) != 1 || (*said)[0] != "The Gemini key I have works. Press Next to keep it, or paste a new one to replace it." {
		t.Errorf("narrated: %q", *said)
	}
	do(t, s, "setup_next", "")
	if a := active(s); a["done"] != true || view(s)["restart"] != false {
		t.Errorf("done, nothing to restart for: %v", view(s))
	}
}

// TestEveryActionTellsHerScreens: each action, its result on her screens (the settings event).
func TestEveryActionTellsHerScreens(t *testing.T) {
	s, _, said := machine(t, "")
	n := 0
	s.Changed = func() { n++ }
	for _, a := range [][2]string{{"setup_status", ""}, {"setup_add", "google"}, {"setup_say", ""}, {"setup_check", ""}, {"setup_close", ""}} {
		before := n
		do(t, s, a[0], a[1])
		if n != before+1 {
			t.Errorf("%s: her screens not told", a[0])
		}
	}
	// her Google guide: what to choose is what she says
	if len(*said) < 1 || !strings.Contains((*said)[0], "You chose") {
		t.Errorf("narrated: %q", *said)
	}
}

// TestANewKey: a bad key is refused and changes nothing; a good one replaces the file, the old one kept
// beside it; nothing secret on her screens.
func TestANewKey(t *testing.T) {
	s, dir, said := machine(t, "")
	do(t, s, "setup_add", "gemini")
	do(t, s, "setup_value", "AIza-wrong")
	if r := active(s)["result"].(map[string]any); r["ok"] != false || !strings.Contains(r["detail"].(string), "API key not valid") {
		t.Errorf("a bad key: %v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "gemini.key")); string(b) != goodKey+"\n" {
		t.Errorf("the file changed by a bad key: %q", b)
	}
	if !strings.Contains((*said)[len(*said)-1], "refused") {
		t.Errorf("the hint not said: %q", *said)
	}
	do(t, s, "setup_value", "  "+newKey+"\n")
	if b, _ := os.ReadFile(filepath.Join(dir, "gemini.key")); string(b) != newKey+"\n" {
		t.Errorf("the new key not kept: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "gemini.key.prev")); string(b) != goodKey+"\n" {
		t.Errorf("the old key not kept beside it: %q", b)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "gemini.key")); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	b, _ := json.Marshal(s.View())
	if strings.Contains(string(b), newKey) || strings.Contains(string(b), goodKey) {
		t.Errorf("a key on her screens: %s", b)
	}
	do(t, s, "setup_next", "")
	if view(s)["restart"] != true || !strings.Contains((*said)[len(*said)-1], "restart me") {
		t.Errorf("a key written: her restart offered: %v %q", view(s)["restart"], *said)
	}
	// the env file's form: NAME=key
	do(t, s, "setup_add", "openrouter")
	do(t, s, "setup_value", orKey)
	if b, _ := os.ReadFile(filepath.Join(dir, "openrouter.env")); string(b) != "OPENROUTER_API_KEY="+orKey+"\n" {
		t.Errorf("openrouter: %q", b)
	}
	if d := active(s)["result"].(map[string]any)["detail"].(string); !strings.Contains(d, "$11.92 of $20 left") {
		t.Errorf("openrouter's limit: %s", d)
	}
}

// TestTheGoogleSignIn: the services chosen; the sign-in with Nina's own client (nothing pasted, no page), the
// account chosen; the redirect gives the refresh token for the chosen services' scopes, kept, and each chosen
// service answers with it.
func TestTheGoogleSignIn(t *testing.T) {
	s, dir, said := machine(t, strings.Join(byDefault, " "))
	do(t, s, "setup_add", "google")
	if r := active(s)["result"].(map[string]any); r["ok"] != true || r["detail"] != "chosen: Calendar, Tasks, Photos, Her voice (Gemini Live), Contacts" {
		t.Errorf("the services chosen by default: %v", r)
	}
	if (*said)[0] != "You chose Calendar, Tasks, Photos, Her voice (Gemini Live) and Contacts. Press Next to keep it." {
		t.Errorf("said: %q", *said)
	}
	do(t, s, "setup_next", "")
	if cur := active(s)["current"].(map[string]any); cur["id"] != "signin" || cur["url"] != "" { // Nina's own client: nothing to copy, no page
		t.Errorf("the sign-in's step: %v", cur)
	}
	do(t, s, "setup_signin", "")
	si := active(s)["signin"].(map[string]any)
	u, _ := url.Parse(si["url"].(string))
	if u.Query().Get("redirect_uri") != fmt.Sprintf("http://localhost:%d/", gOf[s].SignInPort) || u.Query().Get("access_type") != "offline" ||
		u.Query().Get("scope") != strings.Join(byDefault, " ")+" openid email profile" || u.Query().Get("include_granted_scopes") != "true" ||
		u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("code_challenge") == "" ||
		u.Query().Get("client_id") != "nina-id.apps.googleusercontent.com" || u.Query().Get("prompt") != "select_account consent" {
		t.Fatalf("the sign-in's page: %s", u)
	}
	if b, _ := json.Marshal(s.View()); strings.Contains(string(b), "nina-sec") {
		t.Errorf("the client's secret on her screens")
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/?state=wrong&code=the-code", gOf[s].SignInPort))
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("another sign-in's redirect taken: %v %v", resp, err)
	}
	resp, err = http.Get(fmt.Sprintf("http://127.0.0.1:%d/?state=%s&code=the-code", gOf[s].SignInPort, u.Query().Get("state")))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the redirect: %v %v", resp, err)
	}
	var tok map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "google-token.json"))
	if json.Unmarshal(b, &tok); tok["refresh_token"] != "the-refresh" || tok["client_id"] != "nina-id.apps.googleusercontent.com" {
		t.Errorf("the token: %v", tok)
	}
	if r := active(s)["result"].(map[string]any); r["ok"] != true || r["detail"] != "my Google account works: calendar, tasks, photos, contacts" {
		t.Errorf("signed in: %v", r)
	}
	do(t, s, "setup_next", "") // no key: neither YouTube nor Gemini chosen
	if a := active(s); a["done"] != true || a["status"].(map[string]any)["ok"] != true {
		t.Errorf("google done: %v", a)
	}
}

// TestChoosingServices: the steps follow the choice: no Photos, no sign-in for Photos' scopes; YouTube and
// Gemini: her keys made by the cloud step (no key pasted); Gmail offered (its MCP server), an unknown service refused.
func TestChoosingServices(t *testing.T) {
	s, dir, _ := machine(t, "")
	if _, err := s.Action("setup_services", "calendar,fax"); err == nil || !strings.Contains(err.Error(), "no Google service") {
		t.Errorf("fax chosen: %v", err)
	}
	if got := gOf[s].Chosen(); fmt.Sprint(got) != "[calendar tasks photos voice contacts]" {
		t.Errorf("a refused choice changed it: %v", got)
	}
	do(t, s, "setup_services", "calendar, youtube,gemini")
	if fmt.Sprint(gOf[s].on(s).scopes()) != "[https://www.googleapis.com/auth/calendar.events https://www.googleapis.com/auth/calendar.calendarlist.readonly]" {
		t.Errorf("scopes: %v", gOf[s].on(s).scopes())
	}
	do(t, s, "setup_add", "google")
	do(t, s, "setup_next", "")
	if id := active(s)["current"].(map[string]any)["id"]; id != "signin" {
		t.Fatalf("after the services: %v", id)
	}
	if !gOf[s].on(s).needsCloud() || !gOf[s].on(s).keysMissing() { // her keys next (YouTube's too), made by her
		t.Fatal("no cloud step for YouTube's key")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "gemini.key")); string(b) != goodKey+"\n" {
		t.Errorf("the Gemini key she has replaced: %q", b)
	}
	v := view(s)                             // the services with what is chosen; the hidden integrations not listed
	if len(v["integrations"].([]any)) != 1 { // Google (WhatsApp is the communication plugin's)
		t.Errorf("listed: %v", v["integrations"])
	}
	on := map[string]bool{}
	for _, e := range v["google_services"].([]any) {
		m := e.(map[string]any)
		on[m["id"].(string)] = m["on"] == true
		if m["id"] == "gmail" && m["off"] != nil {
			t.Error("gmail not offered")
		}
	}
	if fmt.Sprint(on) != "map[calendar:true contacts:false documents:false gemini:true gmail:false photos:false tasks:false voice:false youtube:true]" {
		t.Errorf("services view: %v", on)
	}
}

// TestAScopeNotGiven: a box left unticked on Google's consent page: no token kept, the person told.
func TestAScopeNotGiven(t *testing.T) {
	s, dir, said := machine(t, strings.Join(Scopes[:3], " "))
	do(t, s, "setup_add", "google")
	do(t, s, "setup_next", "") // the services
	do(t, s, "setup_signin", "")
	u, _ := url.Parse(active(s)["signin"].(map[string]any)["url"].(string))
	http.Get(fmt.Sprintf("http://127.0.0.1:%d/?state=%s&code=the-code", gOf[s].SignInPort, u.Query().Get("state")))
	if r := active(s)["result"].(map[string]any); r["ok"] != false || !strings.Contains(r["detail"].(string), "photoslibrary") {
		t.Errorf("a scope lacking: %v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "google-token.json")); err == nil {
		t.Error("a token kept without its scopes")
	}
	if !strings.Contains((*said)[len(*said)-1], "tick all") {
		t.Errorf("said: %q", *said)
	}
}

// TestNoSkipping: no step is skipped (the maintainer, 2026-12-05): Skip is no action, Next waits for the step's
// check; the guide is closed instead.
func TestNoSkipping(t *testing.T) {
	s, _, said := machine(t, "")
	do(t, s, "setup_add", "google")
	if _, err := s.Action("setup_skip", ""); err == nil {
		t.Error("a step skipped")
	}
	do(t, s, "setup_next", "") // the services: checked on entering
	if _, err := s.Action("setup_next", ""); err == nil || !strings.Contains(err.Error(), "check it first") {
		t.Errorf("on without the sign-in: %v", err)
	}
	do(t, s, "setup_close", "")
	if active(s) != nil {
		t.Error("not closed")
	}
	do(t, s, "setup_narrate", "off")
	n := len(*said)
	do(t, s, "setup_add", "gemini")
	if len(*said) != n {
		t.Error("said with the narration off")
	}
	if ok, _ := s.Action("name", "x"); ok {
		t.Error("not the setup's action taken")
	}
}

// idToken: an id_token with an email claim (unsigned: the setup reads, it does not verify, what Google's
// token endpoint gave over TLS)
func idToken(email string) string {
	b, _ := json.Marshal(map[string]string{"email": email})
	return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

// signIn runs the sign-in's redirect against the fake (the person allowed it in Google's page)
func signIn(t *testing.T, s *setup.Setup) *url.URL {
	t.Helper()
	for i := 0; i < 6 && active(s)["current"].(map[string]any)["id"] != "signin"; i++ { // the steps before it: each passed, or done by word
		if s.Action("setup_next", ""); active(s)["current"].(map[string]any)["id"] == "apis" {
			do(t, s, "setup_done", "")
		}
	}
	do(t, s, "setup_signin", "")
	u, _ := url.Parse(active(s)["signin"].(map[string]any)["url"].(string))
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/?state=%s&code=the-code", gOf[s].SignInPort, u.Query().Get("state")))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the redirect: %v %v", resp, err)
	}
	resp.Body.Close()
	return u
}

// TestIncrementalConsent: signed in for Calendar and Tasks; Photos ticked afterwards: the sign-in asks for every
// chosen scope again (Google's consent page asks only for what is new; an incremental ask lost earlier grants, live
// 2026-12-10), with include_granted_scopes, and keeps what Google says it granted; the account's address is read from
// the id_token; the old token file stays as .prev.
func TestIncrementalConsent(t *testing.T) {
	s, dir, _ := machine(t, strings.Join(Scopes[:6], " "))                       // Google's answer: all six granted (Calendar, Tasks, Photos)
	cl := `{"installed":{"client_id":"id-incremental","client_secret":"sec-2"}}` // Nina's own client, this test's id
	os.WriteFile(gOf[s].ClientFiles[0], []byte(cl), 0o600)
	gOf[s].ClientID = "id-incremental"
	old, _ := json.Marshal(creds.Token{ClientID: "id-incremental", ClientSecret: "sec-2", RefreshToken: "the-refresh", Scopes: Scopes[:3]})
	os.WriteFile(filepath.Join(dir, "google-token.json"), old, 0o600)
	do(t, s, "setup_add", "google")
	do(t, s, "setup_services", "calendar,tasks,photos")
	u := signIn(t, s)
	if got := u.Query().Get("scope"); got != strings.Join(Scopes[:6], " ")+" openid email profile" {
		t.Fatalf("asked for %q, want every chosen scope and the account", got)
	}
	if u.Query().Get("include_granted_scopes") != "true" {
		t.Fatal("not incremental")
	}
	tk := gOf[s].Creds().Token()
	if tk == nil || tk.RefreshToken != "the-refresh-2" || len(tk.Scopes) != 6 || tk.Account != "person@example.com" || tk.Granted.IsZero() {
		t.Fatalf("kept: %+v", tk)
	}
	if prev, _ := os.ReadFile(filepath.Join(dir, "google-token.json.prev")); !strings.Contains(string(prev), `"the-refresh"`) {
		t.Fatalf(".prev: %s", prev)
	}
	if r := active(s)["result"].(map[string]any); r["ok"] != true || !strings.Contains(r["detail"].(string), "person@example.com") {
		t.Errorf("signed in: %v", r)
	}
	if g := view(s)["google"].(map[string]any); g["signed_in"] != true || g["account"] != "person@example.com" || len(g["scopes"].([]any)) != 6 || g["prev"] != true {
		t.Errorf("her screens' google: %v", g)
	}
	if b, _ := json.Marshal(s.View()); strings.Contains(string(b), "the-refresh") || strings.Contains(string(b), "sec-2") {
		t.Error("a secret on her screens")
	}
}

// TestSignOut: revoked at Google, the file kept as .prev, her screens told; Google's check then says not
// signed in, and her plugin's next token call finds none: no restart (the user, 2026-12-09).
func TestSignOut(t *testing.T) {
	s, dir, said := machine(t, strings.Join(Scopes[:6], " "))
	tok, _ := json.Marshal(creds.Token{ClientID: "id-1.apps", ClientSecret: "sec-1", RefreshToken: "the-refresh", Account: "person@example.com"})
	os.WriteFile(filepath.Join(dir, "google-token.json"), tok, 0o600)
	do(t, s, "setup_signout", "")
	if _, err := os.Stat(filepath.Join(dir, "google-token.json")); !os.IsNotExist(err) {
		t.Fatal("the token file is still there")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "google-token.json.prev")); !strings.Contains(string(b), "the-refresh") {
		t.Fatalf(".prev: %s", b)
	}
	v := view(s)
	if g := v["google"].(map[string]any); g["signed_in"] != false || g["prev"] != true {
		t.Errorf("google after sign-out: %v", g)
	}
	if v["restart"] != false { // the user, 2026-12-09: only an API key restarts her
		t.Error("a restart for a sign-out: her plugin's next token call finds no sign-in already")
	}
	if _, err := creds.Open(filepath.Join(dir, "google-token.json")).AccessToken(context.Background()); err == nil {
		t.Error("an access token after the sign-out")
	}
	if !strings.Contains(strings.Join(*said, " "), "signed out") {
		t.Errorf("said: %q", *said)
	}
	if r := checkGoogle(context.Background(), gOf[s].on(s), ""); r.OK || r.Detail != "not signed in yet" {
		t.Errorf("check after sign-out: %+v", r)
	}
	n := len(*said)
	if ok, err := s.Action("setup_signout", ""); !ok || err == nil || !strings.Contains(err.Error(), "not signed in") || len(*said) != n {
		t.Errorf("signing out of nothing: %v %v, said %q", ok, err, (*said)[n:])
	}
}

// TestSignInFinishesWhenGoogleIsReachable: the code came back but Google's token service was not reachable (a
// phone's app in the background: no network for it); the page says to go back to her, and the code is tried
// again until the service answers: then signed in, the token kept.
func TestSignInFinishesWhenGoogleIsReachable(t *testing.T) {
	s, _, said := machine(t, strings.Join(byDefault, " "))
	good, _ := url.Parse(s.E.GoogleToken)
	ln, _ := net.Listen("tcp", "127.0.0.1:0") // a port with nothing on it yet: not reachable
	addr := ln.Addr().String()
	ln.Close()
	s.E.GoogleToken = "http://" + addr + "/token"
	gOf[s].RetryEvery, gOf[s].RetryFor = 20*time.Millisecond, 2*time.Second
	do(t, s, "setup_add", "google")
	for i := 0; i < 6 && active(s)["current"].(map[string]any)["id"] != "signin"; i++ {
		if s.Action("setup_next", ""); active(s)["current"].(map[string]any)["id"] == "apis" {
			do(t, s, "setup_done", "")
		}
	}
	do(t, s, "setup_signin", "")
	u, _ := url.Parse(active(s)["signin"].(map[string]any)["url"].(string))
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/?state=%s&code=the-code", gOf[s].SignInPort, u.Query().Get("state")))
	if err != nil {
		t.Fatal(err)
	}
	body := new(strings.Builder)
	io.Copy(body, resp.Body)
	resp.Body.Close()
	if !strings.Contains(body.String(), "go back to Nina") {
		t.Fatalf("the page: %q", body.String())
	}
	if !strings.Contains(strings.Join(*said, " "), "Go back to Nina") { // said before the retries start (they say nothing until the end)
		t.Errorf("said: %q", *said)
	}
	ln, err = net.Listen("tcp", addr) // reachable again (she is in front): the token service answers there
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: good.Scheme, Host: good.Host})
	go http.Serve(ln, proxy)
	t.Cleanup(func() { ln.Close() })
	for i := 0; i < 100 && gOf[s].Creds().Token() == nil; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if tk := gOf[s].Creds().Token(); tk == nil || tk.RefreshToken != "the-refresh" {
		t.Fatalf("not signed in after the retries: %+v", tk)
	}
}

// gOf: each test machine's Google plugin (its state: the sign-in's port, the services chosen, the credential).
var gOf = map[*setup.Setup]*Google{}

// plugged: the plugin's integrations before WhatsApp, as the app puts them.
func plugged(own, plugins []setup.Integration) []setup.Integration {
	for i, in := range own {
		if in.ID == "whatsapp" {
			return append(append(append([]setup.Integration(nil), own[:i]...), plugins...), own[i:]...)
		}
	}
	return append(own, plugins...)
}

// TestAnOldSignInLearnsWhoseAccountItIs: a sign-in kept from before she asked Google for the account's address (no
// email scope, no id_token): her check learns the address from the account's own calendar and keeps it, so her
// screens say whose account it is (the user, 2026-12-10); the sign-in is otherwise unchanged and its .prev untouched.
func TestAnOldSignInLearnsWhoseAccountItIs(t *testing.T) {
	s, dir, _ := machine(t, strings.Join(Scopes[:6], " "))
	tok, _ := json.Marshal(creds.Token{ClientID: "id-1.apps", ClientSecret: "sec-1", RefreshToken: "the-refresh",
		Scopes: []string{"https://www.googleapis.com/auth/calendar.readonly"}})
	os.WriteFile(filepath.Join(dir, "google-token.json"), tok, 0o600)
	os.WriteFile(filepath.Join(dir, "google-token.json.prev"), []byte(`{"refresh_token":"an-older-one"}`), 0o600)
	if g := view(s)["google"].(map[string]any); g["account"] != "" {
		t.Fatalf("an account before the check: %v", g["account"])
	}
	// her row at her start (googleStatus, no check run): already whose account it is
	if r := googleStatus(context.Background(), gOf[s].on(s)); !strings.Contains(r.Detail, "person@example.com") {
		t.Errorf("her row: %+v", r)
	}
	// its scopes short of what she chose (as old sign-ins are): the check says so, and learns the address all the same
	if r := checkGoogle(context.Background(), gOf[s].on(s), ""); r.OK || !strings.Contains(r.Detail, "not allowed") {
		t.Errorf("check: %+v", r)
	}
	if g := view(s)["google"].(map[string]any); g["account"] != "person@example.com" {
		t.Errorf("her screens' account: %v", g["account"])
	}
	k := creds.Open(filepath.Join(dir, "google-token.json")).Token()
	if k == nil || k.RefreshToken != "the-refresh" || k.ClientID != "id-1.apps" || len(k.Scopes) != 1 {
		t.Errorf("the sign-in changed: %+v", k)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "google-token.json.prev")); !strings.Contains(string(b), "an-older-one") {
		t.Errorf(".prev replaced: %s", b)
	}
	if st, _ := os.Stat(filepath.Join(dir, "google-token.json")); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
}

// TestASignInKeepsWhatGoogleGranted: signed in with all six; a sign-in again (Google's answer short of one scope it
// had granted before, as live on 2026-12-10): she keeps no claim to it, says which is not allowed, and her token is
// the one before (nothing kept from a short grant).
func TestASignInKeepsWhatGoogleGranted(t *testing.T) {
	s, dir, _ := machine(t, strings.Join(Scopes[:5], " ")) // Google's answer: Photos' last scope missing
	cl := `{"installed":{"client_id":"id-incremental","client_secret":"sec-2"}}`
	os.WriteFile(gOf[s].ClientFiles[0], []byte(cl), 0o600)
	gOf[s].ClientID = "id-incremental"
	old, _ := json.Marshal(creds.Token{ClientID: "id-incremental", ClientSecret: "sec-2", RefreshToken: "the-refresh", Scopes: Scopes[:6]})
	os.WriteFile(filepath.Join(dir, "google-token.json"), old, 0o600)
	do(t, s, "setup_add", "google")
	do(t, s, "setup_services", "calendar,tasks,photos")
	u := signIn(t, s)
	if got := u.Query().Get("scope"); got != strings.Join(Scopes[:6], " ")+" openid email profile" {
		t.Fatalf("asked for %q, want every chosen scope", got)
	}
	r := active(s)["result"].(map[string]any)
	if r["ok"] == true || !strings.Contains(r["detail"].(string), "not allowed") {
		t.Errorf("a short grant: %v", r)
	}
	if tk := gOf[s].Creds().Token(); tk == nil || tk.RefreshToken != "the-refresh" {
		t.Errorf("kept: %+v", tk)
	}
}

// The person's choice of services is theirs, kept apart from what Google granted (nina-controller, 2026-12-10:
// after a restart Pascal's choice came back without 'documents': it was never kept, a restart gave New's
// defaults). Chosen, it is kept beside her sign-in and given back by a restart; a chosen service the sign-in does
// not cover is still ticked, and said not allowed yet. CONTROLS: nothing kept, a restart gives the defaults; a
// sign-in that covers it says nothing; an unreadable or unknown entry does not become a choice.
func TestTheChoiceIsKeptAcrossARestart(t *testing.T) {
	s, dir, _ := machine(t, "")
	tokenFile := filepath.Join(dir, "google-token.json")
	ticked := func(s *setup.Setup) (on map[string]bool, why map[string]string, allowed map[string]any) {
		on, why, allowed = map[string]bool{}, map[string]string{}, map[string]any{}
		for _, e := range view(s)["google_services"].([]any) {
			m := e.(map[string]any)
			id := m["id"].(string)
			on[id], why[id], allowed[id] = m["on"] == true, m["why"].(string), m["allowed"]
		}
		return
	}
	restart := func() *setup.Setup { // her process again: the same files, a new plugin
		s2 := setup.New(s.P)
		g := New()
		s2.List = plugged(s2.List, g.Integrations())
		gOf[s2] = g
		s2.E = s.E
		return s2
	}

	if on, _, _ := ticked(restart()); on["documents"] || !on["calendar"] || !on["contacts"] {
		t.Fatalf("CONTROL: nothing kept: New's defaults (Drive documents only by the person's choice): %v", on)
	}
	do(t, s, "setup_services", "calendar,documents")
	if _, err := os.Stat(filepath.Join(dir, "google-token-services.json")); err != nil {
		t.Fatalf("the choice not kept beside the sign-in: %v", err)
	}
	on, _, _ := ticked(restart())
	if !on["calendar"] || !on["documents"] || on["tasks"] || on["photos"] {
		t.Errorf("after a restart, not the person's choice: %v", on)
	}

	// signed in before documents was chosen: Google granted Calendar's scopes only
	tok, _ := json.Marshal(creds.Token{ClientID: "id-1.apps", ClientSecret: "sec-1", RefreshToken: "the-refresh",
		Scopes: []string{"https://www.googleapis.com/auth/calendar.events", "https://www.googleapis.com/auth/calendar.calendarlist.readonly"}})
	os.WriteFile(tokenFile, tok, 0o600)
	s2 := restart()
	on, why, allowed := ticked(s2)
	if !on["documents"] || allowed["documents"] != false || !strings.Contains(why["documents"], "not allowed yet: the sign-in lacks drive.readonly, documents, drive.file") {
		t.Errorf("a chosen service the sign-in lacks: on %v, allowed %v, %q", on["documents"], allowed["documents"], why["documents"])
	}
	if allowed["calendar"] != nil || strings.Contains(why["calendar"], "not allowed") {
		t.Errorf("CONTROL: a chosen service the sign-in covers: %v %q", allowed["calendar"], why["calendar"])
	}
	if allowed["tasks"] != nil {
		t.Errorf("CONTROL: a service not chosen is not said to be not allowed: %v", allowed["tasks"])
	}

	// an entry not offered (or no longer) is not a choice; an unreadable file leaves the defaults
	os.WriteFile(filepath.Join(dir, "google-token-services.json"), []byte(`{"services":["fax","tasks"]}`), 0o600)
	if on, _, _ := ticked(restart()); !on["tasks"] || on["calendar"] {
		t.Errorf("CONTROL: an unknown entry: %v", on)
	}
	os.WriteFile(filepath.Join(dir, "google-token-services.json"), []byte(`not json`), 0o600)
	if on, _, _ := ticked(restart()); on["documents"] || !on["calendar"] || !on["tasks"] {
		t.Errorf("CONTROL: an unreadable file: the defaults: %v", on)
	}
}

// Gmail is checked where her Gmail calls go: Google's Gmail MCP server, on the person's own project (the user,
// 2026-12-13: Gmail refused with "Gmail MCP API has not been used in project N", a bare failure). Its API off there, once
// Google has settled, is said by name with the page that turns it on in the person's project, not Nina's. CONTROL: on, it
// works; no project kept (a sign-in from before her projects), the page names the project Google named.
func TestGmailsMCPOffIsSaidWithThePageThatTurnsItOn(t *testing.T) {
	off := true
	var named []string
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/google/gmailmcp" {
			fmt.Fprint(w, `{}`)
			return
		}
		named = append(named, r.Header.Get("x-goog-user-project"))
		if b, _ := io.ReadAll(r.Body); !strings.Contains(string(b), `"initialize"`) || r.Method != "POST" { // the session form (2026-12-24)
			t.Errorf("Gmail's MCP server asked %s %s", r.Method, b)
		}
		if off {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"code":403,"message":"Gmail MCP API has not been used in project 123456789012 before or it is disabled. Enable it by visiting https://console.developers.google.com/apis/api/gmailmcp.googleapis.com/overview?project=123456789012 then retry.","status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"SERVICE_DISABLED"}]}}`)
			return
		}
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`)
	}))
	defer g.Close()
	for _, c := range []struct{ name, project, want string }{
		{"her project kept", "nina-tasks-2bd009", "https://console.cloud.google.com/apis/library/gmailmcp.googleapis.com?project=nina-tasks-2bd009"},
		{"no project kept", "", "https://console.cloud.google.com/apis/library/gmailmcp.googleapis.com?project=123456789012"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dir, _ := machine(t, "")
			s.E.Google = g.URL + "/google"
			os.WriteFile(filepath.Join(dir, "google-token.json"), []byte(`{"client_id":"nina-id.apps.googleusercontent.com","client_secret":"nina-sec","refresh_token":"the-refresh","quota_project":"`+c.project+`"}`), 0o600)
			gs := gOf[s].on(s)
			if err := gs.Choose([]string{"gmail"}); err != nil {
				t.Fatal(err)
			}
			off, named = true, nil
			r := gs.googleAPIs(context.Background())
			if r.OK || !strings.Contains(r.Detail, "Gmail MCP API is off in your Google Cloud project") || !strings.Contains(r.Detail, c.want) {
				t.Fatalf("Gmail's MCP API off: %+v", r)
			}
			if !strings.Contains(r.Hint, c.want) || strings.Contains(r.Hint, "still turning on") {
				t.Fatalf("the hint does not give the page: %q", r.Hint)
			}
			if len(named) == 0 || named[0] != c.project {
				t.Fatalf("Gmail's MCP check named the project %q, not the person's %q", named, c.project)
			}
			off = false
			if r := gs.googleAPIs(context.Background()); !r.OK || !strings.Contains(r.Detail, "gmail") {
				t.Fatalf("CONTROL Gmail's MCP API on: %+v", r)
			}
		})
	}
}

// Contacts are on from the first setup (the user, 2026-12-13: whom she writes to is found in the person's contacts,
// never an address misheard): read only, and checked where her searches go, Google's People MCP server on the People
// API, on the person's project. Its API off is said by name with the page that turns it on there. CONTROL: on, it works.
func TestContactsAreChosenAndCheckedOnThePeopleAPI(t *testing.T) {
	sv, ok := service("contacts")
	if !ok || fmt.Sprint(sv.Scopes) != "[https://www.googleapis.com/auth/contacts.readonly https://www.googleapis.com/auth/contacts.other.readonly]" ||
		fmt.Sprint(sv.Workspace) != "[people.googleapis.com]" {
		t.Fatalf("the Contacts service: %+v", sv)
	}
	for _, sc := range sv.Scopes {
		if !strings.HasSuffix(sc, ".readonly") {
			t.Errorf("a contacts scope that writes: %s", sc)
		}
	}
	off := true
	var named []string
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/google/peoplemcp" {
			fmt.Fprint(w, `{}`)
			return
		}
		named = append(named, r.Header.Get("x-goog-user-project"))
		if off {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"code":403,"message":"People API has not been used in project 123456789012 before or it is disabled. Enable it by visiting https://console.developers.google.com/apis/api/people.googleapis.com/overview?project=123456789012 then retry.","status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"SERVICE_DISABLED"}]}}`)
			return
		}
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`)
	}))
	defer g.Close()
	s, dir, _ := machine(t, "")
	if got := gOf[s].Chosen(); !strings.Contains(fmt.Sprint(got), "contacts") {
		t.Fatalf("contacts not chosen on a fresh setup: %v", got)
	}
	s.E.Google = g.URL + "/google"
	os.WriteFile(filepath.Join(dir, "google-token.json"), []byte(`{"client_id":"nina-id.apps.googleusercontent.com","client_secret":"nina-sec","refresh_token":"the-refresh","quota_project":"nina-tasks-2bd009"}`), 0o600)
	gs := gOf[s].on(s)
	if err := gs.Choose([]string{"contacts"}); err != nil {
		t.Fatal(err)
	}
	want := "https://console.cloud.google.com/apis/library/people.googleapis.com?project=nina-tasks-2bd009"
	r := gs.googleAPIs(context.Background())
	if r.OK || !strings.Contains(r.Detail, "People API is off in your Google Cloud project") || !strings.Contains(r.Hint, want) {
		t.Fatalf("the People API off: %+v", r)
	}
	if len(named) == 0 || named[0] != "nina-tasks-2bd009" {
		t.Fatalf("the People check named the project %q, not the person's", named)
	}
	off = false
	if r := gs.googleAPIs(context.Background()); !r.OK || !strings.Contains(r.Detail, "contacts") {
		t.Fatalf("CONTROL the People API on: %+v", r)
	}
}

// A re-sign-in where her keys already work (Pascal, 2026-12-13: YouTube and Gemini chosen, both keys there, no project
// of the person's) is checked at once, not left waiting for projects a cloud step with nothing to make never makes.
// CONTROL: a key still to make, the services wait for the cloud step.
func TestASignInWithHerKeysThereChecksTheServices(t *testing.T) {
	s, _, _ := machine(t, "")
	gs := gOf[s].on(s)
	if err := gs.Choose([]string{"calendar", "youtube", "gemini"}); err != nil {
		t.Fatal(err)
	}
	if !gs.keysMissing() {
		t.Fatal("CONTROL: a fresh machine has its keys")
	}
	if r := gs.afterSignIn(context.Background(), true, creds.Token{}); !strings.Contains(r.Detail, "checked once my projects are made") {
		t.Fatalf("CONTROL keys to make: %+v", r)
	}
	for _, p := range []string{gs.tasksKeyPath(), s.P.Gemini, s.P.YouTube} {
		if p != "" {
			os.WriteFile(p, []byte("a-key\n"), 0o600)
		}
	}
	if gs.keysMissing() {
		t.Fatal("keys written, still missing")
	}
	if r := gs.afterSignIn(context.Background(), true, creds.Token{}); strings.Contains(r.Detail, "checked once my projects are made") {
		t.Fatalf("her keys there, the services still wait for projects: %+v", r)
	}
}

// Drive documents opens the person's whole Drive to her: never chosen by itself, its words say it is the person's
// choice (the user, 2026-12-13), and once chosen it is checked where her document calls go, Google's Drive MCP server.
// CONTROL: its API off there is said; on, it works.
func TestDriveDocumentsIsThePersonsChoiceAndChecked(t *testing.T) {
	s, dir, _ := machine(t, "")
	if strings.Contains(fmt.Sprint(gOf[s].Chosen()), "documents") {
		t.Fatalf("Drive documents chosen on a fresh setup: %v", gOf[s].Chosen())
	}
	if sv, _ := service("documents"); !strings.Contains(sv.Why, "whole Google Drive, only if you choose it") {
		t.Errorf("its words do not say what it opens: %q", sv.Why)
	}
	off := true
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/google/drivemcp" {
			fmt.Fprint(w, `{}`)
			return
		}
		if off {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"code":403,"message":"Google Drive MCP API has not been used in project 123456789012 before or it is disabled. Enable it by visiting https://console.developers.google.com/apis/api/drivemcp.googleapis.com/overview?project=123456789012 then retry.","status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"SERVICE_DISABLED"}]}}`)
			return
		}
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`)
	}))
	defer g.Close()
	s.E.Google = g.URL + "/google"
	os.WriteFile(filepath.Join(dir, "google-token.json"), []byte(`{"client_id":"nina-id.apps.googleusercontent.com","client_secret":"nina-sec","refresh_token":"the-refresh","quota_project":"nina-tasks-2bd009"}`), 0o600)
	gs := gOf[s].on(s)
	if err := gs.Choose([]string{"documents"}); err != nil {
		t.Fatal(err)
	}
	if r := gs.googleAPIs(context.Background()); r.OK || !strings.Contains(r.Hint, "drivemcp.googleapis.com?project=nina-tasks-2bd009") {
		t.Fatalf("Drive's MCP API off: %+v", r)
	}
	off = false
	if r := gs.googleAPIs(context.Background()); !r.OK || !strings.Contains(r.Detail, "documents") {
		t.Fatalf("CONTROL Drive's MCP API on: %+v", r)
	}
}
