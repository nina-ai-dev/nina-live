// Package playauth is Google's sign-in through Google Play services on the phone (PROTOTYPE): the app's
// AuthorizationClient (nina-pocket src-play/PlayAuth.java) shows Android's own account sheet and Google's consent for
// Nina's Android OAuth client (matched by the package live.nina.pocket and the release key's certificate: no client id
// or secret in the APK) and gives an access token for the scopes asked. No refresh token (that needs a server auth
// code and a Web client's secret): once the person has consented, a silent authorization (Interactive false) gives a
// new access token without any screen, which Source does when its token is near its end.
//
// Without Google Play services (the Fire, the arm32 flavor, the legacy build) Available is false and every
// Authorize is ErrUnavailable: her Google setup keeps its browser sign-in (the loopback flow).
//
// The bridge: Go asks with the app's actions (fsttm-live mobile.Act: google.available, google.authorize,
// google.clear); the app answers an authorization later through Nina's package (nina.GoogleAuthorized → Deliver).
package playauth

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// Act is the app's actions (fsttm-live's mobile.Act; Nina's package sets it; tests a fake's).
var Act func(kind string, args map[string]any) (map[string]any, error)

// Grant is what Google gave: an access token, the scopes it allows, the account's address (when the email scope was
// asked), and when it should be renewed.
type Grant struct {
	AccessToken string
	Scopes      []string
	Account     string
	Expiry      time.Time
}

// Error is an authorization that did not give a token. Code: "unavailable" (no Google Play services: use the
// browser), "consent_required" (a silent authorization that needs the person: ask with Interactive), "canceled" (the
// person closed Google's screen), "failed" (anything else; Msg says).
type Error struct{ Code, Msg string }

func (e *Error) Error() string { return "Google Play services' sign-in: " + e.Code + ": " + e.Msg }

// ErrUnavailable: no Google Play services here (errors.Is matches any Error with Code "unavailable").
var ErrUnavailable = &Error{Code: "unavailable", Msg: "no Google Play services"}

func (e *Error) Is(t error) bool { o, ok := t.(*Error); return ok && o.Code == e.Code }

// Lifetime is assumed for a token when Google does not say (its access tokens last an hour; Play services may hand
// back a cached one, so Source forgets the old token before asking for a new one).
var Lifetime = 50 * time.Minute

// Available: the app has Google Play services' sign-in on this device.
func Available() bool {
	if Act == nil {
		return false
	}
	out, err := Act("google.available", nil)
	if err != nil {
		return false
	}
	ok, _ := out["available"].(bool)
	return ok
}

// Options of an authorization: Interactive lets Google show its account sheet and consent (the person in front, her
// setup); without it only a grant the person already gave answers. Account: the address signed in before (no
// account picker; "": Google asks which, when there are several).
type Options struct {
	Interactive bool
	Account     string
}

var (
	mu      sync.Mutex
	waiting = map[string]chan string{}
	next    int
	now     = time.Now
)

// Authorize asks the app for an access token for scopes (e.g. cloud-platform during her setup, plus the Workspace
// scopes chosen; "email" gives the account's address). It waits for the person on Google's screens until ctx ends.
func Authorize(ctx context.Context, scopes []string, o Options) (Grant, error) {
	if Act == nil {
		return Grant{}, ErrUnavailable
	}
	mu.Lock()
	next++
	id := strconv.Itoa(next)
	ch := make(chan string, 1)
	waiting[id] = ch
	mu.Unlock()
	defer func() { mu.Lock(); delete(waiting, id); mu.Unlock() }()
	args := map[string]any{"id": id, "scopes": scopes, "interactive": o.Interactive}
	if o.Account != "" {
		args["account"] = o.Account
	}
	out, err := Act("google.authorize", args)
	if err != nil {
		return Grant{}, asError(out, err)
	}
	select {
	case r := <-ch:
		return parse(r)
	case <-ctx.Done():
		return Grant{}, ctx.Err()
	}
}

// Deliver is the app's answer to the authorization id (nina.GoogleAuthorized): it returns at once.
func Deliver(id, result string) {
	mu.Lock()
	ch := waiting[id]
	mu.Unlock()
	if ch != nil {
		select {
		case ch <- result:
		default:
		}
	}
}

// Clear makes Google Play services forget an access token (expired, or refused by an API): the next Authorize gets a
// new one.
func Clear(token string) error {
	if Act == nil {
		return ErrUnavailable
	}
	out, err := Act("google.clear", map[string]any{"token": token})
	if err != nil {
		return asError(out, err)
	}
	return nil
}

func asError(out map[string]any, err error) error {
	if c, _ := out["code"].(string); c != "" {
		m, _ := out["error"].(string)
		return &Error{Code: c, Msg: m}
	}
	return &Error{Code: "failed", Msg: err.Error()}
}

func parse(r string) (Grant, error) {
	var a struct {
		Status    string   `json:"status"`
		Code      string   `json:"code"`
		Error     string   `json:"error"`
		Token     string   `json:"access_token"`
		Scopes    []string `json:"scopes"`
		Account   string   `json:"account"`
		ExpiresIn string   `json:"expires_in"`
	}
	if err := json.Unmarshal([]byte(r), &a); err != nil {
		return Grant{}, &Error{Code: "failed", Msg: fmt.Sprintf("the app's answer: %v", err)}
	}
	if a.Status != "done" || a.Token == "" {
		if a.Code == "" {
			a.Code = "failed"
		}
		return Grant{}, &Error{Code: a.Code, Msg: a.Error}
	}
	life := Lifetime
	if s, err := strconv.Atoi(a.ExpiresIn); err == nil && s > 120 {
		life = time.Duration(s-60) * time.Second
	}
	return Grant{AccessToken: a.Token, Scopes: a.Scopes, Account: a.Account, Expiry: now().Add(life)}, nil
}

// Source is an access token kept fresh for her Google calls: the grant from her setup's interactive Authorize, then
// silent ones when it is near its end (the old token cleared first: Play services would hand it back).
type Source struct {
	Scopes  []string
	Account string

	mu sync.Mutex
	g  Grant
}

// NewSource starts from a grant (her setup's).
func NewSource(g Grant, scopes []string) *Source {
	return &Source{Scopes: scopes, Account: g.Account, g: g}
}

// AccessToken is a valid access token (creds.Store's AccessToken's shape), renewed silently when near its end; an
// Error with Code "consent_required" means the person must sign in again (her setup).
func (s *Source) AccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.g.AccessToken != "" && now().Before(s.g.Expiry) {
		return s.g.AccessToken, nil
	}
	if s.g.AccessToken != "" {
		Clear(s.g.AccessToken) // best effort: a cached token would come back
	}
	g, err := Authorize(ctx, s.Scopes, Options{Account: s.Account})
	if err != nil {
		return "", err
	}
	if g.Account == "" {
		g.Account = s.Account
	}
	s.g, s.Account = g, g.Account
	return g.AccessToken, nil
}

// Refused: an API answered 401 to the token: it is forgotten, and the next AccessToken asks for a new one.
func (s *Source) Refused() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.g.Expiry = time.Time{}
}
