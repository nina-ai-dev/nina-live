package ivxaudio

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeService speaks the port as ivx-hmi audiod/README.md (4d15911) gives it: the client's Hello (the fixture's), the
// service's Hello, answers with the request's id before the events they cause.
type fakeService struct {
	t     *testing.T
	ln    *net.UnixListener
	mu    sync.Mutex
	conn  *net.UnixConn
	ops   []string
	hello string
	lease int
}

func serve(t *testing.T) *fakeService {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audio.sock")
	ln, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeService{t: t, ln: ln}
	t.Cleanup(func() { ln.Close() })
	go f.accept()
	return f
}

func (f *fakeService) path() string { return f.ln.Addr().String() }

func (f *fakeService) send(m map[string]any) {
	b, _ := json.Marshal(m)
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	if c != nil {
		c.Write(b)
	}
}

func (f *fakeService) accept() {
	for {
		c, err := f.ln.AcceptUnix()
		if err != nil {
			return
		}
		f.mu.Lock()
		if f.conn != nil { // a newer connection takes over from the older
			f.conn.Close()
		}
		f.conn = c
		f.mu.Unlock()
		go f.serveConn(c)
	}
}

func (f *fakeService) serveConn(c *net.UnixConn) {
	buf := make([]byte, 4096)
	for first := true; ; first = false {
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		var m map[string]any
		json.Unmarshal(buf[:n], &m)
		op, _ := m["op"].(string)
		if first && op == "Hello" {
			f.mu.Lock()
			f.hello, _ = m["client"].(string)
			f.mu.Unlock()
			f.send(map[string]any{"event": "Hello", "version": 1, "epoch": "1", "client": m["client"]})
			continue
		}
		f.mu.Lock()
		f.ops = append(f.ops, strings.TrimSpace(op+" "+str(m["intent"])+str(m["mode"])))
		f.mu.Unlock()
		a := map[string]any{"id": m["id"], "reason": "None"}
		switch op {
		case "RegisterStream":
			if m["stream"] != "mpd" {
				a["reason"] = "UnknownStream"
			}
			a["role"] = "Music"
		case "RequestFocus":
			f.mu.Lock()
			f.lease++
			l := f.lease
			f.mu.Unlock()
			a["lease"], a["state"] = l, "Pending"
			f.send(a)
			f.send(map[string]any{"event": "FocusStateChanged", "revision": 1, "lease": l, "stream": "mpd", "state": "Active", "notice": "Granted", "reason": "None", "resume": false})
			continue
		}
		f.send(a)
	}
}

func str(v any) string { s, _ := v.(string); return s }

func (f *fakeService) focus(state, notice, reason string, resume bool) {
	f.mu.Lock()
	l := f.lease
	f.mu.Unlock()
	f.send(map[string]any{"event": "FocusStateChanged", "revision": 2, "lease": l, "stream": "mpd", "state": state, "notice": notice, "reason": reason, "resume": resume})
}

type events struct {
	mu sync.Mutex
	l  []string
}

func (e *events) add(b []byte) { e.mu.Lock(); e.l = append(e.l, string(b)); e.mu.Unlock() }

func (e *events) wait(t *testing.T, n int) []string {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		e.mu.Lock()
		if len(e.l) >= n {
			out := append([]string(nil), e.l...)
			e.mu.Unlock()
			return out
		}
		e.mu.Unlock()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	t.Fatalf("events: %v, wanted %d", e.l, n)
	return nil
}

// The module's ops become the port's requests, and the service's decisions become the module's events: granted,
// ducked on and off, paused, resumed with its flag, a pause's Pending not told, another source's Revoked told as lost
// and the lease gone; the person's stop sends Stopped then ReleaseFocus.
func TestTheModulesAudioOnThePort(t *testing.T) {
	f := serve(t)
	ev := &events{}
	c := New(Options{Socket: f.path(), Stream: "mpd", Hello: "web-radio", Event: ev.add})
	defer c.Close()
	ctx := context.Background()
	if got, err := c.Do(ctx, "focus", ""); err != nil || got != `{"state":"waiting"}` {
		t.Fatalf("focus: %q %v", got, err)
	}
	ev.wait(t, 1)
	if _, err := c.Do(ctx, "intent", "playing"); err != nil {
		t.Fatal(err)
	}
	f.focus("Active", "LossTransientCanDuck", "None", false)
	f.focus("Active", "Restored", "None", true) // the end of a duck: resume true there too (ivx-plugin's note)
	f.focus("Suspended", "LossTransient", "None", false)
	f.focus("Pending", "None", "None", false)
	f.focus("Active", "Restored", "None", true)
	got := ev.wait(t, 5)
	want := []string{`{"event":"granted"}`, `{"event":"ducked","on":true}`, `{"event":"ducked","on":false}`, `{"event":"paused"}`, `{"event":"resumed","resume":true}`}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("the module was told %v", got)
	}
	if s, _ := c.Do(ctx, "state", ""); s != `{"held":true,"state":"granted"}` {
		t.Fatalf("state: %s", s)
	}
	f.focus("Revoked", "Loss", "Preempted", false)
	if got := ev.wait(t, 6); got[5] != `{"event":"lost","why":"Another source is playing."}` {
		t.Fatalf("revoked: %v", got)
	}
	if s, _ := c.Do(ctx, "state", ""); s != `{"held":false,"state":""}` {
		t.Fatalf("after a loss: %s", s)
	}
	if _, err := c.Do(ctx, "focus", ""); err != nil {
		t.Fatal(err)
	}
	ev.wait(t, 7)
	c.Do(ctx, "intent", "stopped")
	c.Do(ctx, "release", "")
	f.mu.Lock()
	ops, hello := strings.Join(f.ops, "|"), f.hello
	f.mu.Unlock()
	if hello != "web-radio" || ops != "RegisterStream|RequestFocus GAIN|ReportPlaybackIntent Playing|RequestFocus GAIN|ReportPlaybackIntent Stopped|ReleaseFocus" {
		t.Fatalf("hello %q, the service heard %s", hello, ops)
	}
}

