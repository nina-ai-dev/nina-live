package app

// Her Google sign-in is Nina's own (docs/design/plugin-unification.md; the maintainer, 2026-12-08: the OAuth token
// store host-side, refresh tokens in Nina, never in a module). Her guided setup's Google card (setup/google: the
// services chosen, the sign-in with Nina's own client or the phone's Google Play services, her keys made in the
// person's projects) keeps it in one Store, and the google-services module asks Nina for its access tokens (wasmplug's
// token facility), never reading the file. The card was nina-google-plugin binding/'s, linked into each binary; a
// binary that still links that binding (it registers google-services) keeps its own card, and Nina's is not added.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/setup"
	googlesetup "github.com/nina-ai-dev/nina-live/setup/google"
	"github.com/nina-ai-dev/nina-live/signin"
)

var (
	googleMu sync.Mutex
	// ninaGoogle is her Google sign-in's setup state (one per process, as the linked binding's registered plugin was)
	ninaGoogle = googlesetup.New()
)

// GoogleSignIn is the Store Nina's Google sign-in is in for c: the google-services plugin's data folder's
// google-token.json when there is one (plugins-data/google-services/, beside her log: where a module's sign-in file
// was put, nina-google-auth's), else her config's services.google.token (default ~/.config/nina/google-token.json,
// her setup's). The same Store as her setup's Google card; the phone's own sign-in (googlesetup.SetPlatformAuth) set on
// it when registered; the SITL's fake Google (services.google.endpoint) its token service.
func GoogleSignIn(c Config) *signin.Store {
	path := expand(firstOf(c.Services.Google.Token, "~/.config/nina/google-token.json"))
	if own := filepath.Join(filepath.Dir(expand(c.Log)), "plugins-data", googlesetup.Name, "google-token.json"); fileExists(own) {
		path = own
	}
	googleMu.Lock()
	defer googleMu.Unlock()
	st := ninaGoogle.Creds()
	if st == nil || st.Path != path {
		st = signin.Open(path)
		if e := c.Services.Google.Endpoint; e != "" {
			e = strings.TrimRight(e, "/")
			st.TokenURL, st.RevokeURL = e+"/token", e+"/revoke"
		}
		ninaGoogle.UseCreds(st)
	}
	if st.Platform == nil {
		st.Platform = googlesetup.RegisteredPlatform()
	}
	return st
}

// googleCard is her setup's Google card where it is hers to show: the google-services plugin among her plugins (listed
// or installed, and admitted), and no linked plugin of that name giving its own card.
func googleCard(c Config, listed []Plugin, active []registry.Active) []setup.Integration {
	for _, a := range active {
		if a.Name() != googlesetup.Name {
			continue
		}
		if _, ok := a.Plugin.(registry.Integrations); ok {
			return nil
		}
		if _, ok := a.Plugin.(registry.EnvIntegrations); ok {
			return nil
		}
	}
	for _, p := range listed {
		if p.Name == googlesetup.Name {
			GoogleSignIn(c) // her card's credential is the one the module's tokens come from
			return ninaGoogle.Integrations()
		}
	}
	return nil
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
