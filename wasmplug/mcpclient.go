package wasmplug

// Nina's MCP client for a module (ABI.md, mcp): a tool on another MCP server (Streamable HTTP), the machinery hers —
// the JSON-RPC, a session per server (initialize once, again when the server forgets it), answers as JSON or as one
// SSE event, and the stateless form (protocol 2026-07-28: no session; the client and its form elicitation declared in
// each call's _meta, the call named in its headers), as Google's Gmail server speaks it. The module gives the server,
// the tool, its headers (its Authorization) and the arguments; it gets the tool's result.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const statelessVersion = "2026-07-28"

// clientName is who Nina says she is to MCP servers: one name, so a person's "Always allow" for her holds for
// every plugin (Pascal, 2026-12-05: granted to "nina" for Gmail's search_threads and get_thread).
const clientName = "nina"

type mcpClient struct {
	mu       sync.Mutex
	id       int
	sessions map[string]string // server → its session ("" initialized without one)
	// listed: each server's tools as it describes them (tools/list, asked once at the first call): name → input schema.
	// Every call is checked against it; a mismatch is told (onCheck) and the call still made: the server decides.
	listed  map[string]map[string]json.RawMessage
	onList  func(url string, tools map[string]json.RawMessage) // the list, once per server
	onCheck func(url, tool, why string)                        // a call that does not fit the list
}

// ErrConfirm: the server asks the person to confirm the call (its questions after it).
var ErrConfirm = errors.New("the server asks the person to confirm")

// mcpReq is a module's request: "URL TOOL\n" + "Header: value\n"… + "\n" + the arguments' JSON. The header
// Mcp-Form: stateless (Nina's, not sent) asks for the stateless form.
type mcpReq struct {
	url, tool string
	headers   [][2]string
	stateless bool
	args      json.RawMessage
}

func parseMCP(b []byte) (mcpReq, error) {
	head, body, _ := bytes.Cut(b, []byte("\n\n"))
	lines := strings.Split(string(head), "\n")
	u, tool, ok := strings.Cut(lines[0], " ")
	if !ok || tool == "" || !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) {
		return mcpReq{}, errors.New("mcp: the request's first line is URL TOOL")
	}
	q := mcpReq{url: u, tool: strings.TrimSpace(tool), args: json.RawMessage(bytes.TrimSpace(body))}
	for _, l := range lines[1:] {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if strings.EqualFold(k, "Mcp-Form") {
			q.stateless = strings.EqualFold(v, "stateless")
			continue
		}
		q.headers = append(q.headers, [2]string{k, v})
	}
	if len(q.args) == 0 {
		q.args = json.RawMessage("{}")
	}
	if !json.Valid(q.args) {
		return q, errors.New("mcp: the arguments are not JSON")
	}
	return q, nil
}

