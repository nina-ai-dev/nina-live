package websearch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Gemini's grounding sends the key in x-goog-api-key: its client follows no redirect.
func TestTheGroundingsClientFollowsNoRedirect(t *testing.T) {
	s, err := New(context.Background(), "", "made-up-key", []string{"m"}, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hc := s.Client.ClientConfig().HTTPClient
	if hc == nil {
		t.Fatal("the grounding's client is genai's default, which follows redirects")
	}
	other := 0
	o := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { other++ }))
	defer o.Close()
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, o.URL, 307) }))
	defer f.Close()
	req, _ := http.NewRequest("POST", f.URL, nil)
	req.Header.Set("x-goog-api-key", "made-up-key")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if other != 0 || resp.StatusCode != 307 {
		t.Errorf("followed: other host called %d times, status %d", other, resp.StatusCode)
	}
}
