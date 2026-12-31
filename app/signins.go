package app

// Sign-ins Nina holds for her plugins (docs/design/plugin-unification.md; wasmplug's token facility): an OAuth
// service's refresh token, its client's secret and a phone's own sign-in stay here; a module whose plugin.yaml names
// the sign-in (module: signin: [google]) gets access tokens only. Each sign-in is a source registered by name.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/nina-ai-dev/nina-live/setup"
)

// AccessSource is a sign-in's access tokens: refreshed by the source as they near their end; Forget drops the one it
// holds (the service refused it: the next is new).
type AccessSource interface {
	AccessToken(ctx context.Context) (string, error)
	ForgetAccess()
}

var (
	signInMu sync.Mutex
	signIns  = map[string]AccessSource{}
)

// UseSignIn registers a sign-in under name ("google"); nil removes it.
func UseSignIn(name string, s AccessSource) {
	signInMu.Lock()
	defer signInMu.Unlock()
	if s == nil {
		delete(signIns, name)
		return
	}
	signIns[name] = s
}

// signInProject is the project a sign-in's calls count on (its source's QuotaProject: the Google sign-in's, her setup's
// tasks project), "" none known: a module names it as x-goog-user-project (the token facility's `NAME project`).
func signInProject(name string) string {
	signInMu.Lock()
	s := signIns[name]
	signInMu.Unlock()
	if q, ok := s.(interface{ QuotaProject() string }); ok {
		return q.QuotaProject()
	}
	return ""
}

// signInToken is a module's token facility: an access token of the sign-in name (renew: a new one, the last refused).
func signInToken(ctx context.Context, name string, renew bool) (string, error) {
	signInMu.Lock()
	s := signIns[name]
	signInMu.Unlock()
	if s == nil {
		return "", fmt.Errorf("Nina holds no %s sign-in here (her setup signs in)", name)
	}
	if renew {
		s.ForgetAccess()
	}
	return s.AccessToken(ctx)
}

// geminiSignIn is her Gemini API key as a sign-in (token facility `gemini`): a module that names it gets the key,
// read from her key files at each ask (the first with one), so a key her setup writes later is taken; and her tasks'
// models in order (`gemini models`: her tasks' model, then their fallbacks), tried in turn by a module whose ask one
// refuses (the camera's still told in words).
type geminiSignIn struct{ files, models []string }

func (g geminiSignIn) AccessToken(context.Context) (string, error) {
	for _, f := range g.files {
		if f == "" {
			continue
		}
		if k := setup.ReadKey(f); k != "" {
			return k, nil
		}
	}
	return "", errors.New("no Gemini key yet (her setup makes one)")
}

func (geminiSignIn) ForgetAccess() {}

func (g geminiSignIn) Models() []string { return g.models }

// signInModels: a sign-in's models in order, comma-separated ("" none: the token facility's `NAME models`).
func signInModels(name string) string {
	signInMu.Lock()
	s := signIns[name]
	signInMu.Unlock()
	if m, ok := s.(interface{ Models() []string }); ok {
		return strings.Join(m.Models(), ",")
	}
	return ""
}
