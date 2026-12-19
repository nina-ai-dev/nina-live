package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Gemini's model list takes the invented key alone, as her setup's key check reads it (R4's first run with no key).
// CONTROLS: another key, and none, are refused with Google's 400.
func TestTheInventedGeminiKeyAloneIsTaken(t *testing.T) {
	ask := func(key string) (int, string) {
		r := httptest.NewRequest("GET", "/v1beta/models?pageSize=1", nil)
		if key != "" {
			r.Header.Set("x-goog-api-key", key)
		}
		w := httptest.NewRecorder()
		geminiModels(w, r)
		return w.Code, w.Body.String()
	}
	if code, b := ask(InventedKey); code != http.StatusOK || !strings.Contains(b, `"models"`) {
		t.Fatalf("the invented key: %d %s", code, b)
	}
	for _, k := range []string{"not-the-invented-key", ""} {
		if code, b := ask(k); code != http.StatusBadRequest || !strings.Contains(b, "API key not valid") {
			t.Fatalf("CONTROL %q: %d %s", k, code, b)
		}
	}
}

// The search plugin's stand-in reads SearXNG's JSON from /search: results that name the query, and the query in its log.
// CONTROLS: no q, and another format, are refused with 400.
func TestSearchAnswersSearXNGsJSONNamingTheQuery(t *testing.T) {
	ask := func(u string) (int, string) {
		w := httptest.NewRecorder()
		searx(w, httptest.NewRequest("GET", u, nil))
		return w.Code, w.Body.String()
	}
	code, b := ask("/search?format=json&q=what+is+a+heat+pump")
	if code != http.StatusOK || !strings.Contains(b, `"results":[{"title":"what is a heat pump (invented result 1)"`) || !strings.Contains(b, `"url":"https://`) {
		t.Fatalf("a query: %d %s", code, b)
	}
	mu.Lock()
	logged := strings.Join(seen, "\n")
	mu.Unlock()
	if !strings.Contains(logged, "/search what is a heat pump") {
		t.Fatalf("its query not in the log: %q", logged)
	}
	for _, u := range []string{"/search?format=json", "/search?q=x"} {
		if code, b := ask(u); code != http.StatusBadRequest {
			t.Fatalf("CONTROL %s: %d %s", u, code, b)
		}
	}
}

// The station's stream is named at the address the directory was asked on: an emulator's phone asks at 10.0.2.2 (this
// machine's 127.0.0.1 there). CONTROL: asked with no Host, at fakeweb's own listen address.
func TestTheStationsStreamIsNamedWhereItWasAsked(t *testing.T) {
	ask := func(host string) string {
		r := httptest.NewRequest("GET", "/json/stations/search?name=Invented%20FM", nil)
		r.Host = host
		w := httptest.NewRecorder()
		stations("127.0.0.1:18895")(w, r)
		return w.Body.String()
	}
	if b := ask("10.0.2.2:18895"); !strings.Contains(b, `"url_resolved":"http://10.0.2.2:18895/invented.wav"`) {
		t.Fatalf("asked at 10.0.2.2: %s", b)
	}
	if b := ask(""); !strings.Contains(b, `"url_resolved":"http://127.0.0.1:18895/invented.wav"`) {
		t.Fatalf("CONTROL no Host: %s", b)
	}
}
