package narration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

const fakeKey = "AFakeKeyOfNobody12345"

type fakeGoogle struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	urls   []string
	keys   []string
	answer func(w http.ResponseWriter, r *http.Request)
}

func (f *fakeGoogle) set(a func(http.ResponseWriter, *http.Request)) {
	f.mu.Lock()
	f.answer = a
	f.mu.Unlock()
}

func (f *fakeGoogle) calls() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.bodies) }

// googled is a narrator that the person switched on for Google, with a key, on a fake Google.
func googled(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) (*Narrator, *fakeGoogle, string) {
	t.Helper()
	f := &fakeGoogle{answer: answer}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies, f.urls, f.keys = append(f.bodies, string(b)), append(f.urls, r.URL.String()), append(f.keys, r.Header.Get("x-goog-api-key"))
		answer := f.answer
		f.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(f.Close)
	dir := t.TempDir()
	key := filepath.Join(dir, "gemini.key")
	if err := os.WriteFile(key, []byte(fakeKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	L, err := nlog.Open(filepath.Join(dir, "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { L.Close() })
	// URL: no local model (a port nothing listens on), whatever this machine runs: Google's own failures are told as rows
	n := &Narrator{Log: L, Rules: func(string) string { return "" }, Cfg: Config{Enabled: true, Provider: Google, GoogleKey: key, GoogleURL: f.URL,
		URL: "http://127.0.0.1:1", File: filepath.Join(dir, "narration.jsonl")}}
	n.defaults()
	n.loadSettings(context.Background())
	n.check(context.Background())
	if n.set.On || n.set.Provider != Google {
		t.Fatalf("it starts as %+v, want google and off", n.set)
	}
	if err := n.Action(`{"on":true}`); err != nil {
		t.Fatal(err)
	}
	return n, f, key
}

func saying(parts ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"candidates":[{"content":{"parts":[%s],"role":"model"},"finishReason":"STOP"}]}`, strings.Join(parts, ","))
	}
}

func chainOf(t *testing.T) []Row {
	t.Helper()
	return []Row{
		row(t, "dialog", "tool", "", map[string]any{"name": "home_timers", "ms": 10.0, "result": map[string]any{"status": "done"},
			"args":  map[string]any{"intent": "SET", "subject": "the SECRET cake", "device": "the SECRET lamp", "evidence": "ORIGINAL SOURCE WORDS"},
			"trace": map[string]any{"call": "call-1", "turn": 1, "words": "ORIGINAL SOURCE WORDS"}}),
		row(t, "reasoning", "result", "lights", map[string]any{"rule": "light_on[L=l1]", "status": "done", "text": "I turn the hall light on.", "line": "I turn the hall light on."}),
		row(t, "surprise", "surprise", "conversation", map[string]any{"key": "the SECRET door", "why": `heard "SECRET", believed "closed"`}),
	}
}

func (n *Narrator) last(t *testing.T) Told {
	t.Helper()
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.history) == 0 {
		t.Fatal("nothing was told")
	}
	return n.history[len(n.history)-1]
}

// Gemma's answer has two parts, an empty thought first (all 23 of the measured answers): only what is not thought is
// told. Google gets the rows as the local model does, the rules' own words too (the user, 2026-12-05), the key in its
// header alone.
func TestGoogleTellsWhatIsNotThought(t *testing.T) {
	for what, c := range map[string][]string{
		"an empty thought first":    {`{"text":"","thought":true}`, `{"text":"I asked the hall light to turn on."}`},
		"a thought with words":      {`{"text":"The user wants SECRETS","thought":true}`, `{"text":"I asked the hall light to turn on."}`},
		"two parts of one answer":   {`{"text":"I asked the hall light "}`, `{"text":"to turn on."}`},
		"a thought after the words": {`{"text":"I asked the hall light to turn on."}`, `{"text":"done thinking","thought":true}`},
	} {
		n, f, _ := googled(t, saying(c...))
		n.tell(context.Background(), [][]Row{chainOf(t)})
		got := n.last(t)
		if got.Text != "I asked the hall light to turn on." || got.Where != Google || got.Model != "gemma-4-26b-a4b-it" || got.Err != "" {
			t.Errorf("%s: %+v", what, got)
		}
		if f.calls() != 1 || f.keys[0] != fakeKey || strings.Contains(f.urls[0], fakeKey) || !strings.HasSuffix(f.urls[0], "/models/gemma-4-26b-a4b-it:generateContent") {
			t.Errorf("%s: %d calls, %q", what, f.calls(), f.urls)
		}
		sent := f.bodies[0]
		if strings.Contains(sent, fakeKey) || strings.Contains(sent, "ORIGINAL SOURCE WORDS") {
			t.Errorf("%s: the key or source words are in the body", what)
		}
		for _, want := range []string{"hall light", "turn the hall light on.", "the SECRET cake", "request: Nina proposed timers", `\"intent\":\"SET\"`, `"thinkingLevel":"minimal"`, `"maxOutputTokens":512`} {
			if want == "home_timers" {
				want = "timers SET"
			}
			if !strings.Contains(sent, want) {
				t.Errorf("CONTROL, %s: %q was not sent: %s", what, want, sent)
			}
		}
	}
}

// No answer, for whatever reason: one call, and the chain's own full rows, told by nobody. Nothing is made up, and
// nothing of what Google sent is shown.
func TestGoogleWithNoAnswerTellsTheRows(t *testing.T) {
	quick(t)
	status := func(code int, body string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code); io.WriteString(w, body) }
	}
	ok := func(body string) func(http.ResponseWriter, *http.Request) { return status(200, body) }
	for what, c := range map[string]struct {
		answer func(http.ResponseWriter, *http.Request)
		calls  int  // 3: asked again after its pauses
		stops  bool // nothing is asked until the settings or the key change
	}{
		"cut off":        {ok(`{"candidates":[{"content":{"parts":[{"text":"I asked MADE UP"}]},"finishReason":"MAX_TOKENS"}]}`), 1, false},
		"unfinished":     {ok(`{"candidates":[{"content":{"parts":[{"text":"MADE UP"}]}}]}`), 1, false},
		"blocked":        {ok(`{"promptFeedback":{"blockReason":"SAFETY"}}`), 1, false},
		"refused":        {ok(`{"candidates":[{"finishReason":"SAFETY"}]}`), 1, false},
		"no candidates":  {ok(`{"candidates":[]}`), 1, false},
		"empty":          {ok(`{"candidates":[{"content":{"parts":[{"text":" \n"}]},"finishReason":"STOP"}]}`), 1, false},
		"only a thought": {ok(`{"candidates":[{"content":{"parts":[{"text":"MADE UP","thought":true}]},"finishReason":"STOP"}]}`), 1, false},
		"not JSON":       {ok(`MADE UP ` + fakeKey), 1, false},
		"400":            {status(400, `{"error":{"message":"MADE UP `+fakeKey+`"}}`), 1, true},
		"401":            {status(401, "MADE UP"), 1, true},
		"403":            {status(403, "MADE UP"), 1, true},
		"404":            {status(404, "MADE UP"), 1, true},
		"408":            {status(408, "MADE UP"), 3, false},
		"413":            {status(413, "MADE UP"), 1, false},
		"422":            {status(422, "MADE UP"), 1, false},
		"429":            {status(429, "MADE UP"), 3, false},
		"429, says 70 s": {status(429, `{"error":{"details":[{"@type":"x"},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"70s"}]}}`), 1, false},
		"429, says days": {status(429, `{"error":{"details":[{"retryDelay":"99h"}]}}`), 1, false},
		"503":            {status(503, "MADE UP"), 3, false},
		"slow": {func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}, 1, false},
		"a dropped line": {func(w http.ResponseWriter, _ *http.Request) { c, _, _ := w.(http.Hijacker).Hijack(); c.Close() }, 3, false},
	} {
		n, f, key := googled(t, c.answer)
		n.tell(context.Background(), [][]Row{chainOf(t)})
		got := n.last(t)
		if got.Err == "" || got.Model != "" || got.Where != Google || f.calls() != c.calls {
			t.Errorf("%s: %+v, %d calls, want %d", what, got, f.calls(), c.calls)
		}
		if !strings.Contains(got.Text, "SECRET cake") || !strings.Contains(got.Text, "hall light") || strings.Contains(got.Text, "MADE UP") || strings.Contains(got.Err, "MADE UP") {
			t.Errorf("%s: not its own full rows: %q (%s)", what, got.Text, got.Err)
		}
		if !strings.Contains(got.Text, "not yet confirmed") {
			t.Errorf("%s: a command that was only sent does not say so: %q", what, got.Text)
		}
		n.check(context.Background())
		if st := n.Status(); c.stops == st.Available || c.stops && !strings.Contains(st.Why, "refused") {
			t.Errorf("%s: her screens: available %v, %q", what, st.Available, st.Why)
		}
		for _, s := range []any{got, n.Status()} {
			if b, _ := json.Marshal(s); strings.Contains(string(b), fakeKey) {
				t.Errorf("%s: the key is in %s", what, b)
			}
		}
		if b, _ := os.ReadFile(n.Cfg.File); strings.Contains(string(b), fakeKey) {
			t.Errorf("%s: the key is in her narration's file", what)
		}
		if !c.stops { // the next chain is asked about at once: nothing is held back
			before := f.calls()
			f.set(saying(`{"text":"Told."}`))
			from := time.Now()
			n.tell(context.Background(), [][]Row{chainOf(t)})
			if got := n.last(t); f.calls() != before+1 || got.Text != "Told." || time.Since(from) > time.Second {
				t.Errorf("%s: the next chain was held back (%d calls, %v): %+v", what, f.calls()-before, time.Since(from), got)
			}
		}
		if c.stops { // not asked again with this key; with another, or the settings saved again, it is
			if _, sent, _ := n.speakGoogle(context.Background(), "m", "s", "u"); sent || f.calls() != 1 {
				t.Errorf("%s: asked again with a refused key", what)
			}
			os.WriteFile(key, []byte("AnotherFakeKey"), 0o600)
			if n.refusal() != "" {
				t.Errorf("%s: another key is refused too", what)
			}
			os.WriteFile(key, []byte(fakeKey), 0o600)
			if n.refusal() == "" {
				t.Errorf("CONTROL, %s: the refused key is taken again", what)
			}
			if err := n.Action(`{"on":true}`); err != nil || n.refusal() != "" {
				t.Errorf("%s: the settings saved again: %v %q", what, err, n.refusal())
			}
		}
	}
}