// Refusals come back in the service's word; an intent outside the four is refused before it is sent; with no service
// the op fails in words; the service going away while a lease is held tells the module it is lost.
func TestRefusalsAndAServiceThatGoes(t *testing.T) {
	ctx := context.Background()
	f := serve(t)
	ev := &events{}
	c := New(Options{Socket: f.path(), Stream: "speech", Hello: "web-radio", Event: ev.add})
	if _, err := c.Do(ctx, "focus", ""); err == nil || !strings.Contains(err.Error(), "refused RegisterStream: UnknownStream") {
		t.Fatalf("unknown stream: %v", err)
	}
	if _, err := c.Do(ctx, "intent", "louder"); err == nil || !strings.Contains(err.Error(), `intent "louder"`) {
		t.Fatalf("intent: %v", err)
	}
	c.Close()
	if _, err := New(Options{Socket: filepath.Join(t.TempDir(), "none"), Stream: "mpd"}).Do(ctx, "focus", ""); err == nil ||
		err.Error() != "the audio service is not there" {
		t.Fatalf("no service: %v", err)
	}
	g := New(Options{Socket: f.path(), Stream: "mpd", Hello: "web-radio", Event: ev.add})
	defer g.Close()
	g.Do(ctx, "focus", "")
	ev.wait(t, 1)
	f.mu.Lock()
	f.conn.Close()
	f.mu.Unlock()
	if got := ev.wait(t, 2); got[1] != `{"event":"lost","why":"The car's audio went away."}` {
		t.Fatalf("%v", got)
	}
}

// A held lease is renewed while the module answers, and not once it has stopped answering (so the service lets it
// expire). CONTROL: nothing renewed with no lease.
func TestRenewedOnlyWhileItsModuleAnswers(t *testing.T) {
	f := serve(t)
	ev := &events{}
	var mu sync.Mutex
	alive := time.Now()
	c := New(Options{Socket: f.path(), Stream: "mpd", Hello: "web-radio", Event: ev.add, Renew: 20 * time.Millisecond, Fresh: 100 * time.Millisecond,
		Alive: func() time.Time { mu.Lock(); defer mu.Unlock(); return alive }})
	defer c.Close()
	count := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return strings.Count(strings.Join(f.ops, "|"), "RenewFocus")
	}
	c.Do(context.Background(), "intent", "stopped") // connected, no lease
	time.Sleep(80 * time.Millisecond)
	if n := count(); n != 0 {
		t.Fatalf("renewed with no lease: %d", n)
	}
	c.Do(context.Background(), "focus", "")
	ev.wait(t, 1)
	for deadline := time.Now().Add(2 * time.Second); count() < 2; time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		alive = time.Now()
		mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("not renewed while its module answers: %d", count())
		}
	}
	mu.Lock()
	alive = time.Now().Add(-time.Hour)
	mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	n := count()
	time.Sleep(150 * time.Millisecond)
	if m := count(); m != n {
		t.Fatalf("renewed for a module that does not answer: %d then %d", n, m)
	}
}

// A module that calls an op inside an event gets its answer: events are told from a goroutine of their own, not from
// the reader that brings answers (ivx-plugin, s-5a657c06 step 5: on a pause the radio reported its intent inside the
// event and waited out its 5 s deadline). Events stay in the order the service sent them, the inner ops' included.
func TestAnOpInsideAnEventIsAnswered(t *testing.T) {
	f := serve(t)
	var c *Client
	var mu sync.Mutex
	var seen []string
	ctx := context.Background()
	c = New(Options{Socket: f.path(), Stream: "mpd", Hello: "web-radio", Event: func(b []byte) {
		ictx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, err := c.Do(ictx, "intent", "playing")
		mu.Lock()
		seen = append(seen, string(b)+" "+map[bool]string{true: "answered", false: "unanswered"}[err == nil])
		mu.Unlock()
	}})
	defer c.Close()
	if _, err := c.Do(ctx, "focus", ""); err != nil {
		t.Fatal(err)
	}
	waitSeen := func(want int) {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			n := len(seen)
			mu.Unlock()
			if n >= want {
				return
			}
		}
	}
	// the fake service sends its grant in a packet of its own after the answer: the test's next events, sent once the
	// answer is read, could reach the socket before it (4 in 300 runs, 2026-12-25); a real service orders its own
	waitSeen(1)
	f.focus("Active", "LossTransientCanDuck", "None", false)
	f.focus("Suspended", "LossTransient", "None", false)
	waitSeen(3)
	mu.Lock()
	defer mu.Unlock()
	want := `{"event":"granted"} answered|{"event":"ducked","on":true} answered|{"event":"paused"} answered`
	if strings.Join(seen, "|") != want {
		t.Fatalf("the module saw %v", seen)
	}
}
