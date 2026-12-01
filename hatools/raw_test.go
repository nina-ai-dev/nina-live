package hatools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/mcp"
)

// mcpServer is an MCP server with one tool of its own that would switch a device.
func mcpServer(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var m struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&m)
		var result any
		switch m.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "t", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "TurnOn", "description": "switches a device",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
		default:
			rw.WriteHeader(http.StatusAccepted)
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// raw: true never gives Home Assistant's own tools (they act outside her rules), by its role or by its endpoint; any
// other server's are given as before.
func TestRawIsNeverHomeAssistants(t *testing.T) {
	url := mcpServer(t)
	for _, c := range []struct {
		name  string
		s     mcp.Server
		given bool
	}{
		{"another server", mcp.Server{Name: "other", URL: url + "/mcp", Raw: true}, true},
		{"another server, not raw", mcp.Server{Name: "other", URL: url + "/mcp"}, false},
		{"Home Assistant's own (assist)", mcp.Server{Name: "assist", Role: "assist", URL: url + "/mcp", Raw: true}, false},
		{"ha-mcp (config)", mcp.Server{Name: "hacfg", Role: "config", Bare: true, URL: url + "/mcp", Raw: true}, false},
		{"Home Assistant's endpoint with no role", mcp.Server{Name: "ha", URL: url + "/api/mcp", Raw: true}, false},
	} {
		var said []string
		given := false
		for _, tl := range Dial(context.Background(), []mcp.Server{c.s}, func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }) {
			given = given || strings.Contains(tl.Name, "TurnOn")
		}
		if given != c.given {
			t.Errorf("%s: its own tool given %v, want %v (%q)", c.name, given, c.given, said)
		}
		if refused := strings.Contains(strings.Join(said, "\n"), "raw is not taken"); refused != (c.s.Raw && !c.given) {
			t.Errorf("%s: said %q", c.name, said)
		}
	}
}
