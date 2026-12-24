package googlesetup

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fixedToken struct{}

func (fixedToken) AccessToken(context.Context) (string, error) { return "t", nil }

// Her setup check of a Google MCP server (Gmail, Drive, Contacts) asks in the session form only, the protocol her
// calls speak (the user, 2026-12-24: no stateless try that Gmail's and Drive's servers refuse with 400 "Unsupported
// protocol version"): initialize, newest version first, the next when one is refused; the API is on, and nothing
// refused is said. A 403 SERVICE_DISABLED is still the API off. CONTROL: a server taking the newest version is asked
// once.
func TestHerSetupCheckAsksInTheSessionFormOnly(t *testing.T) {
	serve := func(takes string, code int) (*httptest.Server, *[]string) {
		var asked []string
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"initialize"`) || r.Header.Get("MCP-Protocol-Version") != "" {
				asked = append(asked, "not initialize: "+string(b))
				w.WriteHeader(400)
				fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32600,"message":"Unsupported protocol version"}}`)
				return
			}
			v := strings.SplitN(strings.SplitN(string(b), `"protocolVersion":"`, 2)[1], `"`, 2)[0]
			asked = append(asked, v)
			switch {
			case code == 403:
				w.WriteHeader(403)
				fmt.Fprint(w, `{"error":{"code":403,"message":"Gmail MCP API has not been used in project 1 before or it is disabled.","status":"PERMISSION_DENIED","details":[{"reason":"SERVICE_DISABLED"}]}}`)
			case v == takes:
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":%q,"capabilities":{}}}`, v)
			default:
				w.WriteHeader(400)
				fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32600,"message":"Unsupported protocol version"}}`)
			}
		})), &asked
	}
	check := func(srv *httptest.Server) (error, string) {
		var said []string
		c := &Client{HTTP: srv.Client(), Src: fixedToken{}, Logf: func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }}
		err := c.MCPOn(context.Background(), srv.URL+"/mcp/v1")
		return err, strings.Join(said, "\n")
	}

	old, asked := serve("2025-06-18", 200)
	defer old.Close()
	if err, said := check(old); err != nil || said != "" {
		t.Fatalf("a server taking only 2025-06-18: err %v, said:\n%s", err, said)
	}
	if got := strings.Join(*asked, " | "); got != "2025-11-25 | 2025-06-18" {
		t.Errorf("asked: %s", got)
	}

	off, _ := serve("2025-11-25", 403)
	defer off.Close()
	if err, _ := check(off); err == nil {
		t.Fatal("a 403 SERVICE_DISABLED: the API taken as on")
	} else if title, _, _, ok := APIOff(err); !ok || title != "Gmail MCP" {
		t.Errorf("a 403 SERVICE_DISABLED: APIOff %q %v (%v)", title, ok, err)
	}

	cur, asked2 := serve("2025-11-25", 200)
	defer cur.Close()
	if err, said := check(cur); err != nil || said != "" || strings.Join(*asked2, " ") != "2025-11-25" {
		t.Fatalf("CONTROL: err %v, said %q, asked %v", err, said, *asked2)
	}
}