// call is one tool call: its structured result's JSON (structuredContent) when it has one, else its text.
func (c *mcpClient) call(ctx context.Context, hc *http.Client, q mcpReq) ([]byte, error) {
	defer c.check(q)
	if q.stateless {
		c.list(ctx, hc, q, "")
		params := map[string]any{"name": q.tool, "arguments": q.args, "_meta": map[string]any{
			"io.modelcontextprotocol/protocolVersion":    statelessVersion,
			"io.modelcontextprotocol/clientInfo":         map[string]any{"name": clientName, "version": "1"},
			"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}}
		h := append(q.headers, [2]string{"MCP-Protocol-Version", statelessVersion}, [2]string{"Mcp-Method", "tools/call"},
			[2]string{"Mcp-Name", q.tool})
		res, _, err := c.rpc(ctx, hc, q.url, "", "tools/call", params, h)
		if err != nil {
			return nil, err
		}
		return toolResult(q.tool, res)
	}
	for attempt := 0; ; attempt++ {
		c.mu.Lock()
		sid, ready := c.sessions[q.url]
		c.mu.Unlock()
		if !ready {
			_, got, err := c.rpc(ctx, hc, q.url, "", "initialize", map[string]any{"protocolVersion": "2025-03-26",
				"capabilities": map[string]any{}, "clientInfo": map[string]any{"name": clientName, "version": "1"}}, q.headers)
			if err != nil {
				return nil, err
			}
			c.mu.Lock()
			if c.sessions == nil {
				c.sessions = map[string]string{}
			}
			c.sessions[q.url], sid = got, got
			c.mu.Unlock()
		}
		c.list(ctx, hc, q, sid)
		res, _, err := c.rpc(ctx, hc, q.url, sid, "tools/call", map[string]any{"name": q.tool, "arguments": q.args}, q.headers)
		var gone *httpStatus
		if errors.As(err, &gone) && gone.code == http.StatusNotFound && sid != "" && attempt == 0 { // the server forgot it
			c.mu.Lock()
			delete(c.sessions, q.url)
			c.mu.Unlock()
			continue
		}
		if err != nil {
			return nil, err
		}
		return toolResult(q.tool, res)
	}
}

// list asks the server for its tools once (following its pages); a failure is told and not asked again.
func (c *mcpClient) list(ctx context.Context, hc *http.Client, q mcpReq, sid string) {
	c.mu.Lock()
	_, done := c.listed[q.url]
	if !done {
		if c.listed == nil {
			c.listed = map[string]map[string]json.RawMessage{}
		}
		c.listed[q.url] = nil // asked: not again, whatever comes
	}
	c.mu.Unlock()
	if done {
		return
	}
	tools := map[string]json.RawMessage{}
	cursor := ""
	for page := 0; page < 20; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		h := q.headers
		if q.stateless {
			params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": statelessVersion,
				"io.modelcontextprotocol/clientInfo":         map[string]any{"name": clientName, "version": "1"},
				"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}
			h = append(append([][2]string(nil), q.headers...), [2]string{"MCP-Protocol-Version", statelessVersion},
				[2]string{"Mcp-Method", "tools/list"})
		}
		res, _, err := c.rpc(ctx, hc, q.url, sid, "tools/list", params, h)
		var st *httpStatus
		if errors.As(err, &st) && len(st.result) > 0 { // Google's Tasks server: 403, and the list in its body
			res, err = st.result, nil
		}
		if err != nil {
			if c.onCheck != nil {
				c.onCheck(q.url, "", "its tools could not be listed: "+err.Error())
			}
			return
		}
		var r struct {
			Tools []struct {
				Name        string          `json:"name"`
				InputSchema json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if json.Unmarshal(res, &r) != nil {
			return
		}
		for _, t := range r.Tools {
			tools[t.Name] = t.InputSchema
		}
		if cursor = r.NextCursor; cursor == "" {
			break
		}
	}
	c.mu.Lock()
	c.listed[q.url] = tools
	c.mu.Unlock()
	if c.onList != nil {
		c.onList(q.url, tools)
	}
}

// check: the call against the server's list: a tool it does not name, an argument its schema does not know (when
// the schema closes its properties), or a required one missing.
func (c *mcpClient) check(q mcpReq) {
	c.mu.Lock()
	tools := c.listed[q.url]
	c.mu.Unlock()
	if tools == nil || c.onCheck == nil {
		return
	}
	for _, why := range misfits(tools, q.tool, q.args) {
		c.onCheck(q.url, q.tool, why)
	}
}

func misfits(tools map[string]json.RawMessage, tool string, args json.RawMessage) []string {
	schema, ok := tools[tool]
	if !ok {
		return []string{"the server has no tool " + tool}
	}
	var sc struct {
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	var a map[string]json.RawMessage
	if json.Unmarshal(schema, &sc) != nil || json.Unmarshal(args, &a) != nil {
		return nil
	}
	var out []string
	if sc.AdditionalProperties != nil && !*sc.AdditionalProperties {
		for _, k := range sortedKeys(a) {
			if _, known := sc.Properties[k]; !known {
				out = append(out, "an argument its schema does not know: "+k)
			}
		}
	}
	for _, k := range sc.Required {
		if _, given := a[k]; !given {
			out = append(out, "a required argument missing: "+k)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

type httpStatus struct {
	code   int
	text   string
	result json.RawMessage // a JSON-RPC result the body carried all the same
}

func (e *httpStatus) Error() string { return e.text }

// rpc is one JSON-RPC request: its result, the session the server gave (initialize).
func (c *mcpClient) rpc(ctx context.Context, hc *http.Client, url, sid, method string, params any, headers [][2]string) (json.RawMessage, string, error) {
	c.mu.Lock()
	c.id++
	id := c.id
	c.mu.Unlock()
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("mcp %s: %w", host(url), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		var r struct {
			Result json.RawMessage `json:"result"`
		}
		json.Unmarshal(body, &r)
		return nil, "", &httpStatus{resp.StatusCode, fmt.Sprintf("mcp %s: %s %s", host(url), resp.Status,
			strings.TrimSpace(string(body[:min(len(body), 300)]))), r.Result}
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") { // the answer as one SSE event
		var data []string
		for _, l := range strings.Split(string(body), "\n") {
			if strings.HasPrefix(l, "data:") {
				data = append(data, strings.TrimSpace(l[5:]))
			}
		}
		body = []byte(strings.Join(data, "\n"))
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, "", fmt.Errorf("mcp %s: %s: %w", host(url), method, err)
	}
	if r.Error != nil {
		return nil, "", fmt.Errorf("mcp %s: %s: %s (%d)", host(url), method, r.Error.Message, r.Error.Code)
	}
	return r.Result, resp.Header.Get("Mcp-Session-Id"), nil
}

// toolResult: a tools/call result's structuredContent, else its text; isError and input_required are failures.
func toolResult(tool string, res json.RawMessage) ([]byte, error) {
	var r struct {
		ResultType    string `json:"resultType"`
		InputRequests map[string]struct {
			Params struct {
				Message         string
				RequestedSchema struct {
					Properties map[string]struct{ Title string }
				}
			}
		} `json:"inputRequests"`
		Content []struct {
			Type, Text string
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, fmt.Errorf("mcp %s: %w", tool, err)
	}
	if r.ResultType == "input_required" {
		var asks []string
		for k, in := range r.InputRequests {
			if p, ok := in.Params.RequestedSchema.Properties[k]; ok && p.Title != "" {
				asks = append(asks, p.Title)
			} else if in.Params.Message != "" {
				asks = append(asks, in.Params.Message)
			}
		}
		sort.Strings(asks)
		return nil, fmt.Errorf("%s: %w: %s", tool, ErrConfirm, strings.Join(asks, "; "))
	}
	text := ""
	for _, p := range r.Content {
		if p.Type == "text" || p.Type == "" {
			text += p.Text
		}
	}
	if r.IsError {
		return nil, fmt.Errorf("%s: %s", tool, strings.TrimSpace(text))
	}
	if len(r.Structured) > 0 && string(r.Structured) != "null" {
		return r.Structured, nil
	}
	return []byte(text), nil
}

func host(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.SplitN(u, "/", 2)[0]
}

// mcpListed: a server's tools, as it listed them, in the plugin's log (their names) and its data folder
// (mcp-tools.json: server → tool → input schema, the newest list of each server kept), for whoever writes its calls.
func (p *Plugin) mcpListed(url string, tools map[string]json.RawMessage) {
	fmt.Fprintf(p.c.Log, "mcp %s: %d tools: %s\n", host(url), len(tools), strings.Join(sortedKeys(tools), ", "))
	if p.c.Data == "" {
		return
	}
	p.mcpFile.Lock()
	defer p.mcpFile.Unlock()
	path := filepath.Join(p.c.Data, "mcp-tools.json")
	all := map[string]map[string]json.RawMessage{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &all)
	}
	all[host(url)] = tools
	b, _ := json.MarshalIndent(all, "", "  ")
	if os.WriteFile(path+".tmp", b, 0o600) == nil {
		os.Rename(path+".tmp", path)
	}
}

// mcpMisfit: a call that does not fit the server's list, in the plugin's log.
func (p *Plugin) mcpMisfit(url, tool, why string) {
	if tool == "" {
		fmt.Fprintf(p.c.Log, "mcp %s: %s\n", host(url), why)
		return
	}
	fmt.Fprintf(p.c.Log, "mcp %s %s: %s (called anyway: the server decides)\n", host(url), tool, why)
}
