package wasmplug

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestHerMCPClientListsTheServersTools: at the first call to a server she asks for its tools once (following its
// pages), keeps them in the plugin's log and its mcp-tools.json, and checks each call against them: a tool it does
// not name, an argument a closed schema does not know, a required one missing, each told, and the call still made
// (the server decides). CONTROL: a server that will not list its tools still gets its calls, and is asked once.
func TestHerMCPClientListsTheServersTools(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	refuse, forbid := false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     int            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		mu.Lock()
		asked[q.Method]++
		mu.Unlock()
		res := any(map[string]any{})
		switch {
		case q.Method == "initialize":
			w.Header().Set("Mcp-Session-Id", "s1")
		case q.Method == "tools/list" && refuse:
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "error": map[string]any{"code": -32601, "message": "no"}})
			return
		case q.Method == "tools/list" && forbid: // Google's Tasks server: 403, the list in its body
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": map[string]any{"tools": []any{map[string]any{"name": "list_tasks", "inputSchema": map[string]any{"type": "object"}}}}})
			return
		case q.Method == "tools/list" && r.Header.Get("Mcp-Method") == "tools/list": // stateless: Gmail's checks
			meta, _ := q.Params["_meta"].(map[string]any)
			if meta["io.modelcontextprotocol/clientCapabilities"] == nil || meta["io.modelcontextprotocol/protocolVersion"] == nil {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "error": map[string]any{"code": -32602, "message": "Missing _meta"}})
				return
			}
			res = map[string]any{"tools": []any{map[string]any{"name": "search_threads", "inputSchema": map[string]any{"type": "object"}}}}
		case q.Method == "tools/list" && q.Params["cursor"] == nil:
			res = map[string]any{"tools": []any{map[string]any{"name": "update_file", "inputSchema": map[string]any{"type": "object",
				"properties": map[string]any{"fileId": map[string]any{}, "addParents": map[string]any{}}, "required": []string{"fileId"},
				"additionalProperties": false}}}, "nextCursor": "p2"}
		case q.Method == "tools/list":
			res = map[string]any{"tools": []any{map[string]any{"name": "trash_file", "inputSchema": map[string]any{"type": "object"}}}}
		case q.Method == "tools/call":
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "ok"}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	defer srv.Close()
	var log bytes.Buffer
	data := t.TempDir()
	p := &Plugin{c: Config{Name: "g", Log: &log, Data: data}, hc: srv.Client()}
	p.mcpc.onList, p.mcpc.onCheck = p.mcpListed, p.mcpMisfit
	call := func(tool, args string) {
		t.Helper()
		if _, err := p.mcpc.call(context.Background(), p.hc, mcpReq{url: srv.URL, tool: tool, args: json.RawMessage(args)}); err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
	}
	call("update_file", `{"fileId":"f1","addParents":"a1"}`)
	call("update_file", `{"addParents":"a1","moveTo":"x"}`)
	call("archive_file", `{}`)
	if asked["tools/list"] != 2 || asked["tools/call"] != 3 {
		t.Fatalf("asked %v (want the list's two pages once, three calls)", asked)
	}
	l := log.String()
	for _, want := range []string{"2 tools: trash_file, update_file", "update_file: an argument its schema does not know: moveTo",
		"update_file: a required argument missing: fileId", "the server has no tool archive_file"} {
		if !strings.Contains(l, want) {
			t.Errorf("the log lacks %q:\n%s", want, l)
		}
	}
	if strings.Count(l, "update_file:") != 2 {
		t.Errorf("the first call fits, yet:\n%s", l)
	}
	b, err := os.ReadFile(filepath.Join(data, "mcp-tools.json"))
	var kept map[string]map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &kept) != nil || len(kept[host(srv.URL)]) != 2 || !strings.Contains(string(kept[host(srv.URL)]["update_file"]), "addParents") {
		t.Fatalf("mcp-tools.json: %s %v", b, err)
	}

	// CONTROL: a server that will not list
	refuse = true
	asked = map[string]int{}
	log.Reset()
	p2 := &Plugin{c: Config{Name: "g", Log: &log}, hc: srv.Client()}
	p2.mcpc.onList, p2.mcpc.onCheck = p2.mcpListed, p2.mcpMisfit
	for i := 0; i < 2; i++ {
		if _, err := p2.mcpc.call(context.Background(), p2.hc, mcpReq{url: srv.URL, tool: "anything", args: json.RawMessage(`{}`)}); err != nil {
			t.Fatalf("CONTROL: %v", err)
		}
	}
	if asked["tools/list"] != 1 || asked["tools/call"] != 2 || !strings.Contains(log.String(), "its tools could not be listed") {
		t.Fatalf("CONTROL: asked %v, log %s", asked, log.String())
	}

	// a server that answers 403 with its list in the body (Google's Tasks), and the stateless form (Gmail's)
	refuse, forbid = false, true
	for _, q := range []mcpReq{{url: srv.URL + "/tasks", tool: "list_tasks"}, {url: srv.URL + "/gmail", tool: "search_threads", stateless: true}} {
		if q.stateless {
			forbid = false
		}
		log.Reset()
		p3 := &Plugin{c: Config{Name: "g", Log: &log}, hc: srv.Client()}
		p3.mcpc.onList, p3.mcpc.onCheck = p3.mcpListed, p3.mcpMisfit
		q.args = json.RawMessage(`{}`)
		if _, err := p3.mcpc.call(context.Background(), p3.hc, q); err != nil {
			t.Fatalf("%s: %v", q.url, err)
		}
		if !strings.Contains(log.String(), "1 tools: "+q.tool) {
			t.Errorf("%s: %s", q.url, log.String())
		}
	}
}
