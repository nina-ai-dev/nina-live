package wasmplug

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A server that refuses the stateless form's protocol version (Google's Gmail MCP server, 2026-12-18: 400
// "Unsupported protocol version", while Tasks and Photos answered) and takes only an older session-form version: her
// call still goes, in the session form, at the version the server agreed to (offered newest first, one refused, the
// next taken), sent in each request after initialize; the version agreed is said in the plugin's log, once.
// CONTROL: a server that takes the stateless form is called in it, with no initialize.
func TestHerMCPClientSpeaksTheVersionTheServerTakes(t *testing.T) {
	type seen struct{ method, version string }
	server := func(stateless bool, takes string) (*httptest.Server, *[]seen) {
		var mu sync.Mutex
		var log []seen
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q struct {
				ID     int            `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			json.NewDecoder(r.Body).Decode(&q)
			v := r.Header.Get("MCP-Protocol-Version")
			if q.Method == "initialize" {
				v, _ = q.Params["protocolVersion"].(string)
			}
			mu.Lock()
			log = append(log, seen{q.Method, v})
			mu.Unlock()
			refuse := func() {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "error": map[string]any{"code": -32600, "message": "Unsupported protocol version"}})
			}
			res := any(map[string]any{})
			switch {
			case stateless && q.Method != "initialize" && v == statelessVersion:
			case stateless:
				refuse()
				return
			case q.Method == "initialize" && v < takes || q.Method == "initialize" && v > "2025-06-18": // only 2025-06-18
				refuse()
				return
			case q.Method == "initialize":
				w.Header().Set("Mcp-Session-Id", "s1")
				res = map[string]any{"protocolVersion": takes, "capabilities": map[string]any{}}
			case v != takes: // a request without the agreed version, or with the stateless form's
				refuse()
				return
			}
			if q.Method == "tools/list" {
				res = map[string]any{"tools": []any{map[string]any{"name": "search_threads", "inputSchema": map[string]any{"type": "object"}}}}
			}
			if q.Method == "tools/call" {
				res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "threads"}}}
			}
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
		})), &log
	}
	run := func(srv *httptest.Server) (string, string) {
		var log bytes.Buffer
		p := &Plugin{c: Config{Name: "g", Log: &log, Data: t.TempDir()}, hc: srv.Client()}
		p.mcpc.onList, p.mcpc.onCheck = p.mcpListed, p.mcpMisfit
		p.mcpc.logf = func(f string, a ...any) { log.WriteString(strings.TrimSpace(fmt.Sprintf(f, a...)) + "\n") }
		q := mcpReq{url: srv.URL, tool: "search_threads", stateless: true, args: json.RawMessage(`{"query":"x"}`)}
		var out []string
		for i := 0; i < 2; i++ {
			b, err := p.mcpc.call(context.Background(), p.hc, q)
			if err != nil {
				t.Fatalf("call %d: %v (log: %s)", i, err, log.String())
			}
			out = append(out, string(b))
		}
		return strings.Join(out, ","), log.String()
	}

	old, olds := server(false, "2025-06-18")
	defer old.Close()
	got, logged := run(old)
	if got != "threads,threads" {
		t.Fatalf("the older server's answers: %q", got)
	}
	var calls []string
	for _, s := range *olds {
		calls = append(calls, s.method+"@"+s.version)
	}
	want := "tools/list@2026-07-28 initialize@2025-11-25 initialize@2025-06-18 tools/list@2025-06-18 tools/call@2025-06-18 tools/call@2025-06-18"
	if strings.Join(calls, " ") != want {
		t.Errorf("requests:\n got %s\nwant %s", strings.Join(calls, " "), want)
	}
	if strings.Count(logged, "protocol version 2025-06-18 agreed") != 1 || strings.Count(logged, "stateless form (2026-07-28) refused") != 1 {
		t.Errorf("log, the version agreed said once:\n%s", logged)
	}

	cur, curs := server(true, "")
	defer cur.Close()
	if got, logged := run(cur); got != "threads,threads" || strings.Contains(logged, "agreed") || strings.Contains(logged, "refused") {
		t.Fatalf("CONTROL: %q, log %s", got, logged)
	}
	for _, s := range *curs {
		if s.method == "initialize" || s.version != statelessVersion {
			t.Fatalf("CONTROL: a stateless server got %s at %q", s.method, s.version)
		}
	}
}
