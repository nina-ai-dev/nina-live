package setup

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The check of the Gemini key follows no redirect: Go would send x-goog-api-key on to the other host (as in the
// narration, claudia's review). A check with no such key (Home Assistant's) may be redirected, as before.
func TestTheGeminiKeyIsNotRedirected(t *testing.T) {
	const key = "made-up-gemini-key"
	for _, code := range []int{301, 302, 303, 307, 308} {
		var mu sync.Mutex
		var got []string
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			got = append(got, "key="+r.Header.Get("x-goog-api-key"))
			mu.Unlock()
			io.WriteString(w, `{"models":[{"name":"models/x"}]}`)
		}))
		to := strings.Replace(other.URL, "127.0.0.1", "localhost", 1) + "/THE-OTHER-PLACE"
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, code) }))
		s := New(Paths{Gemini: filepath.Join(t.TempDir(), "none")})
		s.E = Endpoints{Gemini: first.URL}
		r := checkGemini(context.Background(), s, key)
		mu.Lock()
		if len(got) != 0 {
			t.Errorf("%d: the other host was called: %q", code, got)
		}
		mu.Unlock()
		if r.OK || strings.Contains(r.Detail+r.Hint, key) || strings.Contains(r.Detail+r.Hint, "THE-OTHER-PLACE") {
			t.Errorf("%d: %+v", code, r)
		}
		if st, _, err := s.get(context.Background(), first.URL, nil); err != nil || st != 200 {
			t.Errorf("CONTROL, %d: with no key it is not followed: %d %v", code, st, err)
		}
		first.Close()
		other.Close()
	}
}
