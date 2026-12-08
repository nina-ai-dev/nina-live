package nina

import (
	"context"
	"errors"
	"time"

	fmobile "github.com/nina-ai-dev/fsttm-live/pkg/mobile"
	googlesetup "github.com/nina-ai-dev/nina-live/setup/google"
	creds "github.com/nina-ai-dev/nina-live/signin"
	"github.com/nina-ai-dev/nina-live/wasmplug"

	"github.com/nina-ai-dev/nina-live/mobile/playauth"
)

// Google's sign-in through Google Play services (PROTOTYPE; nina/playauth): the app's actions ask, and the app answers
// here. Her Google sign-in (Nina's own, setup/google's SetPlatformAuth; the same Store gives the google-services
// module its access tokens) asks playauth for the token when it is Available, and keeps its browser sign-in
// otherwise; her Google calls renew it silently.
func init() {
	playauth.Act = fmobile.Act
	googlesetup.SetPlatformAuth(playAuth{})
	// the browser's sign-in (no Play services, or it failed) ends on the loopback's page: it opens her app again
	// (AndroidManifest.xml's nina-pocket://signed-in; Chrome's intent: form, which it opens without asking first)
	googlesetup.SetReturnURL("intent://signed-in#Intent;scheme=nina-pocket;package=live.nina.pocket;end")
	// the app kept running while her setup works out of its sight (the browser, Google's screens, her projects made):
	// SetupService, a foreground service "Nina is setting up" (the maintainer, 2026-12-05: the Pixel froze the app)
	googlesetup.SetBusy(func(on bool, why string) { fmobile.Act("app.busy", map[string]any{"on": on, "why": why}) })
	// and for a plugin waiting on the person in another app (host "keep running": WhatsApp's link typed in WhatsApp)
	wasmplug.KeepRunning = googlesetup.Hold
	// and online for as long as a channel is linked (host "stay running": WhatsApp): OnlineService, "Nina is online"
	wasmplug.StayRunning = func(on bool, why string) { fmobile.Act("app.online", map[string]any{"on": on, "why": why}) }
}

// GoogleAuthorized is the app's answer to the authorization id (PlayAuth.java: Nina.googleAuthorized): the token
// and its scopes, or why not, as JSON. It returns at once.
func GoogleAuthorized(id, result string) { playauth.Deliver(id, result) }

// playAuth is playauth as her sign-in's signin.Platform.
type playAuth struct{}

func (playAuth) Available() bool { return playauth.Available() }

func (playAuth) Authorize(ctx context.Context, scopes []string, interactive bool, account string) (string, []string, string, int, error) {
	g, err := playauth.Authorize(ctx, scopes, playauth.Options{Interactive: interactive, Account: account})
	if err != nil {
		var e *playauth.Error
		if errors.As(err, &e) {
			return "", nil, "", 0, &creds.PlatformError{Code: e.Code, Msg: e.Msg}
		}
		return "", nil, "", 0, err // the context's end: "failed" to the plugin
	}
	expiresIn := 0 // playauth's Expiry already has its margin: the plugin's own then (50 minutes less 5)
	if d := int(g.Expiry.Sub(time.Now()).Seconds()); d > 0 {
		expiresIn = d
	}
	return g.AccessToken, g.Scopes, g.Account, expiresIn, nil
}

func (playAuth) Clear(token string) error { return playauth.Clear(token) }
