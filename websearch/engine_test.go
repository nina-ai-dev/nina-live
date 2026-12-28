package websearch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Her search plugin answers first, in SearXNG's shape; failing, SearXNG does; neither, the error says both.
func TestHerSearchPluginFirst(t *testing.T) {
	asked := 0
	sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Write([]byte(`{"results":[{"title":"From SearXNG","url":"https://searx.example/a","content":"its text"}]}`))
	}))
	defer sx.Close()
	plugin := func(ctx context.Context, q string) ([]byte, error) {
		return []byte(`{"query":"` + q + `","results":[{"title":"Heat pump","url":"https://www.wiki.example/Heat_pump","content":"moves  heat","publishedDate":"2026-11-02T00:00:00"}]}`), nil
	}
	s := &Searcher{Engine: plugin, SearXNG: sx.URL, Daily: 10, Now: func() float64 { return 1.8e9 }}
	text, err := s.Search(context.Background(), "heat pump")
	if err != nil || !strings.Contains(text, "1. Heat pump: moves heat (wiki.example, 2026-11-02) page: https://www.wiki.example/Heat_pump") || asked != 0 {
		t.Fatalf("the plugin's answer: %v %q (SearXNG asked %d)", err, text, asked)
	}
	s.Engine = func(context.Context, string) ([]byte, error) { return nil, errors.New("search is not running") }
	if text, err = s.Search(context.Background(), "x"); err != nil || !strings.Contains(text, "From SearXNG") || asked != 1 {
		t.Errorf("the plugin down, SearXNG: %v %q", err, text)
	}
	// CONTROL: an answer without results is no answer; nothing else to ask: both said
	s.Engine = func(context.Context, string) ([]byte, error) { return []byte(`{"results":[]}`), nil }
	s.SearXNG = ""
	if _, err = s.Search(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "her search plugin: no results") {
		t.Errorf("CONTROL: no results: %v", err)
	}
}
