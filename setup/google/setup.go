package googlesetup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/setup"
	creds "github.com/nina-ai-dev/nina-live/signin"
)

// Service is one of the person's Google services she may be let use: by the account's sign-in (its scopes)
// or by an API key (YouTube's search, Gemini).
type Service struct {
	ID, Title, Why string
	Scopes         []string // the sign-in's permissions it needs
	APIs           []string // the APIs enabled in the project beyond what Google's personal setup enables
	Key            bool     // used with an API key
	Workspace      []string // its Google API, enabled in her tasks project by the cloud step (its quota the person's: PROTOTYPE s-5621d2ba)
	Off            string   // why it cannot be chosen yet ("": it can)
}

const auth = "https://www.googleapis.com/auth/"

// Services are the Google services her one Google integration offers (the user, 2026-11-28: one card for
// Google, its services by the person's choice). Personal mode's page enables the Workspace APIs; Photos,
// YouTube and Gemini are enabled by the step after it.
var Services = []Service{
	{ID: "calendar", Title: "Calendar", Why: "your calendars, your events and when you are free, and the events she adds",
		Scopes:    []string{auth + "calendar.events", auth + "calendar.calendarlist.readonly"}, // the list: which calendars there are (suggest_time needs no more than calendar.events)
		Workspace: []string{"calendar-json.googleapis.com", "calendarmcp.googleapis.com"}},     // her calls: Google's Calendar MCP server (package workspace)
	{ID: "tasks", Title: "Tasks", Why: "your lists and to-dos", Scopes: []string{auth + "tasks"},
		Workspace: []string{"tasks.googleapis.com", "tasksmcp.googleapis.com"}},
	{ID: "photos", Title: "Photos", Why: "her albums, and the photos you pick for her screen",
		Scopes: []string{auth + "photoslibrary.readonly.appcreateddata", auth + "photoslibrary.appendonly", auth + "photospicker.mediaitems.readonly"},
		APIs:   []string{"photoslibrary.googleapis.com", "photospicker.googleapis.com"}},
	{ID: "youtube", Title: "YouTube", Why: "videos found by search, on her screen", Key: true, APIs: []string{"youtube.googleapis.com"}},
	{ID: "gemini", Title: "Gemini", Why: "her tasks: what she thinks and answers with", Key: true, APIs: []string{"generativelanguage.googleapis.com"}},
	// her voice is optional (the maintainer, 2026-12-05): without it no voice project or key is made, and she starts with
	// her microphone off (nina-live: her tasks' key alone)
	{ID: "voice", Title: "Her voice (Gemini Live)", Why: "talking with her; optional: a project and key of its own, and without it you type to her", Key: true},
	// Gmail through Google's Gmail MCP server (package workspace: her search, reading and drafts; never sending): restricted
	// scopes, which Google allows an unverified app (under 100 users) behind its warning (the maintainer, 2026-12-05)
	{ID: "gmail", Title: "Gmail", Why: "your mail: she reads it and writes drafts, never sends (Google warns that Nina's app is not verified yet)",
		Scopes: []string{auth + "gmail.readonly", auth + "gmail.compose"}, Workspace: []string{"gmail.googleapis.com", "gmailmcp.googleapis.com"}},
	// her documents through Google's Drive and Docs MCP servers: found and read (drive.readonly: a restricted scope on the
	// whole Drive, behind the unverified app's warning; the maintainer, 2026-12-09); written, a Doc's text revised
	// (documents: any Google Doc), removed to the trash or shared only when she made it or the person opened it with her
	// (drive.file) (the maintainer, 2026-12-10: documents + drive.file, not the whole Drive's writing)
	// the person's explicit choice, never on by itself (the user, 2026-12-13: tested, but opening the whole Drive to her is
	// the person's to decide): its words say so.
	{ID: "documents", Title: "Drive documents", Why: "your whole Google Drive, only if you choose it: she can find and read every document in it, writes new ones and changes a Doc when you ask; removes or shares only the ones she made (Google warns that Nina's app is not verified yet)",
		Scopes:    []string{auth + "drive.readonly", auth + "documents", auth + "drive.file"},
		Workspace: []string{"drive.googleapis.com", "drivemcp.googleapis.com", "docs.googleapis.com", "docsmcp.googleapis.com"}},
	// whom to write to: her mail's and invites' people found in the person's contacts by name, never an address taken
	// from speech unchecked (the user, 2026-12-13: misheard invitees were invited). Google's People MCP server runs on the
	// People API itself (people.googleapis.com/mcp/v1, search_contacts: contacts.readonly); the people the person wrote
	// to and never saved are its otherContacts (contacts.other.readonly). Read only: she never changes a contact.
	{ID: "contacts", Title: "Contacts", Why: "whom to write to: she finds people in your contacts by name, so mail and invitations reach the right address; she never changes your contacts",
		Scopes: []string{auth + "contacts.readonly", auth + "contacts.other.readonly"}, Workspace: []string{"people.googleapis.com"}},
}

