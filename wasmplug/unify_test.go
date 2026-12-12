package wasmplug

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/taste"
)

// A pulled socket (pull.go) serves an exchange inside one call: the module opens it, takes its open event, says
// something, takes the answer, closes it, all in one tool call, its events never pushed to its nina_recv. Closed, it is
// gone. CONTROL: Pull is yes or no.
func TestAPulledSocketsExchangeIsInsideOneCall(t *testing.T) {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_required"}`))
		for {
			_, b, err := c.ReadMessage()
			if err != nil {
				return
			}
			c.WriteMessage(websocket.TextMessage, append([]byte("echo "), b...))
		}
	}))
	defer srv.Close()
	p := loadedWith(t, Config{})
	spec := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/websocket\n\nPull: yes\n"
	got := tool(t, p, "pull", `{"spec": `+jsonString(spec)+`, "send": "{\"type\":\"auth\"}", "n": "3"}`)
	want := "1 \n2 {\"type\":\"auth_required\"}\n2 echo {\"type\":\"auth\"}\nafter close: fail sock_recv: no pulled socket"
	if !strings.HasPrefix(got, want) {
		t.Fatalf("its exchange:\n%s\nwant\n%s", got, want)
	}
	if got := tool(t, p, "events", `{}`); strings.Contains(got, "auth_required") {
		t.Fatalf("a pulled socket's frame was pushed to nina_recv: %s", got)
	}
	// nothing more comes: its wait ends with a timeout, the socket still open until closed
	if got := tool(t, p, "pull", `{"spec": `+jsonString(spec)+`, "n": "3"}`); !strings.Contains(got, "fail timeout") {
		t.Fatalf("a wait for nothing: %s", got)
	}
	if got := tool(t, p, "pull", `{"spec": `+jsonString(strings.Replace(spec, "yes", "maybe", 1))+`, "n": "1"}`); !strings.Contains(got, "Pull is yes or no") {
		t.Fatalf("Pull: maybe: %s", got)
	}
}

// Her taste (taste.go): a module registers its items, prefers one, and asks what to offer; Nina's taste when she gives
// one (her world's), else one of the plugin's own.
func TestAModuleAsksHerTaste(t *testing.T) {
	for _, hers := range []bool{false, true} {
		mem := taste.NewMemory()
		c := Config{}
		if hers {
			c.Taste = func() taste.Client { return mem }
		}
		p := loadedWith(t, c)
		for _, id := range []string{"amber", "white"} {
			if got := tool(t, p, "taste", `{"req": "register {\"id\":\"colour:bedroom:`+id+`\",\"kind\":\"colour\",\"name\":\"`+id+`\",\"tags\":[\"`+id+`\"]}"}`); got != "" {
				t.Fatalf("register: %q", got)
			}
		}
		for i := 0; i < 5; i++ {
			tool(t, p, "taste", `{"req": "prefer {\"id\":\"colour:bedroom:amber\",\"part\":\"evening\",\"delta\":1}"}`)
		}
		got := tool(t, p, "taste", `{"req": "select {\"kind\":\"colour\",\"tags\":[\"amber\"],\"part\":\"evening\"}"}`)
		if !strings.Contains(got, `"id":"colour:bedroom:amber"`) || !strings.Contains(got, `"p":`) {
			t.Fatalf("select (hers %v): %s", hers, got)
		}
		_, inHers := mem.Get("colour:bedroom:amber")
		if inHers != hers {
			t.Fatalf("her taste has the item: %v, want %v", inHers, hers)
		}
		if got := tool(t, p, "taste", `{"req": "select {\"kind\":\"scene\"}"}`); got != "error: none" {
			t.Fatalf("a kind with no items: %q", got)
		}
		if got := tool(t, p, "taste", `{"req": "like it"}`); !strings.Contains(got, "register, prefer or select") {
			t.Fatalf("CONTROL: %q", got)
		}
	}
	var _ sw.Choice
}

// A sign-in Nina holds (token.go): the module gets an access token by the sign-in's name, never its file. CONTROL: no
// sign-in, a name she has none of, one its manifest does not name, and the file refused to data_get (read as before by a
// module that names no sign-in).
func TestAModuleGetsAnAccessTokenNotItsSignIn(t *testing.T) {
	var renewed bool
	p := loadedWith(t, Config{SignIns: []string{"google", "github"}, Token: func(_ context.Context, name string, renew bool) (string, error) {
		if name != "google" {
			return "", errors.New("no sign-in " + name)
		}
		renewed = renew
		return "ya29.access", nil
	}, Project: func(name string) string {
		return map[string]string{"google": "p-tasks"}[name]
	}})
	// the project its calls count on (x-goog-user-project), by the sign-in's name; none known: nothing
	if got := tool(t, p, "token", `{"spec": "google project"}`); got != "p-tasks" {
		t.Fatalf("token project: %q", got)
	}
	if got := tool(t, p, "token", `{"spec": "github project"}`); got != "" {
		t.Fatalf("token project, none known: %q", got)
	}
	if got := tool(t, p, "token", `{"spec": "dropbox project"}`); !strings.Contains(got, "names no sign-in dropbox") {
		t.Fatalf("CONTROL the project of a sign-in its manifest does not name: %q", got)
	}
	if got := tool(t, p, "token", `{"spec": "google"}`); got != "ya29.access" || renewed {
		t.Fatalf("token: %q (renewed %v)", got, renewed)
	}
	if got := tool(t, p, "token", `{"spec": "google renew"}`); got != "ya29.access" || !renewed {
		t.Fatalf("token renew: %q (renewed %v)", got, renewed)
	}
	if got := tool(t, p, "token", `{"spec": "github"}`); got != "error: token: no sign-in github" {
		t.Fatalf("CONTROL another name: %q", got)
	}
	for _, name := range []string{"google-token.json", "google-token.json.prev"} {
		if got := tool(t, p, "data", `{"name": "`+name+`"}`); !strings.Contains(got, "a sign-in Nina holds") {
			t.Fatalf("CONTROL data_get %s: %q", name, got)
		}
	}
	if got := tool(t, p, "token", `{"spec": "dropbox"}`); !strings.Contains(got, "names no sign-in dropbox") {
		t.Fatalf("CONTROL a sign-in its manifest does not name: %q", got)
	}
	q := loadedWith(t, Config{})
	if got := tool(t, q, "token", `{"spec": "google project"}`); !strings.Contains(got, "no sign-in for plugins") {
		t.Fatalf("CONTROL none held, its project: %q", got)
	}
	if got := tool(t, q, "token", `{"spec": "google"}`); !strings.Contains(got, "no sign-in for plugins") {
		t.Fatalf("CONTROL none held: %q", got)
	}
	// a module whose manifest names no sign-in (google-services ≤ 0.7.0) reads its own file as before
	if got := tool(t, q, "data", `{"name": "google-token.json"}`); strings.Contains(got, "error") {
		t.Fatalf("an older module's own file: %q", got)
	}
}
