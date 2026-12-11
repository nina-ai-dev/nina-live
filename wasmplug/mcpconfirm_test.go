package wasmplug

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAServersConfirmationIsThePersonsToGive: a server that asks the person to confirm a call (input_required, as
// Google's Drive and Gmail do: a form with ALLOW_ONCE, ALLOW_TOOL_ALWAYS, DENY_ONCE) has the call held and told
// (Config.Confirm: its question and choices); the person's yes sends the form back with the server's requestState
// and its once-only allowance (never "always"), and the call's result comes back; a no declines it. CONTROLS: an
// answer to a confirmation already answered, or never asked, is refused; a call without a question goes through. The
// person's "always" sends the server's own always choice; the confirmation names the plugin's tool behind it and the
// exact arguments; one decided at once (the person's own request) completes in the call itself.
func TestAServersConfirmationIsThePersonsToGive(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     int            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		res := any(map[string]any{"tools": []any{}})
		if q.Method == "tools/call" {
			got = append(got, q.Params)
			resp, answered := q.Params["inputResponses"].(map[string]any)
			switch {
			case q.Params["name"] == "list_recent_files":
				res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "files"}}}
			case !answered:
				res = map[string]any{"resultType": "input_required", "requestState": "s1", "inputRequests": map[string]any{
					"approval_choice": map[string]any{"method": "elicitation/create", "params": map[string]any{"mode": "form",
						"message": "share 1 item?", "requestedSchema": map[string]any{"properties": map[string]any{"approval_choice": map[string]any{
							"title": "Allow nina to use share_file?", "enum": []any{"ALLOW_TOOL_ALWAYS", "ALLOW_ONCE", "DENY_ONCE"}}}}}}}}
			default:
				a, _ := resp["approval_choice"].(map[string]any)
				c, _ := a["content"].(map[string]any)
				switch {
				case a["action"] == "accept" && c["approval_choice"] == "ALLOW_ONCE" && q.Params["requestState"] == "s1":
					res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "shared"}}}
				case a["action"] == "accept" && c["approval_choice"] == "ALLOW_TOOL_ALWAYS" && q.Params["requestState"] == "s1":
					res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "shared, and always"}}}
				default:
					res = map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "declined by the user"}}}
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	defer srv.Close()
	var told []Confirmation
	var log bytes.Buffer
	p := &Plugin{c: Config{Name: "g", Log: &log}, hc: srv.Client()}
	p.mcpc.onList, p.mcpc.onCheck, p.mcpc.onConfirm = p.mcpListed, p.mcpMisfit, func(_ context.Context, c Confirmation) (Choice, bool) { told = append(told, c); return 0, false }
	ctx := context.Background()
	share := mcpReq{url: srv.URL, tool: "share_file", stateless: true, args: json.RawMessage(`{"fileId":"f1","role":"reader"}`), from: []byte("google_doc_share")}

	_, err := p.mcpc.call(ctx, p.hc, share)
	if !errors.Is(err, ErrConfirm) || len(told) != 1 || told[0].Question != "Allow nina to use share_file?" || len(told[0].Options) != 3 ||
		told[0].Tool != "share_file" || !strings.HasPrefix(told[0].ID, "c-") || told[0].Call != "google_doc_share" ||
		string(told[0].Args) != `{"fileId":"f1","role":"reader"}` {
		t.Fatalf("held: %v, told %+v", err, told)
	}
	b, err := p.Answer(ctx, told[0].ID, Once)
	if err != nil || string(b) != "shared" {
		t.Fatalf("yes: %q %v (sent %v)", b, err, got[len(got)-1])
	}
	if args, _ := json.Marshal(got[len(got)-1]["arguments"]); string(args) != `{"fileId":"f1","role":"reader"}` {
		t.Errorf("the call sent again is not the one held: %s", args)
	}
	if _, err := p.Answer(ctx, told[0].ID, Once); !errors.Is(err, ErrNoConfirmation) {
		t.Errorf("CONTROL: answered twice: %v", err)
	}
	if _, err := p.Answer(ctx, "c-never", Once); !errors.Is(err, ErrNoConfirmation) {
		t.Errorf("CONTROL: never asked: %v", err)
	}

	p.mcpc.call(ctx, p.hc, share)
	if _, err := p.Answer(ctx, told[1].ID, No); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Errorf("no: %v (sent %v)", err, got[len(got)-1]["inputResponses"])
	}
	p.mcpc.call(ctx, p.hc, share) // the person's "always": the server's own always choice, theirs to give
	if b, err := p.Answer(ctx, told[2].ID, Always); err != nil || string(b) != "shared, and always" {
		t.Errorf("always: %q %v (sent %v)", b, err, got[len(got)-1]["inputResponses"])
	}
	// decided at once (the person asked for exactly this): the call completes in itself, nothing left waiting
	p.mcpc.onConfirm = func(_ context.Context, c Confirmation) (Choice, bool) { told = append(told, c); return Once, true }
	if b, err := p.mcpc.call(ctx, p.hc, share); err != nil || string(b) != "shared" || len(p.mcpc.pending) != 0 {
		t.Errorf("decided at once: %q %v, %d waiting", b, err, len(p.mcpc.pending))
	}
	if b, err := p.mcpc.call(ctx, p.hc, mcpReq{url: srv.URL, tool: "list_recent_files", stateless: true, args: json.RawMessage(`{}`)}); err != nil || string(b) != "files" || len(told) != 4 {
		t.Errorf("CONTROL: a call without a question: %q %v, told %d", b, err, len(told))
	}
	if once([]string{"ALLOW_TOOL_ALWAYS", "DENY_ONCE"}) != "ALLOW_TOOL_ALWAYS" || once([]string{"DENY_ONCE", "YES"}) != "YES" {
		t.Errorf("once: a yes picks an allowing choice")
	}
	if always([]string{"ALLOW_ONCE", "ALLOW_TOOL_ALWAYS", "DENY_ONCE"}) != "ALLOW_TOOL_ALWAYS" || always([]string{"YES", "NO"}) != "YES" {
		t.Errorf("always: the server's always choice, else a once-only yes")
	}
}
