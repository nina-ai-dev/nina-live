package wasmplug

// Nina's MCP client for a module (ABI.md, mcp): a tool on another MCP server (Streamable HTTP), the machinery hers —
// the JSON-RPC, a session per server (initialize once, again when the server forgets it), answers as JSON or as one
// SSE event, and the stateless form (protocol 2026-07-28: no session; the client and its form elicitation declared in
// each call's _meta, the call named in its headers), as Google's Gmail server speaks it. The module gives the server,
// the tool, its headers (its Authorization) and the arguments; it gets the tool's result.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const statelessVersion = "2026-07-28"

// sessionVersions: the session form's protocol versions (initialize), newest first. A server that refuses the
// stateless form's version (400 "Unsupported protocol version": Google's Gmail MCP server, 2026-12-18, while Tasks
// and Photos answered) is spoken to in the session form; initialize offers these in turn while one is refused, and
// the server's own answer (its protocolVersion) is the one used, in each request's MCP-Protocol-Version after it.
var sessionVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// versionRefused: the server refused the protocol version sent (an HTTP 400, or a JSON-RPC error, saying so).
func versionRefused(err error) bool {
	if err == nil {
		return false
	}
	e := strings.ToLower(err.Error())
	return strings.Contains(e, "protocol version") && (strings.Contains(e, "unsupported") || strings.Contains(e, "not supported"))
}

// clientName is who Nina says she is to MCP servers: one name, so a person's "Always allow" for her holds for
// every plugin (Pascal, 2026-12-05: granted to "nina" for Gmail's search_threads and get_thread).
const clientName = "nina"

type mcpClient struct {
	mu       sync.Mutex
	id       int
	sessions map[string]string // server → its session ("" initialized without one)
	versions map[string]string // server → the session form's protocol version it agreed to
	plain    map[string]bool   // server → it refused the stateless form: its calls go in the session form
	logf     func(format string, args ...any)
	// listed: each server's tools as it describes them (tools/list, asked once at the first call): name → input schema.
	// Every call is checked against it; a mismatch is told (onCheck) and the call still made: the server decides.
	listed  map[string]map[string]json.RawMessage
	onList  func(url string, tools map[string]json.RawMessage) // the list, once per server
	onCheck func(url, tool, why string)                        // a call that does not fit the list
	// pending: the calls a server asked the person to confirm (input_required), by their confirmation's id, until
	// the person answers (answer) or they expire; onConfirm tells her of each, to ask the person.
	pending   map[string]*pendingConfirm
	onConfirm func(context.Context, Confirmation) (Choice, bool)
}

