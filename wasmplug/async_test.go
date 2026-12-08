package wasmplug

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ended waits until each of the requests ids has ended: the guest's "ended" lines ("id kind first bytes").
func ended(t *testing.T, p *Plugin, ids ...string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := tool(t, p, "ended", "{}")
		all := true
		for _, id := range ids {
			all = all && endedOf(got, id)
		}
		if all || time.Now().After(deadline) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func endedOf(lines, id string) bool {
	return strings.HasPrefix(lines, id+" ") || strings.Contains(lines, "\n"+id+" ")
}

// A long poll through http_start never freezes the module: while the server holds the request (Telegram's getUpdates
// waits for a message, up to its timeout), its tools answer at once; the answer then comes to nina_recv as "STATUS\n"
// and the body (kind 5), its Nina-Timeout header Nina's own (not sent). A request past its wait ends as a failure
// (kind 6) without its URL (it may carry a secret: a bot's token); a cancelled one says nothing more; an answer larger
// than the module's in-buffer is refused with its size (kind 4); five at once are refused.
func TestALongPollDoesNotFreezeTheModule(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var headers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		headers = append(headers, r.Header.Get("X-From")+"|"+r.Header.Get("Nina-Timeout"))
		mu.Unlock()
		switch r.URL.Path {
		case "/botSECRET/getUpdates":
			select {
			case <-release:
				w.Write([]byte(`{"ok":true,"result":[{"update_id":7}]}`))
			case <-r.Context().Done():
			}
		case "/big":
			w.Write([]byte(strings.Repeat("x", 100<<10)))
		case "/never":
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	defer close(release)
	p := loadedWith(t, Config{})
	id := tool(t, p, "start", `{"url":"`+srv.URL+`/botSECRET/getUpdates","wait":"10"}`)
	if _, err := strconv.Atoi(id); err != nil {
		t.Fatalf("start: %q", id)
	}
	t0 := time.Now()
	for i := 0; i < 20; i++ {
		if got := tool(t, p, "echo", `{"text":"still here"}`); got != "still here" {
			t.Fatalf("its tool while the poll waits: %q", got)
		}
	}
	if err := p.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Errorf("20 tool calls and a tick took %v while a poll waited", d)
	}
	if got := tool(t, p, "ended", "{}"); got != "" {
		t.Errorf("ended before its answer: %q", got)
	}
	release <- struct{}{}
	if got := ended(t, p, id); got != id+` 5 200`+"\n"+`{"ok":true,"result":[{"update_id":7}]}`+"\n" {
		t.Errorf("its answer: %q", got)
	}
	mu.Lock()
	if len(headers) != 1 || headers[0] != "the guest|" {
		t.Errorf("headers sent: %q (Nina-Timeout is hers)", headers)
	}
	mu.Unlock()

	never := tool(t, p, "start", `{"url":"`+srv.URL+`/never","wait":"1"}`)
	big := tool(t, p, "start", `{"url":"`+srv.URL+`/big"}`)
	cancelled := tool(t, p, "start", `{"url":"`+srv.URL+`/never","wait":"1"}`)
	if got := tool(t, p, "cancel", `{"id":"`+cancelled+`"}`); got != "0" {
		t.Errorf("cancel: %q", got)
	}
	got := ended(t, p, never, big)
	for _, want := range []string{never + " 6 no answer in 1s\n", big + " 4 needs 102404 bytes\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	time.Sleep(1200 * time.Millisecond)
	if got := tool(t, p, "ended", "{}"); endedOf(got, cancelled) {
		t.Errorf("a cancelled request ended: %q", got)
	}

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := l.Addr().String()
	l.Close()
	failed := tool(t, p, "start", `{"url":"http://`+dead+`/botSECRET/getUpdates"}`)
	got = ended(t, p, failed)
	if !strings.Contains(got, failed+" 6 ") || strings.Contains(got, "SECRET") {
		t.Errorf("a failure's reason: %q", got)
	}
	if got := tool(t, p, "start", `{"url":"`+srv.URL+`/never","wait":"301"}`); !strings.Contains(got, "Nina-Timeout: 1 to 300") {
		t.Errorf("a wait too long: %q", got)
	}
	for i := 0; i < MaxRequests; i++ {
		tool(t, p, "start", `{"url":"`+srv.URL+`/never","wait":"5"}`)
	}
	if got := tool(t, p, "start", `{"url":"`+srv.URL+`/never"}`); !strings.Contains(got, "4 requests under way already") {
		t.Errorf("a fifth: %q", got)
	}
	t1 := time.Now()
	p.Close(context.Background())
	if d := time.Since(t1); d > 2*time.Second {
		t.Errorf("closing with four requests under way took %v", d)
	}
}

// A request's end delivered to nina_recv allocates nothing on her side once warm (the contract's rule for a call
// between them; net/http's own request is not a call between them). CONTROL: a delivery counts as one end each time.
func TestARequestsDeliveryAllocatesNothing(t *testing.T) {
	p := loadedWith(t, Config{})
	tool(t, p, "ends", "{}")
	pd := &pending{body: []byte(`{"ok":true,"result":[]}`), cancel: func() {}}
	deliver := func() {
		p.mu.Lock()
		if p.a.reqs == nil {
			p.a.reqs = map[uint32]*pending{}
		}
		p.a.free = p.a.free[:0]
		pd.id = 900
		p.a.reqs[900] = pd
		p.mu.Unlock()
		p.deliverHTTP(pd, 200, false, "")
	}
	deliver()
	deliver()
	if a := testing.AllocsPerRun(100, deliver); a != 0 {
		t.Errorf("%v allocations a delivered answer", a)
	}
	if got := tool(t, p, "ends", "{}"); got != "103" {
		t.Errorf("CONTROL: %s ends counted, want 103", got)
	}
}

// chat_in: a channel plugin's message reaches her (Config.Chat), and her word on it comes back; a module that is no
// channel is refused, and so is a message she refuses.
func TestChatInReachesHer(t *testing.T) {
	var got []string
	p := loadedWith(t, Config{Chat: func(msg string) (string, error) {
		if strings.Contains(msg, "bad") {
			return "", errors.New("chat_in: a message's kind")
		}
		got = append(got, msg)
		return "answering", nil
	}})
	if r := tool(t, p, "chat", `{"msg":"{\"chat\":\"42\",\"kind\":\"direct\",\"id\":\"1\",\"text\":\"hi\"}"}`); r != "answering" {
		t.Errorf("chat_in: %q", r)
	}
	if len(got) != 1 || got[0] != `{"chat":"42","kind":"direct","id":"1","text":"hi"}` {
		t.Errorf("she got %q", got)
	}
	if r := tool(t, p, "chat", `{"msg":"bad"}`); r != "error: chat_in: a message's kind" {
		t.Errorf("refused: %q", r)
	}
	q := loadedWith(t, Config{})
	if r := tool(t, q, "chat", `{"msg":"{}"}`); !strings.Contains(r, "not a channel plugin") {
		t.Errorf("not a channel: %q", r)
	}
}