// Scopes are every service's permissions (nina-google-auth's sign-in: all of them).
var Scopes = func() []string {
	var out []string
	for _, sv := range Services {
		out = append(out, sv.Scopes...)
	}
	return out
}()

// Choose sets the services she may use (unknown ids or ones not offered yet: an error, nothing changed).
func (s *gs) Choose(ids []string) error {
	var out []string
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" {
			continue
		}
		sv, ok := service(id)
		if !ok {
			return fmt.Errorf("setup: no Google service %q", id)
		}
		if sv.Off != "" {
			return fmt.Errorf("setup: %s: %s", sv.Title, sv.Off)
		}
		out = append(out, id)
	}
	s.g.cmu.Lock()
	s.g.chosen = out
	file := s.g.choiceFile
	s.g.cmu.Unlock()
	if file != "" { // kept as the person's choice: a restart gives it back, whatever Google granted
		b, _ := json.Marshal(map[string]any{"services": out})
		if err := setup.WriteFile(file, append(b, '\n')); err != nil {
			return fmt.Errorf("setup: the services chosen could not be kept: %w", err)
		}
	}
	return nil
}

// choicePath: the person's choice beside her sign-in's file (google-token.json: google-token-services.json).
func choicePath(token string) string {
	return strings.TrimSuffix(token, filepath.Ext(token)) + "-services.json"
}

// readChoice: the person's choice kept at file, read once (a service no longer offered, or not yet, left out);
// none kept: the choice stays as it is (New's defaults). The file is where a choice made from now on is kept.
func (g *Google) readChoice(file string) {
	g.cmu.Lock()
	defer g.cmu.Unlock()
	if g.choiceFile != "" {
		return
	}
	g.choiceFile = file
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var kept struct {
		Services []string `json:"services"`
	}
	if json.Unmarshal(b, &kept) != nil || kept.Services == nil {
		log.Printf("google setup: %s unreadable: the defaults", file)
		return
	}
	var out []string
	for _, id := range kept.Services {
		if sv, ok := service(id); ok && sv.Off == "" {
			out = append(out, id)
		}
	}
	g.chosen = out
}

// Chosen: the services she may use.
func (s *gs) Chosen() []string {
	s.g.cmu.Lock()
	defer s.g.cmu.Unlock()
	return append([]string(nil), s.g.chosen...)
}

func service(id string) (Service, bool) {
	for _, sv := range Services {
		if sv.ID == id {
			return sv, true
		}
	}
	return Service{}, false
}

func (s *gs) chose(id string) bool {
	for _, c := range s.Chosen() {
		if c == id {
			return true
		}
	}
	return false
}

// scopes: the chosen services' permissions
func (s *gs) scopes() []string {
	var out []string
	for _, id := range s.Chosen() {
		sv, _ := service(id)
		out = append(out, sv.Scopes...)
	}
	return out
}

// needsSignIn: a sign-in for the chosen services, or for the cloud step (her keys made in the person's projects)
func (s *gs) needsSignIn() bool { return len(s.scopes()) > 0 || s.needsCloud() }

func (s *gs) servicesView() []map[string]any {
	var out []map[string]any
	var granted []string // nil: not signed in (nothing to say about what Google allowed)
	if t := s.store().Token(); t != nil && len(t.Scopes) > 0 {
		granted = t.Scopes
	}
	for _, sv := range Services {
		e := map[string]any{"id": sv.ID, "title": sv.Title, "why": sv.Why, "on": s.chose(sv.ID)}
		if lack := notGranted(granted, sv); s.chose(sv.ID) && granted != nil && len(lack) > 0 {
			// chosen, and Google's sign-in does not cover it (yet): still the person's choice, ticked, said so
			e["allowed"], e["why"] = false, sv.Why+" (chosen; not allowed yet: the sign-in lacks "+joinComma(lack)+": sign in again)"
		}
		if sv.ID == "gemini" && s.noGeminiKey() { // no key of hers yet: wanted (wantGemini), made by her
			e["on"], e["why"] = true, sv.Why+" (she needs it; I make its key in your own Google projects)"
		}
		if sv.Off != "" {
			e["off"] = sv.Off
		}
		out = append(out, e)
	}
	return out
}

