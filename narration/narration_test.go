package narration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/timers"
)

func ev(t *testing.T, L *nlog.Log, at float64, stream, kind, key string, d any) {
	t.Helper()
	if _, err := L.Append(at, stream, kind, key, "", d, 1); err != nil {
		t.Fatal(err)
	}
}

// TestRows: what the narration takes from the log and what it drops.
func TestRows(t *testing.T) {
	L, _ := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	defer L.Close()
	ev(t, L, 10, "reasoning", "result", "lights", map[string]any{"line": "lights done: I turn the living room ceiling light on.", "status": "done", "text": "I turn the living room ceiling light on.", "rule": "light_on[L=l1]", "seq": 4, "beat": 18})
	ev(t, L, 10.1, "dialog", "tool", "", map[string]any{"name": "home_lights", "ms": 200.0, "args": map[string]any{"device": "living room ceiling light", "intent": "ON"}, "result": map[string]any{"status": "done"}})
	ev(t, L, 11, "dialog", "typed", "", map[string]any{"text": "words of the person"})                            // dropped: the person's own words
	ev(t, L, 12, "tick", "tick-relay", "", map[string]any{"what": "status", "lines": []string{"+tick_s(air) 1"}}) // dropped: the clock
	ev(t, L, 13, "tick", "tick-relay", "", map[string]any{"what": "goal", "domain": "air", "goal": "home_mode(night)"})
	ev(t, L, 14, "surprise", "surprise", "air", map[string]any{"record": 3, "reading": "the bedroom recuperator runs"})
	ev(t, L, 15, "world", "settle", "", map[string]any{}) // dropped
	ev(t, L, 16, "tick", "tick-held", "", map[string]any{"domain": "lights", "rule": "light_on", "why": "no grant: not the holder"})
	var rows []Row
	L.Read(context.Background(), 0, func(e nlog.Event) error {
		if r, ok := rowOf(e); ok {
			rows = append(rows, r)
		}
		return nil
	})
	kinds := []string{}
	for _, r := range rows {
		kinds = append(kinds, r.Kind)
	}
	if got := strings.Join(kinds, ","); got != "rule,request,route,surprise,held" {
		t.Fatalf("kinds %s", got)
	}
	if rows[0].Rule != "light_on[L=l1]" || !strings.Contains(rows[0].Text, "[asked] by move light on [L=l1]") {
		t.Fatalf("rule row %+v", rows[0])
	}
	if rows[1].At > rows[0].At { // a request is placed when it was made (logged when answered)
		t.Fatalf("request at %v after its rule's row at %v", rows[1].At, rows[0].At)
	}
	if kindOf(rows) != "surprise" || kindOf(rows[:2]) != "request" || kindOf(rows[4:]) != "held" {
		t.Fatalf("kindOf: %s %s %s", kindOf(rows), kindOf(rows[:2]), kindOf(rows[4:]))
	}
}

// TestThin: the model does not read a scene's "gets its wish" step when the thing's own row follows; the
// routes of one wish are one line; the card's rows are untouched.
func TestThin(t *testing.T) {
	rows := []Row{
		{Kind: "request", Domain: "scenes", Text: "request: Nina proposed scenes: intent \"NIGHT\" (answered done)"},
		{Kind: "route", Domain: "director", Text: "route: the director carried home_mode(night) to air"},
		{Kind: "route", Domain: "director", Text: "route: the director carried home_mode(night) to lights"},
		{Kind: "rule", Domain: "air", Rule: "fan_night[U=u1,R=r1,M=home]", Text: "air (event) [noticed] by move fan night [U=u1,R=r1,M=home]: The night scene: the living room recuperator gets its wish."},
		{Kind: "rule", Domain: "air", Rule: "sweep_night_stopped[U=u1]", Text: "air (event) [noticed] by move sweep night stopped [U=u1]: the living room recuperator is stopped: nothing to quiet for the night."},
		{Kind: "rule", Domain: "lights", Rule: "sweep_off[L=l9]", Text: "lights (event) [did] by move sweep off [L=l9]: I turn the kitchen ceiling light off for the scene."},
	}
	th := thin(rows)
	var ts []string
	for _, r := range th {
		ts = append(ts, r.Text)
	}
	got := strings.Join(ts, "\n")
	if len(th) != 4 || strings.Contains(got, "gets its wish") || !strings.Contains(got, "home_mode(night) to air, lights") || !strings.Contains(got, "nothing to quiet") {
		t.Fatalf("thin:\n%s", got)
	}
	if len(rows) != 6 {
		t.Fatal("thin changed the rows")
	}
}

