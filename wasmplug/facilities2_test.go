package wasmplug

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The Google module's facilities: a tool on another MCP server through her client (a session opened once and kept;
// the stateless form with its declaration and headers, no session; the module's Authorization passed on; a question
// for the person said as one), its own files in its data folder, a photo relayed from one service to another through
// Nina, and her local clock. CONTROLS: a file name reaching outside its folder is refused; a relay whose source fails
// sends nothing on.
func TestTheGoogleModulesFacilities(t *testing.T) {
	wasm := guest(t)
	var mu sync.Mutex
	var seen []string
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string          `json:"name"`
				Args json.RawMessage `json:"arguments"`
				Meta map[string]any  `json:"_meta"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		mu.Lock()
		seen = append(seen, q.Method+" "+q.Params.Name+" auth="+r.Header.Get("Authorization")+" sid="+r.Header.Get("Mcp-Session-Id")+
			" mcp-name="+r.Header.Get("Mcp-Name")+" meta="+strings.Join(keysOf(q.Params.Meta), ","))
		mu.Unlock()
		if len(q.ID) == 0 {
			w.WriteHeader(202)
			return
		}
		var res any
		switch {
		case q.Method == "initialize":
			w.Header().Set("Mcp-Session-Id", "s1")
			res = map[string]any{"protocolVersion": "2025-03-26"}
		case q.Params.Name == "ask":
			res = map[string]any{"resultType": "input_required", "inputRequests": map[string]any{"ok": map[string]any{"params": map[string]any{
				"message": "Allow nina?", "requestedSchema": map[string]any{"properties": map[string]any{"ok": map[string]any{"title": "Allow nina to use ask?"}}}}}}}
		default:
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "{}"}},
				"structuredContent": map[string]any{"tool": q.Params.Name, "args": q.Params.Args}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	defer mcp.Close()
	var got []byte
	photo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/photo":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("JPEGBYTES"))
		case "/gone":
			http.Error(w, "expired", 403)
		case "/upload":
			got, _ = io.ReadAll(r.Body)
			w.Write([]byte("upload-token-" + r.Header.Get("X-Goog-Upload-File-Name") + "-" + r.Header.Get("Content-Type")))
		}
	}))
	defer photo.Close()
	data := t.TempDir()
	at := time.Date(2026, 12, 5, 16, 30, 0, 0, time.FixedZone("EET", 2*3600))
	p, err := Load(context.Background(), wasm, Config{Name: "guest", Data: data, Tick: -1, Now: func() time.Time { return at }})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(context.Background())

	a := tool(t, p, "mcp", `{"url":"`+mcp.URL+`","tool":"list_events"}`)
	b := tool(t, p, "mcp", `{"url":"`+mcp.URL+`","tool":"list_tasks"}`)
	if a != `{"args":{"q":"x"},"tool":"list_events"}` || !strings.Contains(b, "list_tasks") {
		t.Errorf("session calls: %s / %s", a, b)
	}
	s := tool(t, p, "mcp", `{"url":"`+mcp.URL+`/gmail","tool":"search_threads","stateless":true}`)
	if !strings.Contains(s, "search_threads") {
		t.Errorf("stateless call: %s", s)
	}
	if q := tool(t, p, "mcp", `{"url":"`+mcp.URL+`/gmail","tool":"ask","stateless":true}`); !strings.Contains(q, "error: mcp: ") || !strings.Contains(q, "Allow nina to use ask?") {
		t.Errorf("a question for the person: %s", q)
	}
	mu.Lock()
	all := strings.Join(seen, "\n")
	mu.Unlock()
	if strings.Count(all, "initialize ") != 1 || !strings.Contains(all, "tools/call list_tasks auth=Bearer tok sid=s1") ||
		!strings.Contains(all, "tools/call search_threads auth=Bearer tok sid= mcp-name=search_threads meta=io.modelcontextprotocol/clientCapabilities") {
		t.Errorf("the servers saw:\n%s", all)
	}

	if g := tool(t, p, "data", `{"name":"google-token.json","text":"{\"refresh_token\":\"r\"}"}`); g != `{"refresh_token":"r"}` {
		t.Errorf("its file: %q", g)
	}
	if fi, err := os.Stat(filepath.Join(data, "google-token.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("kept as: %v %v", fi, err)
	}
	if g := tool(t, p, "data", `{"name":"missing.json"}`); g != "" {
		t.Errorf("a file not there yet: %q", g)
	}
	if g := tool(t, p, "data", `{"name":"../nina.yaml"}`); !strings.HasPrefix(g, "error:") {
		t.Errorf("CONTROL: outside its folder: %q", g)
	}

	if r := tool(t, p, "relay", `{"from":"`+photo.URL+`/photo","to":"`+photo.URL+`/upload"}`); r != "200 upload-token-a.jpg-image/jpeg" || string(got) != "JPEGBYTES" {
		t.Errorf("relayed: %q, the upload got %q", r, got)
	}
	got = nil
	if r := tool(t, p, "relay", `{"from":"`+photo.URL+`/gone","to":"`+photo.URL+`/upload"}`); !strings.Contains(r, "403") || got != nil {
		t.Errorf("CONTROL: a failed source: %q, sent on %q", r, got)
	}

	if c := tool(t, p, "clock", `{}`); !strings.HasPrefix(c, "2026-12-05T16:30:00+02:00 ") {
		t.Errorf("her clock: %q", c)
	}
}

func keysOf(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// Its ticks are given her clock's time, as its clock facility has it: a harness whose world is simulated moves both
// together (app/simclock.go). CONTROL: with no clock of hers it is the machine's.
func TestATickIsGivenHerClocksTime(t *testing.T) {
	at := time.Date(2024, 10, 15, 7, 0, 0, 0, time.UTC)
	p, err := Load(context.Background(), guestOnce(t), Config{Name: "guest", Tick: -1, Now: func() time.Time { return at }})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(context.Background())
	if err := p.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := tool(t, p, "tick_at", `{}`); got != strconv.FormatInt(at.UnixMilli(), 10) {
		t.Fatalf("ticked with %s, her clock is at %d", got, at.UnixMilli())
	}
	q, err := Load(context.Background(), guestOnce(t), Config{Name: "guest", Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close(context.Background())
	before := time.Now().UnixMilli()
	if err := q.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := strconv.ParseInt(tool(t, q, "tick_at", `{}`), 10, 64); got < before || got > time.Now().UnixMilli() {
		t.Fatalf("CONTROL: no clock of hers, ticked with %d (the machine's is %d)", got, before)
	}
}