// client is an OAuth client: Google Cloud's download (a Desktop app's "installed", a Web client's "web").
type client struct {
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	AuthURI      string   `json:"auth_uri"`
	TokenURI     string   `json:"token_uri"`
	Redirects    []string `json:"redirect_uris"`
	kind         string
}

func parseClient(b []byte) (client, error) {
	var cf struct {
		Installed *client `json:"installed"`
		Web       *client `json:"web"`
	}
	if err := json.Unmarshal(b, &cf); err != nil {
		return client{}, errors.New("that is not an OAuth client's JSON (Google Cloud's Download JSON)")
	}
	var c client
	switch {
	case cf.Web != nil:
		c, c.kind = *cf.Web, "web"
	case cf.Installed != nil:
		c, c.kind = *cf.Installed, "desktop"
	default:
		return client{}, errors.New("that JSON has no OAuth client in it (\"web\" or \"installed\")")
	}
	if c.ClientID == "" || c.ClientSecret == "" {
		return client{}, errors.New("that client has no id or no secret")
	}
	return c, nil
}

func (s *gs) redirect() string { return fmt.Sprintf("http://localhost:%d/", s.g.SignInPort) }

type signin struct {
	release                        func() // the app kept running while the person is in the browser (hold)
	url, redirect, state, verifier string
	asked                          []string // the scopes this sign-in asked for
	nina                           bool     // with Nina's own client (its refusal: the person's own client, the fallback)
	srv                            *http.Server
}

// identity: the account's address in the sign-in's id_token (asked with openid email)
var identity = []string{"openid", "email"}

// askScopes: what a sign-in asks for: every chosen scope, each time, and the account's address (Google's consent
// page then asks the person only for what is new). Not only the missing ones: an incremental sign-in's token was
// short of scopes granted before (live on Pascal, 2026-12-10: adding Drive documents lost Tasks and Photos, adding
// them back lost documents; Google's tokeninfo agreed), while a sign-in asking all kept all (pero, the same day).
func (s *gs) askScopes(c client) []string {
	want := append(s.scopes(), s.cloudScopes()...) // Google Cloud's while her keys are missing (cloud.go)
	return append(append([]string(nil), want...), identity...)
}

// startSignIn listens on the loopback port for Google's redirect and puts the sign-in's page on her
// screens (the person opens it in their own browser, on this machine: localhost).
func (s *gs) startSignIn(in *setup.Integration, n int) error {
	c, err := s.clientFor(in.Steps[n].ID)
	if err != nil {
		return errors.New("sign-in: " + err.Error() + " (the step before keeps it)")
	}
	s.stopSignIn()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.g.SignInPort))
	if err != nil {
		return fmt.Errorf("sign-in: port %d is busy (nina-google-auth running?): %w", s.g.SignInPort, err)
	}
	sb, vb := make([]byte, 16), make([]byte, 32)
	rand.Read(sb)
	rand.Read(vb)
	si := &signin{redirect: s.redirect(), state: hex.EncodeToString(sb), verifier: base64.RawURLEncoding.EncodeToString(vb), asked: s.askScopes(c),
		nina: in.Steps[n].ID == "signin"}
	sum := sha256.Sum256([]byte(si.verifier))
	auth := s.E.GoogleAuth
	if c.AuthURI != "" && s.E.GoogleAuth == setup.Google().GoogleAuth {
		auth = c.AuthURI
	}
	si.url = auth + "?" + setup.Query("client_id", c.ClientID, "redirect_uri", si.redirect, "response_type", "code",
		"scope", strings.Join(si.asked, " "), "access_type", "offline", "prompt", "select_account consent", "include_granted_scopes", "true",
		"state", si.state, "code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]), "code_challenge_method", "S256")
	si.srv = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.URL.Query().Get("state") != si.state {
			http.Error(w, "not this sign-in", 400)
			return
		}
		msg := s.signedIn(c, si, r.URL.Query())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, signedInPage(msg, r.UserAgent()))
		go func() { time.Sleep(500 * time.Millisecond); s.stopSignInOf(si) }() // this one: a sign-in again since is not its
	}), ReadHeaderTimeout: 10 * time.Second}
	si.release = hold("your Google sign-in, in the browser")
	s.g.mu.Lock()
	s.g.signin = si
	s.g.mu.Unlock()
	go si.srv.Serve(ln)
	go func() { // no sign-in within 15 minutes: closed
		time.Sleep(15 * time.Minute)
		s.g.mu.Lock()
		same := s.g.signin == si
		s.g.mu.Unlock()
		if same {
			s.stopSignIn()
			s.Notify()
		}
	}()
	s.Record("setup", map[string]any{"verb": "signin", "integration": in.ID, "step": in.Steps[n].ID})
	return nil
}