func TestDid(t *testing.T) {
	for line, want := range map[string]bool{
		"I turn the hallway light on.":                                              true,
		"Nobody has been in the hallway for a while: I turn the hallway light off.": true,
		"I can't: there is no such light in this home.":                             true,
		"the desk lamp was already off.":                                            false,
		"The night scene: the floor lamp gets its wish.":                            false,
		"The light is off: my mood stays in my voice.":                              false,
		"Good night; the music was not playing.":                                    false,
	} {
		if did(line) != want {
			t.Errorf("did(%q) = %v", line, !want)
		}
	}
}

func TestGrouped(t *testing.T) {
	var rows []Row
	for i, l := range []string{"the night light", "the floor lamp", "the desk lamp"} {
		rows = append(rows, Row{At: float64(i), Domain: "lights", Kind: "rule", Rule: "sweep_kept[L=l" + string(rune('1'+i)) + "]", Text: "lights (event) by move sweep kept: " + l + " was already off."})
	}
	rows = append(rows, Row{At: 4, Domain: "lights", Kind: "rule", Rule: "sweep_off[L=l9]", Text: "lights (event) by move sweep off: I turn the hall light off."})
	g := grouped(rows)
	if len(g) != 2 || !strings.Contains(g[0], "move sweep kept [noticed] fired 3 times") || !strings.Contains(g[0], "the desk lamp was already off.") {
		t.Fatalf("grouped: %q", g)
	}
}

// switchedOn: the narration as after the person switched it on (it starts off: TestDefaultsLocal).
var switchedOn = true

// TestTell: a chain told on a fake Ollama: one sentence per chain, its rules and rows beside it; chains that
// wait while the model is busy are told together and marked so, none dropped.
func TestTell(t *testing.T) {
	var mu sync.Mutex
	var users []string
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" { // the local model is there
			w.Write([]byte(`{"models":[{"name":"gpt-oss:20b"}]}`))
			return
		}
		var b struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&b)
		u := b.Messages[len(b.Messages)-1].Content
		if strings.Contains(u, "Nothing has happened yet") {
			w.Write([]byte(`{"message":{"content":"ready"},"done":true}` + "\n"))
			return
		}
		<-gate
		mu.Lock()
		users = append(users, u)
		mu.Unlock()
		w.Write([]byte(`{"message":{"content":"I turned the "},"done":false}` + "\n" + `{"message":{"content":"light on."},"done":true}` + "\n"))
	}))
	defer srv.Close()
	L, _ := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	defer L.Close()
	var got []map[string]any
	n := &Narrator{Log: L, Domains: []string{"lights"}, Cfg: Config{On: &switchedOn, URL: srv.URL, Quiet: "50ms", Batch: 2},
		Rules: func(d string) string {
			return "Script of lights (lights): lighting\n- move light on: \"I turn {L} on.\"; needs cmd light on(L); leaves light lit(L)."
		},
		Emit: func(k string, d map[string]any) {
			if d["item"] == nil { // the state alone (the switch, where it runs)
				return
			}
			mu.Lock()
			got = append(got, d)
			mu.Unlock()
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.Run(ctx)
	time.Sleep(100 * time.Millisecond)
	now := float64(time.Now().Unix())
	chain := func(at float64) {
		ev(t, L, at, "reasoning", "result", "lights", map[string]any{"line": "lights done: I turn the desk lamp on.", "status": "done", "text": "I turn the desk lamp on.", "rule": "light_on[L=l8]"})
		time.Sleep(120 * time.Millisecond) // past the quiet: the chain ends
	}
	chain(now)     // told alone (the model holds it at the gate)
	chain(now + 1) // these two wait meanwhile:
	chain(now + 2) // told together
	close(gate)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		k := len(got)
		mu.Unlock()
		if k >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("told %d, want 2 (one alone, two together)", len(got))
	}
	first, _ := got[0]["item"].(map[string]any)
	second, _ := got[1]["item"].(map[string]any)
	if first["text"] != "I turned the light on." || first["batched"] != false {
		t.Fatalf("first %v", first)
	}
	if second["batched"] != true || second["chains"] != 2.0 || len(second["rows"].([]any)) != 2 {
		t.Fatalf("second %v", second)
	}
	rules := first["rules"].([]any)
	if len(rules) != 1 || !strings.HasPrefix(rules[0].(map[string]any)["entry"].(string), "move light on:") {
		t.Fatalf("rules %v", rules)
	}
	if !strings.Contains(users[1], "2 chains came close together") {
		t.Fatalf("batch prompt %q", users[1])
	}
	if len(got[1]["history"].([]any)) != 2 {
		t.Fatalf("history %v", got[1]["history"])
	}
}

