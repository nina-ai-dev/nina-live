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

// Her setup check of a Google MCP server (Gmail, Drive, Contacts) that refuses the stateless form's protocol version
// (Gmail's, 2026-12-18: 400 "Unsupported protocol version") still finds the API on, and says the session form's version
// the server takes (offered newest first: one refused, the next agreed). CONTROL: a server that takes the stateless
// form is asked nothing more, and no version is said.
func TestHerSetupCheckSaysTheMCPVersionTheServerTakes(t *testing.T) {
	serve := func(stateless bool) (*httptest.Server, *[]string) {
		var asked []string
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			v := r.Header.Get("MCP-Protocol-Version")
			if strings.Contains(string(b), `"initialize"`) {
				v = strings.SplitN(strings.SplitN(string(b), `"protocolVersion":"`, 2)[1], `"`, 2)[0]
			}
			asked = append(asked, v)
			switch {
			case stateless && v == "2026-07-28", !stateless && v == "2025-06-18":
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":%q,"tools":[]}}`, v)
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

	old, asked := serve(false)
	defer old.Close()
	err, said := check(old)
	if err != nil || !strings.Contains(said, "MCP protocol version 2025-06-18 agreed") || !strings.Contains(said, "stateless form refused") {
		t.Fatalf("a server taking only 2025-06-18: err %v, said:\n%s", err, said)
	}
	if got := strings.Join(*asked, " "); got != "2026-07-28 2025-11-25 2025-06-18" {
		t.Errorf("versions offered: %s", got)
	}

	cur, asked2 := serve(true)
	defer cur.Close()
	if err, said := check(cur); err != nil || said != "" || len(*asked2) != 1 {
		t.Fatalf("CONTROL: err %v, said %q, asked %v", err, said, *asked2)
	}
}