func (s *gs) stopSignIn() { s.stopSignInOf(nil) }

// stopSignInOf stops the sign-in under way if it is only (nil: whichever it is). A redirect's own stop, half a second
// later, names its sign-in: one started again since (the person pressing Sign in again at once, after a refusal) is
// left listening (nina-controller, 2026-12-10: TestNinasSignInRefused failed once so, its second redirect refused).
func (s *gs) stopSignInOf(only *signin) {
	s.g.mu.Lock()
	si := s.g.signin
	if only != nil && si != only {
		s.g.mu.Unlock()
		return
	}
	s.g.signin = nil
	s.g.mu.Unlock()
	if si != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		si.srv.Shutdown(ctx)
		cancel()
		if si.release != nil {
			si.release()
		}
	}
}

// signedIn: Google's redirect: the code exchanged for the refresh token, kept, and checked.
func (s *gs) signedIn(c client, si *signin, q url.Values) string {
	r := s.exchange(c, si, q)
	if !r.OK && unreachable(r) {
		// Google's token service not reachable from here now: on a phone, her app is in the background while the
		// browser shows Google's page, and Android may keep it off the network (the Pixel, 2026-11-28: "lookup
		// oauth2.googleapis.com: no such host"). The code stays good for minutes: tried again until she is back
		// in front (or the network is), and the page says to go back to her.
		s.Record("setup", map[string]any{"verb": "signed_in", "ok": false, "detail": "pending: " + r.Detail})
		s.Narrate("Almost done. Go back to Nina, and I finish the sign-in.")
		s.g.bg.Add(1)
		go func() { defer s.g.bg.Done(); s.retryExchange(c, si, q) }()
		return "Almost done: go back to Nina, she finishes the sign-in there."
	}
	return s.signedInWith(r)
}

// unreachable: the exchange failed for the network, not for Google's answer
func unreachable(r setup.Result) bool {
	return strings.HasPrefix(r.Detail, "Google's token service is not reachable")
}

// retryExchange tries the code again every RetryEvery for up to RetryFor, then says how it went.
func (s *gs) retryExchange(c client, si *signin, q url.Values) {
	defer hold("finishing your Google sign-in")()
	every, until := s.g.RetryEvery, time.Now().Add(s.g.RetryFor)
	if every <= 0 {
		every = 3 * time.Second
	}
	if s.g.RetryFor <= 0 {
		until = time.Now().Add(5 * time.Minute)
	}
	for {
		time.Sleep(every)
		r := s.exchange(c, si, q)
		if r.OK || !unreachable(r) || time.Now().After(until) {
			if !r.OK && unreachable(r) {
				r.Hint = "I could not reach Google to finish the sign-in. Check the network, then sign in again."
			}
			s.signedInWith(r)
			return
		}
	}
}

// signedInWith: a sign-in's outcome, on her screens, in her log and said. No restart: her Google plugin asks her
// token facility for an access token at each call, from this same sign-in (the user, 2026-12-09: only an API key
// restarts her).
func (s *gs) signedInWith(r setup.Result) string {
	s.StepResult("signin", r)
	s.Record("setup", map[string]any{"verb": "signed_in", "ok": r.OK, "detail": r.Detail})
	if r.OK {
		s.restatus() // her Google row: signed in now
	}
	s.Notify()
	if r.OK {
		if r.Say != "" {
			s.Narrate(r.Say)
		} else {
			s.Narrate("You are signed in, and your calendar, tasks and photos answer me. Come back to my settings and press Next.")
		}
		return "Signed in: " + r.Detail + "."
	}
	if r.Hint != "" {
		s.Narrate(r.Hint)
	}
	return "Not signed in: " + r.Detail + "."
}