// Confirmation is a server's question to the person before it does a call (MCP form elicitation: the stateless
// form's input_required): Nina asks the person, and their answer (Plugin.Answer) completes or declines the call.
// Never answered by the model itself: only a person's words (the security ontology decides whose count).
type Confirmation struct {
	ID       string   `json:"id"`
	Server   string   `json:"server"`
	Tool     string   `json:"tool"`
	Question string   `json:"question"`
	Options  []string `json:"options,omitempty"` // the form's choices, when it gives them
	// Call: the plugin's own tool that made the server call (its deed and class are the plugin's ontology.yaml's);
	// Args: the server call's arguments, exactly (a changed call is another confirmation, never this one).
	Call string          `json:"call,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
}

// Choice is the person's answer to a confirmation: No declines; Once allows this call only; Always takes the
// server's "always" choice (the person's word only: she never picks it herself).
type Choice int

const (
	No Choice = iota
	Once
	Always
)

type pendingConfirm struct {
	c     Confirmation
	q     mcpReq
	state string                     // the server's requestState, sent back with the answer
	asks  map[string]json.RawMessage // its inputRequests, by key
	at    time.Time
}

// confirmTTL: how long a confirmation waits for the person's answer.
const confirmTTL = 10 * time.Minute

// ErrConfirm: the server asks the person to confirm the call (its questions after it).
var ErrConfirm = errors.New("the server asks the person to confirm")

// mcpReq is a module's request: "URL TOOL\n" + "Header: value\n"… + "\n" + the arguments' JSON. The header
// Mcp-Form: stateless (Nina's, not sent) asks for the stateless form.
type mcpReq struct {
	url, tool string
	headers   [][2]string
	stateless bool
	args      json.RawMessage
	from      []byte // the plugin's tool making the call (Plugin.Tool's name: a view, read only while it runs)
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
	return c.callForm(ctx, hc, q)
}

// callForm: the call in the server's form (stateless, unless it refused that, then the session form).
func (c *mcpClient) callForm(ctx context.Context, hc *http.Client, q mcpReq) ([]byte, error) {
	if q.stateless && !c.refusedStateless(q.url) {
		c.list(ctx, hc, q, "")
	}
	if q.stateless && !c.refusedStateless(q.url) {
		params := map[string]any{"name": q.tool, "arguments": q.args, "_meta": map[string]any{
			"io.modelcontextprotocol/protocolVersion":    statelessVersion,
			"io.modelcontextprotocol/clientInfo":         map[string]any{"name": clientName, "version": "1"},
			"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}}
		h := append(q.headers, [2]string{"MCP-Protocol-Version", statelessVersion}, [2]string{"Mcp-Method", "tools/call"},
			[2]string{"Mcp-Name", q.tool})
		res, _, err := c.rpc(ctx, hc, q.url, "", "tools/call", params, h)
		if versionRefused(err) {
			c.toSession(q.url, err)
			return c.callForm(ctx, hc, q)
		}
		if err != nil {
			return nil, err
		}
		if cf, ok := c.held(ctx, q, res); ok {
			if c.onConfirm == nil { // no one to ask: the call fails as needing a confirmation
				return nil, fmt.Errorf("%s: %w: %s", q.tool, ErrConfirm, cf.Question)
			}
			if choice, now := c.onConfirm(ctx, cf); now { // decided at once (the person's own request; a locked deed)
				return c.answer(ctx, hc, cf.ID, choice)
			}
			return nil, fmt.Errorf("%s: %w: %s (Nina asks the person now; their answer completes it, and she says what became of it)", q.tool, ErrConfirm, cf.Question)
		}
		return toolResult(q.tool, res)
	}
	for attempt := 0; ; attempt++ {
		c.mu.Lock()
		sid, ready := c.sessions[q.url]
		c.mu.Unlock()
		if !ready {
			got, err := c.initialize(ctx, hc, q)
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
		res, _, err := c.rpc(ctx, hc, q.url, sid, "tools/call", map[string]any{"name": q.tool, "arguments": q.args}, c.sessionHeaders(q))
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
		h := c.sessionHeaders(q)
		stateless := q.stateless && !c.refusedStateless(q.url)
		if stateless {
			params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": statelessVersion,
				"io.modelcontextprotocol/clientInfo":         map[string]any{"name": clientName, "version": "1"},
				"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}
			h = append(append([][2]string(nil), q.headers...), [2]string{"MCP-Protocol-Version", statelessVersion},
				[2]string{"Mcp-Method", "tools/list"})
		}
		res, _, err := c.rpc(ctx, hc, q.url, sid, "tools/list", params, h)
		if stateless && versionRefused(err) { // the session form, listed at its first call
			c.toSession(q.url, err)
			c.mu.Lock()
			delete(c.listed, q.url)
			c.mu.Unlock()
			return
		}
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

// held: a result asking the person to confirm (input_required) is kept as a pending confirmation and told.
func (c *mcpClient) held(ctx context.Context, q mcpReq, res json.RawMessage) (Confirmation, bool) {
	var r struct {
		ResultType    string                     `json:"resultType"`
		RequestState  string                     `json:"requestState"`
		InputRequests map[string]json.RawMessage `json:"inputRequests"`
	}
	if json.Unmarshal(res, &r) != nil || r.ResultType != "input_required" || len(r.InputRequests) == 0 {
		return Confirmation{}, false
	}
	var asks, options []string
	for _, k := range sortedKeys(r.InputRequests) {
		var in struct {
			Params struct {
				Message         string `json:"message"`
				RequestedSchema struct {
					Properties map[string]struct {
						Title string   `json:"title"`
						Enum  []string `json:"enum"`
					} `json:"properties"`
				} `json:"requestedSchema"`
			} `json:"params"`
		}
		json.Unmarshal(r.InputRequests[k], &in)
		f := in.Params.RequestedSchema.Properties[k]
		switch {
		case f.Title != "":
			asks = append(asks, f.Title)
		case in.Params.Message != "":
			asks = append(asks, in.Params.Message)
		}
		options = append(options, f.Enum...)
	}
	b := make([]byte, 6)
	rand.Read(b)
	cf := Confirmation{ID: "c-" + hex.EncodeToString(b), Server: host(q.url), Tool: q.tool, Call: string(q.from), Args: q.args,
		Question: strings.Join(asks, "; "), Options: options}
	if c.onConfirm == nil {
		return cf, true
	}
	c.mu.Lock()
	if c.pending == nil {
		c.pending = map[string]*pendingConfirm{}
	}
	for id, p := range c.pending {
		if time.Since(p.at) > confirmTTL {
			delete(c.pending, id)
		}
	}
	q.from = nil // a view of the plugin's call, gone once it returns
	c.pending[cf.ID] = &pendingConfirm{c: cf, q: q, state: r.RequestState, asks: r.InputRequests, at: time.Now()}
	c.mu.Unlock()
	return cf, true
}

// ErrNoConfirmation: no call waits for this confirmation (never asked, answered already, or expired).
var ErrNoConfirmation = errors.New("no call waits for this confirmation")

// answer completes a pending call with the person's answer: yes accepts each of the server's questions (its
// once-only allowance when it offers one: never "always"), no declines them; the call's own result, or the
// server's refusal.
func (c *mcpClient) answer(ctx context.Context, hc *http.Client, id string, choice Choice) ([]byte, error) {
	c.mu.Lock()
	p := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if p == nil || time.Since(p.at) > confirmTTL {
		return nil, ErrNoConfirmation
	}
	responses := map[string]any{}
	for k, raw := range p.asks {
		if choice == No {
			responses[k] = map[string]any{"action": "decline"}
			continue
		}
		var in struct {
			Params struct {
				RequestedSchema struct {
					Properties map[string]struct {
						Type string   `json:"type"`
						Enum []string `json:"enum"`
					} `json:"properties"`
				} `json:"requestedSchema"`
			} `json:"params"`
		}
		json.Unmarshal(raw, &in)
		content := map[string]any{}
		for name, f := range in.Params.RequestedSchema.Properties {
			switch {
			case len(f.Enum) > 0:
				if choice == Always {
					content[name] = always(f.Enum)
				} else {
					content[name] = once(f.Enum)
				}
			case f.Type == "boolean":
				content[name] = true
			}
		}
		responses[k] = map[string]any{"action": "accept", "content": content}
	}
	q := p.q
	params := map[string]any{"name": q.tool, "arguments": q.args, "inputResponses": responses, "_meta": map[string]any{
		"io.modelcontextprotocol/protocolVersion":    statelessVersion,
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": clientName, "version": "1"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}}
	if p.state != "" {
		params["requestState"] = p.state
	}
	h := append(append([][2]string(nil), q.headers...), [2]string{"MCP-Protocol-Version", statelessVersion},
		[2]string{"Mcp-Method", "tools/call"}, [2]string{"Mcp-Name", q.tool})
	res, _, err := c.rpc(ctx, hc, q.url, "", "tools/call", params, h)
	if err != nil {
		return nil, err
	}
	if cf, ok := c.held(ctx, q, res); ok { // the server asks again (another question)
		return nil, fmt.Errorf("%s: %w: %s", q.tool, ErrConfirm, cf.Question)
	}
	return toolResult(q.tool, res)
}

// always: the form's "always" choice that allows (ALLOW_TOOL_ALWAYS), else its once-only allowance.
func always(choices []string) string {
	for _, ch := range choices {
		if u := strings.ToUpper(ch); strings.Contains(u, "ALWAYS") && !strings.Contains(u, "DENY") {
			return ch
		}
	}
	return once(choices)
}

// once: the form's choice for a yes: its once-only allowance (ALLOW_ONCE), else the first choice that allows,
// else the first; never an "always" when another allows.
func once(choices []string) string {
	pick := ""
	for _, ch := range choices {
		u := strings.ToUpper(ch)
		switch {
		case strings.Contains(u, "ONCE") && !strings.Contains(u, "DENY"):
			return ch
		case pick == "" && (strings.Contains(u, "ALLOW") || strings.Contains(u, "YES") || strings.Contains(u, "ACCEPT")) && !strings.Contains(u, "ALWAYS"):
			pick = ch
		}
	}
	if pick == "" && len(choices) > 0 {
		pick = choices[0]
	}
	return pick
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
		return nil, "", fmt.Errorf("mcp %s: %w", host(url), plainErr(err)) // the host only: a server's URL may carry its key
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

// Answer: the person's answer to a server's confirmation (Config.Confirm told it): the call completed (its result)
// or declined. Her host gives it only when her rules release or drop the call (the person's own answer).
func (p *Plugin) Answer(ctx context.Context, id string, choice Choice) ([]byte, error) {
	return p.mcpc.answer(ctx, p.hc, id, choice)
}

// refusedStateless: the server at u refused the stateless form's version, once: it is spoken to in the session form.
func (c *mcpClient) refusedStateless(u string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.plain[u]
}

// toSession: the server at u refused the stateless form (err, its words): the session form from now on, said once.
func (c *mcpClient) toSession(u string, err error) {
	c.mu.Lock()
	if c.plain == nil {
		c.plain = map[string]bool{}
	}
	was := c.plain[u]
	c.plain[u] = true
	c.mu.Unlock()
	if !was {
		c.log("mcp %s: the stateless form (%s) refused: %v; the session form", host(u), statelessVersion, err)
	}
}

// initialize opens a session with the server: the versions offered newest first while one is refused, the server's
// answer the one agreed (said, and sent in each request after it).
func (c *mcpClient) initialize(ctx context.Context, hc *http.Client, q mcpReq) (string, error) {
	var last error
	for _, v := range sessionVersions {
		res, sid, err := c.rpc(ctx, hc, q.url, "", "initialize", map[string]any{"protocolVersion": v,
			"capabilities": map[string]any{}, "clientInfo": map[string]any{"name": clientName, "version": "1"}}, q.headers)
		if versionRefused(err) {
			last = err
			continue
		}
		if err != nil {
			return "", err
		}
		var r struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(res, &r)
		agreed := r.ProtocolVersion
		if agreed == "" {
			agreed = v
		}
		c.mu.Lock()
		if c.versions == nil {
			c.versions = map[string]string{}
		}
		was := c.versions[q.url]
		c.versions[q.url] = agreed
		c.mu.Unlock()
		if was != agreed {
			c.log("mcp %s: protocol version %s agreed", host(q.url), agreed)
		}
		return sid, nil
	}
	return "", last
}

// sessionHeaders: the request's headers, with the session form's agreed version when there is one.
func (c *mcpClient) sessionHeaders(q mcpReq) [][2]string {
	c.mu.Lock()
	v := c.versions[q.url]
	c.mu.Unlock()
	if v == "" {
		return q.headers
	}
	return append(append([][2]string(nil), q.headers...), [2]string{"MCP-Protocol-Version", v})
}

func (c *mcpClient) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
		return
	}
	log.Printf(format, args...)
}