// Off, or with no key: nothing is sent.
func TestGoogleIsNotAskedWithoutAYes(t *testing.T) {
	n, f, key := googled(t, saying(`{"text":"Told."}`))
	if err := n.Action(`{"on":false}`); err != nil {
		t.Fatal(err)
	}
	n.tell(context.Background(), [][]Row{chainOf(t)})
	if f.calls() != 0 || len(n.history) != 0 {
		t.Errorf("off: %d calls, told %d", f.calls(), len(n.history))
	}
	n.Action(`{"on":true}`)
	os.Remove(key)
	n.tell(context.Background(), [][]Row{chainOf(t)})
	if got := n.last(t); f.calls() != 0 || got.Where != "here" || got.Model != "" {
		t.Errorf("no key: %d calls, %+v", f.calls(), got)
	}
	if n.check(context.Background()); n.Status().Available || !strings.Contains(n.Status().Why, "no Gemini key") {
		t.Errorf("no key: %+v", n.Status())
	}
	os.WriteFile(key, []byte(fakeKey), 0o600) // saved later: no restart
	if n.check(context.Background()); !n.Status().Available || !n.Status().LeavesDevice {
		t.Errorf("a key saved later: %+v", n.Status())
	}
	n.tell(context.Background(), [][]Row{chainOf(t)})
	if f.calls() != 1 || n.last(t).Text != "Told." {
		t.Errorf("CONTROL: with a yes and a key: %d calls, %+v", f.calls(), n.last(t))
	}
}

