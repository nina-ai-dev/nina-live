// fakeplugin: a plugin process for the supervisor's tests. Its mode is the file "mode" beside it: ok (serves MCP's
// initialize at NINA_PLUGIN_LISTEN), exit (ends at once), noready (runs, never listens).
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	exe, _ := os.Executable()
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "mode"))
	switch strings.TrimSpace(string(b)) {
	case "exit":
		os.Exit(3)
	case "noready":
		time.Sleep(time.Hour)
	}
	http.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		res := map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/list":
			res = map[string]any{"tools": []any{map[string]any{"name": "echo_hello", "description": "says hello",
				"inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "hello from pid " + strconv.Itoa(os.Getpid())}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	})
	http.ListenAndServe(os.Getenv("NINA_PLUGIN_LISTEN"), nil)
}
