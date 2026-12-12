package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// a server answering as an event stream (as Home Assistant does), with a session
func TestStreamServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		if m["id"] == nil {
			w.WriteHeader(202)
			return
		}
		var res any
		switch m["method"] {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "s1")
			res = map[string]any{"protocolVersion": "2025-03-26"}
		case "tools/list":
			if r.Header.Get("Mcp-Session-Id") != "s1" {
				t.Error("no session")
			}
			res = map[string]any{"tools": []any{
				map[string]any{"name": "GetLiveContext", "description": "the home now", "inputSchema": map[string]any{"type": "object"}},
				map[string]any{"name": "HassTurnOn", "description": "on"}}}
		case "tools/call":
			p := m["params"].(map[string]any)
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": fmt.Sprint("called ", p["name"])}}}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": res})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
	}))
	defer srv.Close()
	dir := t.TempDir()
	tf := dir + "/tok"
	writeFile(t, tf, "tok\n")
	ctx := context.Background()
	c, err := Dial(ctx, Server{Name: "ha", URL: srv.URL, TokenFile: tf, Deny: []string{"HassTurnOn"}})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := c.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "ha_GetLiveContext" || tools[0].Domain != "home" {
		t.Fatalf("tools %+v", tools)
	}
	st, text := tools[0].Call(ctx, nil)
	if st != "done" || text != "called GetLiveContext" {
		t.Fatalf("%s %q", st, text)
	}
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A plugin's call held for the person's answer is pending, not a failure: the task said "Google Drive reported a
// failure, share it yourself" while her card asked the person (Pascal, 2026-12-11).
func TestACallHeldForThePersonIsPendingNotAFailure(t *testing.T) {
	for _, tc := range []struct{ text, status string }{
		{"google_doc_share: the server asks the person to confirm: Allow nina to use share_file? (Nina asks the person now)", "pending"},
		{"quota exceeded", "error"}, // CONTROL: a failure is still one
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var m map[string]any
			json.NewDecoder(r.Body).Decode(&m)
			if m["id"] == nil {
				w.WriteHeader(202)
				return
			}
			var res any
			switch m["method"] {
			case "initialize":
				res = map[string]any{"protocolVersion": "2025-03-26"}
			case "tools/list":
				res = map[string]any{"tools": []any{map[string]any{"name": "share", "description": "share"}}}
			case "tools/call":
				res = map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": tc.text}}}
			}
			b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": res})
			w.Header().Set("Content-Type", "application/json")
			w.Write(b)
		}))
		ctx := context.Background()
		c, err := Dial(ctx, Server{Name: "g", URL: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		tools, err := c.Tools(ctx)
		if err != nil || len(tools) != 1 {
			t.Fatal(tools, err)
		}
		st, text := tools[0].Call(ctx, nil)
		srv.Close()
		if st != tc.status || st == "pending" && (!strings.Contains(text, "waits for their answer") || strings.Contains(text, "failure")) {
			t.Fatalf("%q: %s %q", tc.text, st, text)
		}
	}
}

// A tool's own failure reaches the task in its words, so a call refused for its form is corrected, not retried blind
// (plagiator, the fake desk 2026-12-12: start "2027-03-12T11:30" took a local model three tries); a failure naming the
// host stays the plain sentence (d44a4b5). CONTROL: a host diagnostic, and an empty failure.
func TestAToolsOwnFailureReachesTheTaskInItsWords(t *testing.T) {
	for _, tc := range []struct{ text, has, not string }{
		{"google_calendar_add: start: YYYY-MM-DD HH:MM, not 2027-03-12T11:30", "start: YYYY-MM-DD HH:MM", ""},
		{"dial tcp 127.0.0.1:443: connection refused", "reported a failure", "127.0.0.1"},
		{"GET https://www.googleapis.com/x?access_token=abc: 403", "reported a failure", "access_token"},
		{"  ", "reported a failure", ""},
	} {
		got := toolRefused(tc.text)
		if !strings.Contains(got, tc.has) || tc.not != "" && strings.Contains(got, tc.not) {
			t.Errorf("%q: %q", tc.text, got)
		}
	}
}