// Switched off during a call: the call ends, and neither its answer nor the chain is shown. Nothing is held.
func TestGoogleSwitchedOffDuringACall(t *testing.T) {
	began, ended := make(chan struct{}), make(chan struct{})
	n, f, _ := googled(t, func(w http.ResponseWriter, r *http.Request) {
		close(began)
		select {
		case <-r.Context().Done():
			close(ended)
		case <-time.After(5 * time.Second):
			saying(`{"text":"Too late."}`)(w, r)
		}
	})
	done := make(chan struct{})
	go func() { n.tell(context.Background(), [][]Row{chainOf(t)}); close(done) }()
	<-began
	if st := n.Status(); !st.On { // her screens are answered meanwhile: no lock is held by the call
		t.Error("CONTROL: it is off")
	}
	if err := n.Action(`{"on":false}`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []chan struct{}{done, ended} {
		select {
		case <-c:
		case <-time.After(3 * time.Second):
			t.Fatal("the call went on after it was switched off")
		}
	}
	if len(n.history) != 0 || f.calls() != 1 {
		t.Errorf("told %d, %d calls", len(n.history), f.calls())
	}
}

// An old choice of OpenRouter, switched on, is no yes to Google: google, off, and nothing sent. A yes to Google is kept.
func TestAnOldChoiceIsNoYesToGoogle(t *testing.T) {
	for _, old := range []Settings{{On: true, Provider: Auto}, {On: true, Provider: OpenRouter, Remote: "openai/gpt-oss-20b"}, {On: false, Provider: Auto}} {
		n, f, _ := googled(t, saying(`{"text":"Told."}`))
		n.Log.Append(float64(time.Now().Unix()), "narration", "settings", "", "", old, 1)
		n.loadSettings(context.Background())
		n.check(context.Background())
		if n.set.On || n.set.Provider != Google {
			t.Errorf("%+v became %+v", old, n.set)
		}
		n.tell(context.Background(), [][]Row{chainOf(t)})
		if f.calls() != 0 {
			t.Errorf("%+v: %d calls to Google", old, f.calls())
		}
		for _, p := range []string{OpenRouter, Auto} {
			if err := n.Action(`{"provider":"` + p + `"}`); err == nil {
				t.Errorf("%s may be chosen here", p)
			}
		}
	}
	n, _, _ := googled(t, saying(`{"text":"Told."}`))
	if n.loadSettings(context.Background()); !n.set.On || n.set.Provider != Google {
		t.Errorf("CONTROL: the yes to Google was not kept: %+v", n.set)
	}
	n = &Narrator{Log: n.Log, Cfg: Config{Provider: Local}} // the same log where the config says local
	if n.loadSettings(context.Background()); n.set.Provider != Local {
		t.Errorf("google, where the config does not say so: %+v", n.set)
	}
	if err := n.Action(`{"provider":"google"}`); err == nil {
		t.Error("google may be chosen where the config does not say so")
	}
}

// quick makes the pauses and the time of one try short.
func quick(t *testing.T) {
	t.Helper()
	d, p := googleTimeout, googlePauses
	t.Cleanup(func() { googleTimeout, googlePauses = d, p })
	googleTimeout, googlePauses = 200*time.Millisecond, []time.Duration{20 * time.Millisecond, 50 * time.Millisecond}
}

// A failure that may pass: a pause, and it is asked again in the same words; a 429's own delay is kept to.
func TestGooglePausesAndAsksAgain(t *testing.T) {
	if len(googlePauses) != 2 || googlePauses[0] != 2*time.Second || googlePauses[1] != 5*time.Second || googleWaitMax != time.Minute {
		t.Errorf("the pauses: %v, at most %v", googlePauses, googleWaitMax)
	}
	quick(t)
	for what, c := range map[string]struct {
		fails []string // each failed try's status and body
		least time.Duration
	}{
		"a 503":                 {[]string{"503 "}, 20 * time.Millisecond},
		"two 503s":              {[]string{"503 ", "503 "}, 70 * time.Millisecond},
		"a 500, then a 429":     {[]string{"500 ", "429 "}, 70 * time.Millisecond},
		"a 429 that says 0.3 s": {[]string{`429 {"error":{"details":[{"retryDelay":"0.3s"}]}}`}, 300 * time.Millisecond},
	} {
		n, f, _ := googled(t, nil)
		f.set(func(w http.ResponseWriter, r *http.Request) {
			try := f.calls()
			if try > len(c.fails) {
				saying(`{"text":"","thought":true}`, `{"text":"Told."}`)(w, r)
				return
			}
			code, body, _ := strings.Cut(c.fails[try-1], " ")
			st, _ := strconv.Atoi(code)
			w.WriteHeader(st)
			io.WriteString(w, body)
		})
		from := time.Now()
		n.tell(context.Background(), [][]Row{chainOf(t)})
		took := time.Since(from)
		if got := n.last(t); got.Text != "Told." || got.Err != "" || got.Model == "" || f.calls() != len(c.fails)+1 || took < c.least || took > c.least+time.Second {
			t.Errorf("%s: %d calls in %v (at least %v): %+v", what, f.calls(), took, c.least, got)
		}
		for _, b := range f.bodies {
			if b != f.bodies[0] {
				t.Errorf("%s: asked again in other words", what)
			}
		}
	}
	// switched off during a pause: it ends at once, and is not asked again
	googlePauses = []time.Duration{5 * time.Second, 5 * time.Second}
	asked := make(chan struct{}, 3)
	n, f, _ := googled(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503); asked <- struct{}{} })
	done := make(chan struct{})
	go func() { n.tell(context.Background(), [][]Row{chainOf(t)}); close(done) }()
	<-asked
	time.Sleep(50 * time.Millisecond)
	n.Action(`{"on":false}`)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the pause went on after it was switched off")
	}
	if len(n.history) != 0 || f.calls() != 1 {
		t.Errorf("told %d, %d calls", len(n.history), f.calls())
	}
}