func (s *gs) exchange(c client, si *signin, q url.Values) setup.Result {
	if e := q.Get("error"); e != "" {
		// no other way (the maintainer, 2026-12-05): Google's reason said plainly, the sign-in offered again
		return setup.Result{Detail: googleRefusal(e), Hint: "Google refused: " + googleRefusal(e) + ". Press Sign in again."}
	}
	tokenURL := s.E.GoogleToken
	if c.TokenURI != "" && s.E.GoogleToken == setup.Google().GoogleToken {
		tokenURL = c.TokenURI
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	form := url.Values{"code": {q.Get("code")}, "client_id": {c.ClientID}, "client_secret": {c.ClientSecret},
		"redirect_uri": {si.redirect}, "grant_type": {"authorization_code"}, "code_verifier": {si.verifier}}
	req, _ := http.NewRequestWithContext(ctx, "POST", tokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http().Do(req)
	if err != nil {
		return setup.Result{Detail: "Google's token service is not reachable: " + err.Error()}
	}
	defer resp.Body.Close()
	var t struct {
		Refresh string `json:"refresh_token"`
		Scope   string `json:"scope"`
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	json.NewDecoder(resp.Body).Decode(&t)
	if t.Refresh == "" {
		return setup.Result{Detail: fmt.Sprintf("no refresh token (%s %s)", t.Error, t.Desc), Hint: "Google gave no lasting sign-in. Start the sign-in again."}
	}
	// what Google says this token is granted, nothing more: an earlier grant added here claimed scopes the token
	// did not have (2026-12-10, see askScopes)
	granted := strings.Fields(t.Scope)
	old := s.store().Token()
	if lacking := s.lacking(granted, si.asked); len(lacking) > 0 {
		return setup.Result{Detail: "not allowed: " + joinComma(lacking),
			Hint: "Some boxes on Google's consent page were not ticked. Sign in again and tick all of them."}
	}
	nt := creds.Token{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RefreshToken: t.Refresh, Scopes: granted,
		Account: emailOf(t.IDToken), Granted: time.Now().UTC()}
	if nt.Account == "" && old != nil {
		nt.Account = old.Account
	}
	if old != nil && nt.Account == old.Account { // the person's project her calls count on: theirs still (the same account)
		nt.QuotaProject, nt.Projects = old.QuotaProject, old.Projects
	}
	if err := s.store().Save(nt); err != nil {
		return setup.Result{Detail: "signed in, but the token could not be kept: " + err.Error()}
	}
	return s.afterSignIn(ctx, si.nina, nt)
}

// notGranted: the service's scopes the grant lacks (short names).
func notGranted(granted []string, sv Service) []string {
	var out []string
	for _, sc := range sv.Scopes {
		if !contains(granted, sc) {
			out = append(out, strings.TrimPrefix(sc, "https://www.googleapis.com/auth/"))
		}
	}
	return out
}

// lacking: the chosen services' scopes, and Google Cloud's when asked, that the grant lacks (short names).
func (s *gs) lacking(granted, asked []string) []string {
	var lacking []string
	for _, sc := range s.scopes() {
		if !contains(granted, sc) {
			lacking = append(lacking, strings.TrimPrefix(sc, "https://www.googleapis.com/auth/"))
		}
	}
	if contains(asked, cloudPlatform) && !contains(granted, cloudPlatform) {
		lacking = append(lacking, "cloud-platform (Google Cloud: to make my keys in your projects)")
	}
	return lacking
}

func joinComma(l []string) string { return strings.Join(l, ", ") }

// afterSignIn: a sign-in kept (nt): her services checked, or, Nina's own client with no project of the person's yet,
// once the cloud step has made them.
func (s *gs) afterSignIn(ctx context.Context, nina bool, nt creds.Token) setup.Result {
	if nina && nt.QuotaProject == "" && s.keysMissing() {
		// Nina's own client, no project of the person's yet: her Calendar, Tasks and Photos are tried once the cloud
		// step has made the person's tasks project (their quota there, not on Nina's sign-in project's)
		d := "signed in"
		if nt.Account != "" {
			d += " as " + nt.Account
		}
		return setup.Result{OK: true, Detail: d + "; your services are checked once my projects are made",
			Say: "You are signed in. Come back to my settings and press Next: I make my projects and keys."}
	}
	return s.googleAPIs(ctx)
}

// checkGoogle: her sign-in (the credential's health: none, invalid_grant, a chosen service's scope missing),
// then each of Google's APIs she uses called with it.
func checkGoogle(ctx context.Context, s *gs, _ string) setup.Result {
	h := s.store().Health(ctx)
	switch h.State {
	case "none":
		return setup.Result{Detail: "not signed in yet"}
	case "invalid_grant":
		return setup.Result{Detail: h.Detail, Hint: "Google has ended that sign-in. Sign in again."}
	case "scope_missing":
		s.learnAccount(ctx)
		return setup.Result{Detail: h.Detail, Hint: "You chose a service the sign-in does not cover yet. Sign in again: I ask only for what is missing."}
	case "error":
		return setup.Result{Detail: h.Detail}
	}
	s.learnAccount(ctx)
	return s.googleAPIs(ctx)
}

// learnAccount: a sign-in kept without the account's address (made before she asked Google for it) learns it once,
// from the account's own calendar, so her screens say whose account it is (the user, 2026-12-10). Nothing said when
// it cannot (no calendar scope): her screens then say only "signed in", as before.
func (s *gs) learnAccount(ctx context.Context) {
	if t := s.store().Token(); t == nil || t.Account != "" {
		return
	}
	if who, err := s.client().PrimaryCalendar(ctx); err == nil && strings.Contains(who, "@") {
		if err := s.store().SetAccount(who); err != nil {
			log.Printf("google setup: the account's address not kept: %v", err)
		}
	}
}

// client: her Google client on her credential, at the setup's Google (a test's far end, else Google's own).
func (s *gs) client() *Client {
	g := FromSource(s.store())
	g.HTTP = s.http()
	if e := strings.TrimRight(s.E.Google, "/"); e != "" {
		g.CalendarURL, g.TasksURL, g.PhotosURL, g.PickerURL = e+"/calendar", e+"/tasks", e+"/photos", e+"/picker"
		g.GmailMCPURL = e + "/gmailmcp"
		g.PeopleMCPURL = e + "/peoplemcp"
		g.DriveMCPURL = e + "/drivemcp"
	}
	return g
}

// googleAPIs: Calendar, Tasks, Photos, Gmail's and People's MCP servers called with her credential (what each said), each a cheap
// read. Minutes
// after her projects were made or her sign-in (fresh), a service Google is still turning on (403 SERVICE_DISABLED, 404,
// her quota project not usable yet) is tried again three times (setup.Settle: 2 s, 5 s, 10 s), and said per service:
// ready, not ready yet, or refused (the maintainer, 2026-12-08: "3 times check if calendar and other available"). A
// service whose API is off in her project, once Google has settled (or after the retries), is said by name with the
// page that turns it on in the person's own project (the user, 2026-12-13: Gmail's MCP API off, a bare failure).
func (s *gs) googleAPIs(ctx context.Context) setup.Result {
	g := s.client()
	// her tasks project just made: its owner's permission to carry the calls' quota propagates for minutes (live,
	// 2026-12-05): a refused call waits a little, then goes on the sign-in client's quota, rather than failing her check
	g.QuotaWaits, g.Logf = s.g.QuotaWaits, log.Printf
	if g.QuotaWaits == nil {
		g.QuotaWaits = []time.Duration{time.Second, 2 * time.Second}
	}
	var ok, bad, off []string
	var parts []setup.Part
	waits := s.waits()
	try := func(id, title string, f func() error) {
		var err error
		tries := setup.Retry(ctx, s.Sleep, waits, func() bool { err = f(); return err != nil && Settling(err) })
		p := setup.Part{ID: id, Title: title, OK: err == nil, Tries: tries}
		if err != nil {
			m := err.Error()
			if len(m) > 120 {
				m = m[:120] + "…"
			}
			p.Later, p.Detail = Settling(err), m
			if t, api, project, isOff := APIOff(err); isOff && !s.fresh() { // settled: off, not still turning on
				p.Later, p.Detail = false, s.apiOffWords(title, t, api, project)
				off = append(off, p.Detail)
				m = p.Detail
			}
			bad = append(bad, id+" ("+m+")")
		} else {
			ok = append(ok, id)
		}
		parts = append(parts, p)
	}
	if _, err := s.store().AccessToken(ctx); err != nil { // the token's refresh tells first
		if errors.Is(err, creds.ErrInvalidGrant) {
			return setup.Result{Detail: err.Error(), Hint: "Google has ended that sign-in. Sign in again."}
		}
		return setup.Result{Detail: err.Error()}
	}
	if s.chose("calendar") {
		try("calendar", "Calendar", func() error { _, err := g.Events(ctx, "primary", 24*time.Hour, 1); return err })
	}
	if s.chose("tasks") {
		try("tasks", "Tasks", func() error { _, err := g.TaskLists(ctx); return err })
	}
	if s.chose("photos") {
		try("photos", "Photos", func() error { _, err := g.Albums(ctx); return err })
	}
	if s.chose("gmail") { // her Gmail calls go to Google's Gmail MCP server (the google-services module), on her project
		u := g.GmailMCPURL
		if u == "" {
			u = gmailMCPURL
		}
		try("gmail", "Gmail", func() error { return g.MCPOn(ctx, u) })
	}
	if s.chose("documents") { // her documents through Google's Drive MCP server, on her project
		u := g.DriveMCPURL
		if u == "" {
			u = driveMCPURL
		}
		try("documents", "Drive documents", func() error { return g.MCPOn(ctx, u) })
	}
	if s.chose("contacts") { // her contacts through Google's People MCP server, on her project
		u := g.PeopleMCPURL
		if u == "" {
			u = peopleMCPURL
		}
		try("contacts", "Contacts", func() error { return g.MCPOn(ctx, u) })
	}
	if len(bad) > 0 {
		r := setup.Result{Detail: "works: " + strings.Join(ok, ", ") + "; fails: " + strings.Join(bad, "; "), Parts: parts}
		r.Hint = "Some of Google's services refused me. Enable their APIs in the project, then check again."
		if later := laterTitles(parts); later != "" {
			r.Hint = "Google is still turning on " + later + " in your project. Wait a minute, then press Check."
		} else if len(off) > 0 {
			r.Hint = strings.Join(off, " ") + " Then press Check."
		}
		if len(ok) == 0 {
			r.Detail = "fails: " + strings.Join(bad, "; ")
		}
		return r
	}
	r := setup.Result{OK: true, Detail: "my Google account works: " + strings.Join(ok, ", "), Parts: parts}
	if t := s.store().Token(); t != nil && t.Account != "" {
		r.Detail = "my Google account (" + t.Account + ") works: " + strings.Join(ok, ", ")
	}
	return r
}

// apiOffWords: a service's API off, said by name with the page that turns it on in the person's own project (her
// setup's tasks project, where her calls count), else in the project Google named (a sign-in from before her projects:
// its calls count on the sign-in client's).
func (s *gs) apiOffWords(service, title, api, named string) string {
	project := named
	if t := s.store().Token(); t != nil && t.QuotaProject != "" {
		project = t.QuotaProject
	}
	if title == "" {
		title = service
	}
	w := title + " API is off in your Google Cloud project"
	if project != "" {
		w += " " + project
	}
	if api == "" {
		return w + ": turn it on in the console's API library."
	}
	link := "https://console.cloud.google.com/apis/library/" + api
	if project != "" {
		link += "?project=" + project
	}
	return w + ": turn it on at " + link + "."
}

// signOut: the sign-in revoked at Google, its file kept as .prev.
func (s *gs) signOut(ctx context.Context) error {
	err := s.store().SignOut(ctx)
	if errors.Is(err, creds.ErrNone) { // nothing to sign out of: nothing changed
		return errors.New("setup: not signed in to Google")
	}
	s.Record("setup", map[string]any{"verb": "signout", "integration": "google", "ok": err == nil})
	if err != nil && !strings.HasPrefix(err.Error(), "Google's revocation") {
		return err
	}
	s.SetStatus("google", setup.Result{Detail: "signed out (the old sign-in kept as google-token.json.prev)"})
	// no restart: her Google plugin's next call finds no sign-in (its token facility), its lines say so
	s.Narrate("I have signed out of your Google account. Your calendar, tasks and photos are no longer mine until you sign in again.")
	return err
}

// googleView: the sign-in as her screens show it (nothing secret)
func (s *gs) googleView() map[string]any {
	t := s.store().Token()
	v := map[string]any{"signed_in": t != nil}
	if t != nil {
		v["account"] = t.Account
		if !t.Granted.IsZero() {
			v["granted"] = t.Granted.Format(time.RFC3339)
		}
		var sc []string
		for _, x := range t.Scopes {
			if strings.HasPrefix(x, auth) {
				sc = append(sc, strings.TrimPrefix(x, auth))
			}
		}
		v["scopes"] = sc
		if ps := projectLinks(t.Account, t.Projects); len(ps) > 0 {
			v["projects"], v["projects_note"], v["pricing"] = ps, ProjectsNote, Pricing
		}
	}
	if _, err := os.Stat(setup.Expand(s.P.Google) + ".prev"); err == nil {
		v["prev"] = true
	}
	return v
}

// The person's own projects on her setup card and her settings' Google row (the user, 2026-12-18), for those who want a
// paid service: each project's billing and dashboard pages in Google Cloud, opened as the signed-in account. She never
// adds billing herself: the person does, there, if they want; nothing preselected, said once, here only. Pricing and
// data terms are Google's (Pricing): no claim of hers.
const (
	ProjectsNote = "Nina runs on Google's free tier. For faster answers and higher limits you can add billing to them in Google Cloud."
	Pricing      = "https://ai.google.dev/gemini-api/docs/pricing"
)

// projectLinks: the person's projects (role → id, as her setup keeps them), voice then tasks, each with its title and
// its pages in Google Cloud as account; none when no project is kept.
func projectLinks(account string, projects map[string]string) []map[string]string {
	titles := map[string]string{"voice": "Nina voice", "tasks": "Nina tasks"}
	var out []map[string]string
	for _, role := range []string{"voice", "tasks"} {
		id := projects[role]
		if id == "" {
			continue
		}
		q := url.Values{"project": {id}}
		if account != "" {
			q.Set("authuser", account)
		}
		out = append(out, map[string]string{"role": role, "title": titles[role], "id": id,
			"billing":   "https://console.cloud.google.com/billing/linkedaccount?" + q.Encode(),
			"dashboard": "https://console.cloud.google.com/home/dashboard?" + q.Encode()})
	}
	return out
}

// emailOf: the email claim of an id_token (from Google's token endpoint, over TLS: read, not verified)
func emailOf(idToken string) string {
	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c struct {
		Email string `json:"email"`
	}
	json.Unmarshal(b, &c)
	return c.Email
}

func contains(l []string, x string) bool {
	for _, y := range l {
		if y == x {
			return true
		}
	}
	return false
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// googleAct: the Google integration's own verbs (setup_services, setup_signout, setup_signin).
func googleAct(ctx context.Context, s *gs, verb, arg string) (bool, error) {
	switch verb {
	case "services": // the Google services she may use ("calendar,tasks,photos")
		if err := s.Choose(strings.Split(arg, ",")); err != nil {
			return true, err
		}
		s.Record("setup", map[string]any{"verb": "services", "integration": "google", "services": s.Chosen()})
		s.Recheck(ctx, "services")
		return true, nil
	case "signout": // Google's sign-in revoked, its file kept as .prev
		return true, s.signOut(ctx)
	case "signin": // Google's sign-in started: its page for the person's browser
		in, n, ok := s.Current()
		if !ok || in.Steps[n].Input != "signin" {
			return false, nil // not on a sign-in step: the engine says so
		}
		if in.Steps[n].ID == "signin" { // Nina's own: the phone's Google Play services first, when there
			s.g.mu.Lock()
			refused := s.g.playRefused
			s.g.mu.Unlock()
			if p := platformAvailable(); p != nil && s.useNina() && !refused {
				s.stopSignIn()
				s.g.mu.Lock()
				already := s.g.playing
				s.g.playing = true
				s.g.mu.Unlock()
				if !already {
					s.Record("setup", map[string]any{"verb": "signin", "integration": in.ID, "step": in.Steps[n].ID, "via": "android-play"})
					go s.platformSignIn(p, in, n)
				}
				return true, nil
			}
		}
		return true, s.startSignIn(in, n)
	}
	return false, nil
}

// googleViewOf: what the Google integration adds to the setup's view (under the setup's lock).
func googleViewOf(s *gs, v map[string]any) {
	v["google_services"] = s.servicesView()
	v["google"] = s.googleView()
	if l, ok := v["integrations"].([]map[string]any); ok { // her Google row: what was chosen, not every service offered
		for _, e := range l {
			if e["id"] == "google" {
				e["why"] = s.chosenSummary()
			}
		}
	}
}

// signinExtra: the sign-in step's page (under the setup's lock).

func signinExtra(s *gs, a map[string]any) {
	s.g.mu.Lock() // the sign-ins' goroutines set them
	defer s.g.mu.Unlock()
	if s.g.signin != nil {
		a["signin"] = map[string]any{"url": s.g.signin.url, "redirect": s.g.signin.redirect}
	} else if s.g.playing {
		a["signin"] = map[string]any{"via": creds.SourcePlay, "waiting": true} // Google's screens over her app
	}
}

// signedInPage is the loopback's answer in the person's browser. On Android, with the app's return address set
// (SetReturnURL), it brings her app back after a moment, a "Back to Nina" button if the browser does not; elsewhere
// (a desktop) the tab can be closed.
func signedInPage(msg, userAgent string) string {
	head := "<!doctype html><meta name=viewport content='width=device-width'><body style='font:18px system-ui;padding:2em'>" + htmlEscape(msg)
	if u := returnURL(); u != "" && strings.Contains(userAgent, "Android") {
		return head + fmt.Sprintf("<p><a id=back href=\"%s\" style='display:inline-block;padding:.8em 1.4em;border-radius:.6em;background:#1a73e8;color:#fff;text-decoration:none'>Back to Nina</a>"+
			"<script>setTimeout(function(){location.href=%q},800)</script></body>", htmlEscape(u), u)
	}
	return head + "<p>You can close this tab: Nina goes on.</body>"
}