// TestNeverThinned: a refusal, a held request, a surprise, an error and a did row always reach the model, even
// when a later row speaks of the same thing (claudia's review, 2026-12-01).
func TestNeverThinned(t *testing.T) {
	rows := []Row{
		{Kind: "rule", Domain: "lights", Status: "refused", Rule: "on_already[L=l13]", Text: "lights (result, refused) [noticed] by move on already [L=l13]: the hallway light is already on."},
		{Kind: "surprise", Domain: "lights", Rule: "watch[L=l13]", Text: "surprise (lights): the hallway light did not answer"},
		{Kind: "held", Domain: "lights", Rule: "light_on[L=l13]", Text: "held: lights's move light on waits"},
		{Kind: "error", Domain: "lights", Rule: "light_on[L=l13]", Text: "error: mapper"},
		{Kind: "rule", Domain: "lights", Rule: "sweep_off[L=l13]", Text: "lights (event) [did] by move sweep off [L=l13]: I turn the hallway light off for the scene."},
		{Kind: "rule", Domain: "lights", Rule: "vacant_off[L=l13]", Text: "lights (event) [noticed] by move vacant off [L=l13]: later."},
	}
	if th := thin(rows); len(th) != len(rows) {
		t.Fatalf("thinned %d of %d: %+v", len(rows)-len(th), len(rows), th)
	}
}

// fakeOllama answers the model list (with or without the model) and every chat with one sentence.
func fakeOllama(t *testing.T, has bool, users *[]string, mu *sync.Mutex) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			if has {
				w.Write([]byte(`{"models":[{"name":"gpt-oss:20b"}]}`))
			} else {
				w.Write([]byte(`{"models":[{"name":"qwen3:4b"}]}`))
			}
			return
		}
		var b struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		*users = append(*users, b.Messages[len(b.Messages)-1].Content)
		mu.Unlock()
		w.Write([]byte(`{"message":{"content":"Told locally."},"done":true}` + "\n"))
	}))
}

func waitFor(cond func() bool) bool {
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return false
}

