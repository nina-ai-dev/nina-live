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