// Nothing here slows or limits the calls: chains one after another are each asked about at once, and what comes
// during a call is told together. None is lost.
func TestGoogleIsNotThrottled(t *testing.T) {
	n, f, _ := googled(t, saying(`{"text":"Told."}`))
	from := time.Now()
	for range 40 {
		n.tell(context.Background(), [][]Row{chainOf(t)})
	}
	if d := time.Since(from); f.calls() != 40 || d > 5*time.Second {
		t.Errorf("40 chains: %d calls in %v", f.calls(), d)
	}
	n, f, _ = googled(t, saying(`{"text":"Told."}`))
	const chains = 300
	for i := range chains {
		r := chainOf(t)[1]
		r.Seq = int64(i + 1)
		n.queue = append(n.queue, []Row{r})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.teller(ctx)
	n.wake <- struct{}{}
	got, next := 0, int64(1)
	for i := 0; i < 200 && got != chains; i++ {
		time.Sleep(20 * time.Millisecond)
		b, _ := os.ReadFile(n.Cfg.File)
		got, next = 0, 1
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var x Told
			if json.Unmarshal([]byte(l), &x) != nil {
				continue
			}
			if got += x.Chains; x.SeqFrom != next || x.Text != "Told." {
				t.Fatalf("from %d, want %d: %+v", x.SeqFrom, next, x)
			}
			next = x.SeqTo + 1
		}
	}
	if got != chains || f.calls() < 2 {
		t.Errorf("%d of %d chains told, in %d calls", got, chains, f.calls())
	}
}