// TestWhere: the tablet's config (provider auto) without the local model narrates through OpenRouter, with
// the fired rules in the call, and each sentence says where it was told; off sends nothing; local without the
// model hides the switch, with why.
func TestWhere(t *testing.T) {
	var mu sync.Mutex
	var local, remote []string
	ol := fakeOllama(t, false, &local, &mu) // this device has no gpt-oss:20b (a tablet)
	defer ol.Close()
	or := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "no key", 401)
			return
		}
		var b struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		remote = append(remote, b.Messages[1].Content)
		mu.Unlock()
		w.Write([]byte(`{"choices":[{"message":{"content":"Told through OpenRouter."}}]}`))
	}))
	defer or.Close()
	dir := t.TempDir()
	L, _ := nlog.Open(filepath.Join(dir, "nina.db"))
	defer L.Close()
	os.WriteFile(filepath.Join(dir, "openrouter.env"), []byte("OPENROUTER_API_KEY=sk-test\n"), 0o600)
	var states []State
	var told, where []string
	n := &Narrator{Log: L, Domains: []string{"lights"}, Cfg: Config{On: &switchedOn, URL: ol.URL, RemoteURL: or.URL, Key: filepath.Join(dir, "openrouter.env"), Quiet: "50ms", Provider: Auto},
		Rules: func(string) string {
			return "Script of lights (lights): lighting\n- move light on: \"I turn {L} on.\"; needs cmd light on(L); leaves light lit(L)."
		},
		Emit: func(k string, d map[string]any) {
			b, _ := json.Marshal(d["state"])
			var st State
			json.Unmarshal(b, &st)
			mu.Lock()
			states = append(states, st)
			if it, ok := d["item"].(map[string]any); ok {
				told = append(told, it["text"].(string))
				where = append(where, it["where"].(string))
			}
			mu.Unlock()
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.Run(ctx)
	last := func() State { mu.Lock(); defer mu.Unlock(); return states[len(states)-1] }
	if !waitFor(func() bool { mu.Lock(); defer mu.Unlock(); return len(states) > 0 }) {
		t.Fatal("no state told")
	}
	st := last()
	if !st.Available || !st.On || st.Using != OpenRouter || st.Model != "openai/gpt-oss-20b" || !st.LeavesDevice || st.LocalThere || !st.RemoteThere {
		t.Fatalf("a tablet without its local model: %+v", st)
	}
	chain := func() {
		ev(t, L, float64(time.Now().Unix()), "reasoning", "result", "lights", map[string]any{"line": "lights done: I turn the desk lamp on.", "status": "done", "text": "I turn the desk lamp on.", "rule": "light_on[L=l8]"})
		time.Sleep(150 * time.Millisecond)
	}
	chain()
	if !waitFor(func() bool { mu.Lock(); defer mu.Unlock(); return len(told) == 1 }) {
		t.Fatal("not told through OpenRouter")
	}
	mu.Lock()
	if told[0] != "Told through OpenRouter." || where[0] != OpenRouter || !strings.Contains(remote[0], "- lights: move light on:") || strings.Contains(remote[0], "Script of") {
		t.Fatalf("remote call: told %q, user %q", told[0], remote[0])
	}
	mu.Unlock()
	// switched off: nothing told, nothing sent
	if err := n.Action(`{"on":false}`); err != nil {
		t.Fatal(err)
	}
	chain()
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	if len(told) != 1 || len(remote) != 1 {
		t.Fatalf("off, yet told %d, sent %d", len(told), len(remote))
	}
	mu.Unlock()
	// local only, on a device without the model: not available, the switch hides, with why
	if err := n.Action(`{"on":true,"provider":"local"}`); err != nil {
		t.Fatal(err)
	}
	if st := last(); st.Available || st.Why == "" || !st.On {
		t.Fatalf("local without the model: %+v", st)
	}
	if err := n.Action(`{"provider":"cloud"}`); err == nil {
		t.Fatal("a provider that is not one was taken")
	}
	// the choice is kept in her log: a new start reads it
	n2 := &Narrator{Log: L, Cfg: Config{}}
	n2.loadSettings(context.Background())
	if n2.set.Provider != Local || !n2.set.On {
		t.Fatalf("kept settings: %+v", n2.set)
	}
}

// TestDefaultsLocal: no provider in the config is this machine's model, never OpenRouter; and whatever the provider,
// it is off until the person switches it on (the user's phone, 2026-12-01: its config says auto, its key was there,
// and the update sent 17 chains to OpenRouter that nobody had asked for).
func TestDefaultsLocal(t *testing.T) {
	L, _ := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	defer L.Close()
	n := &Narrator{Log: L}
	n.loadSettings(context.Background())
	if n.set.Provider != Local || n.set.On {
		t.Fatalf("defaults: %+v", n.set)
	}
	n = &Narrator{Log: L, Cfg: Config{Enabled: true, Provider: Auto, Key: "a key"}}
	n.loadSettings(context.Background())
	if n.set.Provider != Auto || n.set.On {
		t.Fatalf("the app's defaults: %+v", n.set)
	}
	yes := true
	n = &Narrator{Log: L, Cfg: Config{On: &yes}}
	if n.loadSettings(context.Background()); !n.set.On {
		t.Fatal("CONTROL: a config that starts it on")
	}
}

// TestLabels: a first-person refusal is its status, never did; a plain state is noticed.
func TestLabels(t *testing.T) {
	for _, c := range []struct{ status, line, want string }{
		{"refused", "I can't turn the living room light on: it does not answer.", "refused"},
		{"failed", "I turn the hall light on.", "failed"},
		{"done", "I turn the hall light on.", "asked"},
		{"", "Nobody has been in the hall for a while: I turn the hall light off.", "did"},
		{"", "the desk lamp was already off.", "noticed"},
	} {
		if got := label(c.status, c.line); got != c.want {
			t.Errorf("label(%q, %q) = %s, want %s", c.status, c.line, got, c.want)
		}
	}
}

// TestThinNamesTheVariable: a room and a lamp with the same value are not the same thing.
func TestThinNamesTheVariable(t *testing.T) {
	rows := []Row{
		{Kind: "rule", Domain: "lights", Rule: "fan_night[R=x1,M=home]", Text: "lights (event) [noticed] by move fan night [R=x1]: The night scene: the room gets its wish."},
		{Kind: "rule", Domain: "lights", Rule: "sweep_kept[L=x1]", Text: "lights (event) [noticed] by move sweep kept [L=x1]: the lamp was already off."},
	}
	if th := thin(rows); len(th) != 2 {
		t.Fatalf("R=x1 taken for L=x1: %+v", th)
	}
}

// TestCutAnswer: a stream with no done, or done at its token limit, is an error, never a sentence.
func TestCutAnswer(t *testing.T) {
	for name, body := range map[string]string{
		"no done":  `{"message":{"content":"I turned the light"}}`,
		"at limit": `{"message":{"content":"I turned the light"}}` + "\n" + `{"done":true,"done_reason":"length","message":{"content":""}}`,
		"whole":    `{"message":{"content":"I turned the light on."}}` + "\n" + `{"done":true,"done_reason":"stop","message":{"content":""}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body + "\n")) }))
		n := &Narrator{Cfg: Config{URL: srv.URL}}
		n.defaults()
		text, err := n.speak(context.Background(), "x")
		if (name == "whole") != (err == nil) {
			t.Errorf("%s: %q %v", name, text, err)
		}
		srv.Close()
	}
}

func TestNarrationKeepsRecordedFailureReasons(t *testing.T) {
	calls := make(chan struct{}, 5)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- struct{}{}
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte("weekdays")) {
			io.WriteString(w, `{"message":{"content":"I set the repeating reminder."},"done":true}`+"\n")
			return
		}
		io.WriteString(w, `{"message":{"content":"The repeat-reminder rule is disabled."},"done":true}`+"\n")
	}))
	defer srv.Close()
	n := &Narrator{Rules: func(string) string { return "" }, Cfg: Config{URL: srv.URL, Batch: 2}}
	n.defaults()
	n.set, n.state = Settings{On: true, Provider: Local}, State{Available: true, Using: Local, Model: "gpt-oss:20b"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	bad := map[string]any{"intent": "REPEAT", "at": "12:00", "every": "2031-02-14"}
	repeatReason := timers.Check("home_timers", bad)
	if !strings.Contains(repeatReason, "days I can't read") {
		t.Fatalf("the fixture missed recurrence validation: %q", repeatReason)
	}
	ev(t, L, 10, "dialog", "tool", "", map[string]any{
		"name": "attended", "args": map[string]any{"intent": "REPEAT", "slots": bad},
		"trace":  map[string]any{"call": "fixture", "target": "home_timers"},
		"result": map[string]any{"status": "error", "text": repeatReason},
	})
	badTime := map[string]any{"intent": "ALARM", "at": "after lunch"}
	timeReason := timers.Check("home_timers", badTime)
	if !strings.Contains(timeReason, "Nothing was set") {
		t.Fatalf("the fixture missed clock time validation: %q", timeReason)
	}
	ev(t, L, 11, "dialog", "tool", "", map[string]any{
		"name": "home_timers", "args": badTime,
		"result": map[string]any{"status": "error", "text": timeReason},
	})
	const providerReason = "The device provider rejected the command."
	ev(t, L, 12, "dialog", "tool", "", map[string]any{
		"name": "home_lights", "args": map[string]any{"intent": "ON"},
		"result": map[string]any{"status": "failed", "text": providerReason},
	})
	const refusalReason = "There is no item to add."
	ev(t, L, 13, "dialog", "tool", "", map[string]any{
		"name": "home_agenda", "args": map[string]any{"intent": "ADD"},
		"result": map[string]any{"status": "refused", "text": refusalReason},
	})
	ev(t, L, 14, "dialog", "tool", "", map[string]any{
		"name": "home_timers", "args": map[string]any{"intent": "REPEAT", "at": "12:00", "every": "weekdays"},
		"result": map[string]any{"status": "done", "text": "I set the repeating reminder."},
	})
	var rows []Row
	if err := L.Read(ctx, 0, func(e nlog.Event) error {
		if row, ok := rowOf(e); ok {
			rows = append(rows, row)
		}
		return nil
	}, "dialog"); err != nil || len(rows) != 5 {
		t.Fatalf("tool trace: %v, %d rows", err, len(rows))
	}
	for i := range rows {
		n.queue = append(n.queue, rows[i:i+1])
	}
	go n.teller(ctx)
	n.wake <- struct{}{}
	if !waitFor(func() bool { return len(n.History()) == 5 }) {
		t.Fatalf("expected the failed and successful reminders in order: %+v", n.History())
	}
	history := n.History()
	for i, want := range []string{repeatReason, timeReason, providerReason, refusalReason} {
		got := history[i]
		if got.Kind != "refusal" || got.Text != want || got.Model != "" {
			t.Errorf("recorded failure %d: %+v, want %q", i, got, want)
		}
	}
	if len(calls) != 1 || history[4].Text != "I set the repeating reminder." {
		t.Fatal("the successful timer no longer goes through ordinary narration")
	}
}

// TestOnlyThisMachine: a local model elsewhere is never asked, and is not available.
func TestOnlyThisMachine(t *testing.T) {
	for u, want := range map[string]bool{"http://127.0.0.1:11434": true, "http://localhost:11434": true, "http://[::1]:11434": true,
		"http://203.0.113.7:11434": false, "http://ollama.lan:11434": false} {
		if loopback(u) != want {
			t.Errorf("loopback(%s) != %v", u, want)
		}
	}
	n := &Narrator{Cfg: Config{URL: "http://203.0.113.7:11434"}}
	n.defaults()
	if _, err := n.speak(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "not this machine") {
		t.Fatalf("asked another host: %v", err)
	}
}

// TestFile: narration.jsonl is the owner's (0600, also when it was made before) and bounded (moved aside past FileMax).
func TestFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "narration.jsonl")
	os.WriteFile(f, []byte(strings.Repeat("x", FileMax+1)), 0o644)
	n := &Narrator{Cfg: Config{File: f}}
	n.publish(Told{Text: "x"})
	st, err := os.Stat(f)
	if err != nil || st.Mode().Perm() != 0o600 || st.Size() > 4096 {
		t.Fatalf("%v %v %v", st.Mode().Perm(), st.Size(), err)
	}
	if _, err := os.Stat(f + ".1"); err != nil {
		t.Fatalf("the full file was not moved aside: %v", err)
	}
}

// TestBacklogBounded: chains waiting together go out in prompts of at most MaxRows rows, in order, none dropped.
func TestBacklogBounded(t *testing.T) {
	var mu sync.Mutex
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			w.Write([]byte(`{"models":[{"name":"gpt-oss:20b"}]}`))
			return
		}
		var b struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		sizes = append(sizes, strings.Count(b.Messages[1].Content, "\n"))
		mu.Unlock()
		w.Write([]byte(`{"message":{"content":"ok"},"done":true}` + "\n"))
	}))
	defer srv.Close()
	n := &Narrator{Rules: func(string) string { return "" }, Cfg: Config{URL: srv.URL, Batch: 2}}
	n.defaults()
	n.set, n.state = Settings{On: true, Provider: Local}, State{Available: true, Using: Local, Model: "gpt-oss:20b"}
	var told []Told
	n.Emit = func(k string, d map[string]any) {
		if it, ok := d["item"].(map[string]any); ok {
			mu.Lock()
			told = append(told, Told{Chains: int(it["chains"].(float64))})
			mu.Unlock()
		}
	}
	for c := 0; c < 10; c++ { // ten night scenes waiting: 10 x 60 rows
		var ch []Row
		for i := 0; i < 60; i++ {
			ch = append(ch, Row{Seq: int64(c*100 + i), At: float64(c*100 + i), Domain: "lights", Kind: "rule", Text: fmt.Sprintf("lights (event) [noticed]: row %d", i)})
		}
		n.queue = append(n.queue, ch)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.teller(ctx)
	n.wake <- struct{}{}
	if !waitFor(func() bool { mu.Lock(); defer mu.Unlock(); return len(sizes) >= 3 }) {
		t.Fatalf("told %d calls", len(sizes))
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	total := 0
	for _, x := range told {
		total += x.Chains
	}
	if total != 10 {
		t.Fatalf("chains told %d of 10 (%v)", total, told)
	}
	for _, s := range sizes {
		if s > MaxRows+10 {
			t.Fatalf("a prompt of %d rows", s)
		}
	}
}

// recorder is a transport that records every host asked and answers like Ollama without the model.
type recorder struct {
	mu    sync.Mutex
	hosts []string
}

func (r *recorder) RoundTrip(q *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.hosts = append(r.hosts, q.URL.Host)
	r.mu.Unlock()
	body := `{"models":[{"name":"qwen3:4b"}]}` // Ollama is there, without the model
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

// TestNothingConfiguredNeverLeaves: a config that names no provider (Pascal's, the Pis', any device but the
// tablet and the phone) never contacts OpenRouter, even with Ollama missing the model and an OpenRouter key on
// the device; her settings cannot choose it either.
func TestNothingConfiguredNeverLeaves(t *testing.T) {
	dir := t.TempDir()
	L, _ := nlog.Open(filepath.Join(dir, "nina.db"))
	defer L.Close()
	os.WriteFile(filepath.Join(dir, "openrouter.env"), []byte("OPENROUTER_API_KEY=sk-test\n"), 0o600)
	rec := &recorder{}
	var states []State
	var mu sync.Mutex
	n := &Narrator{Log: L, Domains: []string{"lights"}, HTTP: &http.Client{Transport: rec},
		Cfg:   Config{Key: filepath.Join(dir, "openrouter.env"), RemoteURL: "https://openrouter.example", Quiet: "50ms"},
		Rules: func(string) string { return "Script of lights (lights): lighting" },
		Emit: func(k string, d map[string]any) {
			b, _ := json.Marshal(d["state"])
			var st State
			json.Unmarshal(b, &st)
			mu.Lock()
			states = append(states, st)
			mu.Unlock()
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.Run(ctx)
	if !waitFor(func() bool { mu.Lock(); defer mu.Unlock(); return len(states) > 0 }) {
		t.Fatal("no state")
	}
	ev(t, L, float64(time.Now().Unix()), "reasoning", "result", "lights", map[string]any{"line": "lights done: I turn the desk lamp on.", "status": "done", "text": "I turn the desk lamp on.", "rule": "light_on[L=l8]"})
	time.Sleep(300 * time.Millisecond)
	for _, p := range []string{`{"provider":"openrouter"}`, `{"provider":"auto"}`} {
		if err := n.Action(p); err == nil {
			t.Errorf("her settings chose %s on a device whose config names none", p)
		}
	}
	n.Action(`{"on":true}`)
	time.Sleep(100 * time.Millisecond)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, h := range rec.hosts {
		if h != "127.0.0.1:11434" {
			t.Fatalf("asked %s (all: %v)", h, rec.hosts)
		}
	}
	if n.key != "" {
		t.Fatal("the OpenRouter key was read")
	}
	mu.Lock()
	defer mu.Unlock()
	if st := states[len(states)-1]; st.Available || st.RemoteAllowed || st.RemoteThere || st.Provider != Local {
		t.Fatalf("state: %+v", st)
	}
}

// TestRemoteKeepsTheirWords: what goes to OpenRouter has the request's verb, domain and device, and none of the
// person's other words, in the request or in any line.
func TestRemoteKeepsTheirWords(t *testing.T) {
	L, _ := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	defer L.Close()
	ev(t, L, 10, "dialog", "tool", "", map[string]any{"name": "home_timers", "ms": 100.0,
		"args": map[string]any{"intent": "SET", "minutes": 20.0, "subject": "call the dentist about Maria"}, "result": map[string]any{"status": "done"}})
	ev(t, L, 10.2, "reasoning", "result", "timers", map[string]any{"line": "timers done: I set a timer for call the dentist about Maria.", "status": "done",
		"text": "I set a timer for call the dentist about Maria.", "rule": "timer_set[T=t1]"})
	var rows []Row
	L.Read(context.Background(), 0, func(e nlog.Event) error {
		if r, ok := rowOf(e); ok {
			rows = append(rows, r)
		}
		return nil
	})
	var all []string
	for _, r := range Remote(rows) {
		all = append(all, r.Text)
	}
	got := strings.Join(all, "\n")
	if strings.Contains(got, "dentist") || strings.Contains(got, "Maria") || !strings.Contains(got, "timers SET") || !strings.Contains(got, "(its words stay on the device)") {
		t.Fatalf("sent:\n%s", got)
	}
	if !strings.Contains(rows[1].Text, "dentist") { // on this device the card keeps them
		t.Fatal("the local rows lost the words")
	}
}

func TestAsked(t *testing.T) {
	r := asked([]Row{{Text: "lights (result, done) [asked] by move light on [L=l1]: I turn the living room ceiling light on."}})[0]
	if r.Text != "lights (result, done) [asked] by move light on [L=l1]: I asked for this (sent to the device, not yet confirmed): turn the living room ceiling light on." {
		t.Fatal(r.Text)
	}
}

// TestUnconfirmed: a unit that ignores a command (B01-C02). The world's surprise is said in words, without its
// expectation's kind ("probabilistic" was told as a reading received), its copy for the Metis loop is not a row,
// and the request a command answered reads as sent, not done (it was told as "which will start").
func TestUnconfirmed(t *testing.T) {
	L, _ := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	defer L.Close()
	ev(t, L, 10, "reasoning", "result", "air", map[string]any{"line": "air done: I start the living room ventilation.", "status": "done", "text": "I start the living room ventilation.", "rule": "air_on[U=u2]", "seq": 4, "beat": 2})
	ev(t, L, 10.1, "dialog", "tool", "", map[string]any{"name": "home_air", "ms": 500.0, "args": map[string]any{"device": "living room ventilation", "intent": "ON"}, "result": map[string]any{"status": "done"}})
	ev(t, L, 25, "surprise", "surprise", "world", map[string]any{"key": "u2.power", "kind": "probabilistic", "why": "commanded on, no reading after 15 s"})
	ev(t, L, 25, "surprise", "dropped", "world", map[string]any{"id": "20261201T154313-6f4492"})
	var rows []Row
	L.Read(context.Background(), 0, func(e nlog.Event) error {
		if r, ok := rowOf(e); ok {
			rows = append(rows, r)
		}
		return nil
	})
	if len(rows) != 3 || rows[2].Kind != "surprise" {
		t.Fatalf("rows %+v", rows)
	}
	s := rows[2].Text
	if strings.Contains(s, "probabilistic") || !strings.Contains(s, "u2.power did not change as expected") || !strings.Contains(s, "may not have") {
		t.Fatalf("surprise %q", s)
	}
	c := row(t, "surprise", "surprise", "conversation", map[string]any{"key": "living room ventilation", "kind": "probabilistic", "why": `heard "was off", believed "was not on"`})
	if strings.Contains(c.Text, "No reading confirms") || !strings.Contains(c.Text, "about living room ventilation: heard") {
		t.Fatalf("the conversation's surprise told as the world's: %q", c.Text)
	}
	// the source is in its row, also where its words stay on the device; and the doctrine calls no surprise a reading
	// (claudia, 2026-12-01: every one was "a reading no rule expected", and a model may then name a sensor)
	if got := Remote([]Row{c})[0].Text; got != "surprise (conversation)" {
		t.Errorf("the conversation's surprise as it leaves the device: %q", got)
	}
	if strings.Contains(Instructions, "reading no rule expected") || !strings.Contains(Instructions, `from "conversation" it came up while talking`) {
		t.Error("the doctrine does not tell a conversation's surprise from a reading")
	}
	m := asked(rows)
	if !strings.Contains(m[1].Text, "sent to the device, not confirmed") || strings.Contains(m[1].Text, "answered done") {
		t.Fatalf("request %q", m[1].Text)
	}
	if !strings.Contains(m[0].Text, "not yet confirmed") {
		t.Fatalf("asked %q", m[0].Text)
	}
	if rows[1].Text != m[1].Text && !strings.Contains(rows[1].Text, "answered done") { // the card keeps the row as logged
		t.Fatalf("card row %q", rows[1].Text)
	}
}

// TestACutPromptIsToldByItsRows: Ollama cuts a prompt past num_ctx to about half without a word (0.40.14: 4098 of
// 8192 kept), and answers from what is left. The tokens it evaluated, against the bytes sent, show it: the chain is
// then not told from a model's answer. A whole prompt's answer is told. CONTROL: with the guard removed
// the cut prompt's answer is told as if whole.
func TestACutPromptIsToldByItsRows(t *testing.T) {
	user := strings.Repeat("row the kitchen ventilation began ", 1200) // 40.8 kB: about 8,700 tokens
	for name, c := range map[string]struct {
		kept int
		cut  bool
	}{"cut": {4098, true}, "whole": {8700, false}, "not reported": {0, false}} {
		body := `{"message":{"content":"I started the ventilation."}}` + "\n" +
			fmt.Sprintf(`{"done":true,"done_reason":"stop","prompt_eval_count":%d,"message":{"content":""}}`, c.kept)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body + "\n")) }))
		n := &Narrator{Cfg: Config{URL: srv.URL}}
		n.defaults()
		text, err := n.speak(context.Background(), user)
		srv.Close()
		if c.cut != (err != nil) || c.cut == (text != "") {
			t.Errorf("%s (kept %d): %q %v", name, c.kept, text, err)
		}
		if c.cut && !strings.Contains(err.Error(), "cut") {
			t.Errorf("%s: the error does not say it was cut: %v", name, err)
		}
	}
}

// TestTheCardIsToldInThePersonsLanguage: her telling is English (her voice's "why?" and the record read it: the user,
// 2026-12-15, Nina is English inside); her screens' card, which reaches the person with no voice between, gets the
// line rendered in the config's language. None set (English): one call, nothing rendered. Romanian: the second call renders
// Shown in Romanian, and Text stays English. CONTROL: with no rendering (localized false), a Romanian config's card
// gets no Shown and shows the English.
func TestTheCardIsToldInThePersonsLanguage(t *testing.T) {
	for _, lang := range []string{"English", "Romanian"} {
		var asked []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			asked = append(asked, string(body))
			line := "I turned on the kitchen light."
			if bytes.Contains(body, []byte("You render one line")) {
				line = "Am aprins lumina din bucătărie."
			}
			fmt.Fprintf(w, `{"message":{"content":%q},"done":true,"done_reason":"stop","prompt_eval_count":120}`+"\n", line)
		}))
		n := &Narrator{Rules: func(string) string { return "" }, Cfg: Config{URL: srv.URL, Lang: map[string]string{"English": "", "Romanian": "Romanian"}[lang]}}
		n.defaults()
		n.set, n.state = Settings{On: true, Provider: Local}, State{Available: true, Using: Local, Model: "gpt-oss:20b"}
		rows := []Row{{Seq: 1, At: 1, Domain: "lights", Kind: "request", Status: "done", Verb: "ON", Device: "kitchen light",
			Text: "lights (request) ON kitchen light: done"}}
		n.tell(context.Background(), [][]Row{rows})
		srv.Close()
		h := n.History()
		if len(h) != 1 {
			t.Fatalf("%s: told %d", lang, len(h))
		}
		got := h[0]
		if got.Text != "I turned on the kitchen light." || !strings.Contains(asked[0], "in English") {
			t.Errorf("%s: her telling is not English: %q", lang, got.Text)
		}
		switch lang {
		case "English":
			if len(asked) != 1 || got.Shown != "" {
				t.Errorf("English: %d calls, shown %q (want one call, nothing rendered)", len(asked), got.Shown)
			}
		case "Romanian":
			if len(asked) != 2 || got.Shown != "Am aprins lumina din bucătărie." || !strings.Contains(asked[1], "Romanian") {
				t.Errorf("Romanian: %d calls, shown %q", len(asked), got.Shown)
			}
		}
	}
}
