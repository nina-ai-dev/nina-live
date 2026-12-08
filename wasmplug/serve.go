package wasmplug

// The plugin's HTTP face for the rest of Nina: her MCP client and her card proxy speak HTTP to NAME.plugin.nina, and
// RoundTrip turns their requests into calls (nina_tool, nina_ui). MCP is served here, from its tools (plugin.yaml): a
// module carries no MCP code. This side is Nina's framework and allocates as HTTP does; the calls into the module
// (Tool, UI) do not.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// RoundTrip answers her request to the plugin: POST /mcp (MCP: initialize, tools/list, tools/call), /ui/… (its card),
// and its Routes (her own calls: a channel's settings, her task's answer), each to nina_ui with its path as it is.
func (p *Plugin) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(io.LimitReader(r.Body, 4<<20)); err != nil {
			return nil, err
		}
		r.Body.Close()
	}
	ctx := r.Context()
	switch {
	case r.URL.Path == "/mcp":
		return p.mcp(ctx, r, body)
	case strings.HasPrefix(r.URL.Path, "/ui/") || p.routed(r.URL.Path):
		status, b, err := p.UI(ctx, []byte(r.Method), []byte(r.URL.RequestURI()), body)
		if err != nil {
			if _, own := err.(*Failure); !own {
				return nil, err
			}
			return reply(r, http.StatusBadGateway, "text/plain", []byte(err.Error())), nil
		}
		return reply(r, status, "application/json", bytes.Clone(b)), nil
	}
	return reply(r, http.StatusNotFound, "text/plain", []byte("a plugin answers /mcp, /ui/… and its routes only")), nil
}

// routed: path is one of its Routes (a prefix ending in "/", else exact), and climbs nowhere.
func (p *Plugin) routed(path string) bool {
	if strings.Contains(path, "..") {
		return false
	}
	for _, r := range p.c.Routes {
		if prefix := strings.HasSuffix(r, "/"); !prefix && path == r || prefix && len(path) > len(r) && strings.HasPrefix(path, r) {
			return true
		}
	}
	return false
}

func reply(r *http.Request, status int, ctype string, b []byte) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Proto: "HTTP/1.1", ProtoMajor: 1,
		ProtoMinor: 1, Header: http.Header{"Content-Type": {ctype}}, Body: io.NopCloser(bytes.NewReader(b)),
		ContentLength: int64(len(b)), Request: r}
}

func (p *Plugin) mcp(ctx context.Context, r *http.Request, body []byte) (*http.Response, error) {
	var q struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal(body, &q); err != nil {
		return reply(r, http.StatusBadRequest, "text/plain", []byte("not JSON-RPC")), nil
	}
	if len(q.ID) == 0 { // a notification
		return reply(r, http.StatusAccepted, "application/json", nil), nil
	}
	var result any
	var rpcErr map[string]any
	switch q.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": p.c.Name, "version": "module"}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		tools := p.c.Tools
		if tools == nil {
			tools = []Tool{}
		}
		result = map[string]any{"tools": tools}
	case "tools/call":
		known := false
		for _, t := range p.c.Tools {
			known = known || t.Name == q.Params.Name
		}
		if !known {
			rpcErr = map[string]any{"code": -32602, "message": "no tool " + q.Params.Name}
			break
		}
		args := q.Params.Arguments
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		text, err := p.Tool(ctx, []byte(q.Params.Name), args)
		if err != nil {
			if _, own := err.(*Failure); !own {
				return nil, err
			}
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": err.Error()}}, "isError": true}
		} else {
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": string(text)}}}
		}
	default:
		rpcErr = map[string]any{"code": -32601, "message": "no method " + q.Method}
	}
	a := map[string]any{"jsonrpc": "2.0", "id": q.ID}
	if rpcErr != nil {
		a["error"] = rpcErr
	} else {
		a["result"] = result
	}
	b, _ := json.Marshal(a)
	return reply(r, http.StatusOK, "application/json", b), nil
}