// A redirect is not followed, on any host: Go would send x-goog-api-key on to another one, and take its answer for
// Gemma's (claudia's review, run). It is no answer, and nothing of where it points is kept.
func TestGoogleIsNeverRedirected(t *testing.T) {
	quick(t)
	for _, code := range []int{301, 302, 303, 307, 308} {
		for _, host := range []string{"localhost", "127.0.0.1"} { // another host, and the same
			var mu sync.Mutex
			var got []string
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				mu.Lock()
				got = append(got, r.Method+" key="+r.Header.Get("x-goog-api-key")+" "+string(b))
				mu.Unlock()
				saying(`{"text":"MADE UP"}`)(w, r)
			}))
			to := strings.Replace(other.URL, "127.0.0.1", host, 1) + "/THE-OTHER-PLACE"
			n, f, _ := googled(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", to)
				w.WriteHeader(code)
			})
			n.tell(context.Background(), [][]Row{chainOf(t)})
			told := n.last(t)
			mu.Lock()
			if len(got) != 0 {
				t.Errorf("%d to %s: it was followed: %.80q", code, host, got)
			}
			mu.Unlock()
			if f.calls() != 1 || told.Model != "" || told.Err == "" || !strings.Contains(told.Text, "hall light") {
				t.Errorf("%d to %s: %d calls, %+v", code, host, f.calls(), told)
			}
			kept, _ := os.ReadFile(n.Cfg.File)
			b, _ := json.Marshal([]any{told, n.Status()})
			for _, no := range []string{fakeKey, "THE-OTHER-PLACE", "MADE UP"} {
				if strings.Contains(string(b)+string(kept), no) {
					t.Errorf("%d to %s: %q is kept", code, host, no)
				}
			}
			if n.HTTP.CheckRedirect != nil {
				t.Error("the other providers' client was changed")
			}
			other.Close()
		}
	}
}

// The key never goes out in clear text: https, or this machine (a test).
func TestGoogleNeedsHTTPS(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://generativelanguage.googleapis.com/v1beta": true, "http://127.0.0.1:1/x": true, "http://localhost:1": true, "http://[::1]:1": true,
		"http://generativelanguage.googleapis.com/v1beta": false, "http://192.168.1.2": false, "http://localhost.example.com": false,
		"ftp://127.0.0.1": false, "//127.0.0.1": false, "127.0.0.1:1": false, "": false, "https://": false,
	} {
		if got := safeForKey(url); got != ok {
			t.Errorf("%q: %v, want %v", url, got, ok)
		}
	}
	n, f, _ := googled(t, saying(`{"text":"Told."}`))
	n.Cfg.GoogleURL = "http://nina.invalid/v1beta"
	n.tell(context.Background(), [][]Row{chainOf(t)})
	if got := n.last(t); f.calls() != 0 || got.Where != "here" || !strings.Contains(got.Err, "https") {
		t.Errorf("%d calls, %+v", f.calls(), got)
	}
}

// Switched off, or away from Google, just before the call is made: it is not made, and nothing is shown.
func TestGoogleSwitchedOffJustBeforeACall(t *testing.T) {
	for _, change := range []string{`{"on":false}`, `{"provider":"local"}`, ""} {
		n, f, _ := googled(t, saying(`{"text":"Told."}`))
		beforeCall = func() {
			if change != "" {
				n.Action(change)
			}
		}
		n.tell(context.Background(), [][]Row{chainOf(t)})
		beforeCall = nil
		if want := map[bool]int{true: 1, false: 0}[change == ""]; f.calls() != want || len(n.history) != want {
			t.Errorf("%q: %d calls, %d told, want %d (with none: the control)", change, f.calls(), len(n.history), want)
		}
	}
}

// Google unavailable (Pascal, 2026-12-05: Gemma's 503 all morning): with this machine's model there, the chain is told
// here, marked as told here, the failure kept; nothing of it was told by Google. CONTROL: without a local model, the rows.
func TestGoogleUnavailableIsToldHere(t *testing.T) {
	quick(t)
	var chats int
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"gpt-oss:20b"}]}`)
		case "/api/chat":
			chats++
			io.WriteString(w, `{"message":{"content":"I set your cake timer and turned the hall light on."},"done":false}`+"\n"+`{"message":{"content":""},"done":true,"done_reason":"stop"}`+"\n")
		}
	}))
	t.Cleanup(ollama.Close)
	n, f, _ := googled(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	n.Cfg.URL, n.Cfg.Model = ollama.URL, "gpt-oss:20b"
	n.check(context.Background())
	if !n.Status().LocalThere {
		t.Fatal("the fake local model is not seen")
	}
	n.tell(context.Background(), [][]Row{chainOf(t)})
	got := n.last(t)
	if got.Where != "here" || got.Model != "gpt-oss:20b" || !strings.Contains(got.Text, "hall light on") || !strings.Contains(got.Err, "503") ||
		!strings.Contains(got.Err, "told on this machine instead") || chats != 1 || f.calls() != 3 {
		t.Fatalf("told %+v (chats %d, Google asked %d times)", got, chats, f.calls())
	}
	n.Cfg.URL = "http://127.0.0.1:1" // CONTROL: no local model
	n.check(context.Background())
	n.tell(context.Background(), [][]Row{chainOf(t)})
	if got := n.last(t); got.Where != Google || got.Model != "" || !strings.Contains(got.Text, "hall light") {
		t.Errorf("without a local model: %+v", got)
	}
}

// Switched off, or away from Google, while Google answers: the late answer is not shown. CONTROL: with no switch, it
// is. A refusal of the call itself (HTTP 401) is no switch: that chain is told, as its rows
// (TestGoogleWithNoAnswerTellsTheRows; a goroutine's check made it untold on a loaded runner).
func TestGoogleSwitchedOffWhileItAnswers(t *testing.T) {
	for _, change := range []string{`{"on":false}`, `{"provider":"local"}`, ""} {
		var n *Narrator
		answer := saying(`{"text":"Told."}`)
		n, f, _ := googled(t, func(w http.ResponseWriter, r *http.Request) {
			if change != "" {
				n.Action(change)
			}
			answer(w, r)
		})
		n.tell(context.Background(), [][]Row{chainOf(t)})
		if want := map[bool]int{true: 1, false: 0}[change == ""]; f.calls() != 1 || len(n.history) != want {
			t.Errorf("%q: %d calls, %d told, want 1 call and %d told (with none: the control)", change, f.calls(), len(n.history), want)
		}
	}
}
