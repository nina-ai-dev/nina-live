package narration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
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
	ev(t, L, 16, "tick", "tick-held", "", map[string]any{"domain": "media", "rule": "tv_on", "why": "no grant: not the holder"})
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
	if rows[0].Rule != "light_on[L=l1]" || !strings.Contains(rows[0].Text, "[did] by move light on [L=l1]") {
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
		{Kind: "request", Domain: "scenes", Text: "request: the person asked scenes {\"intent\":\"NIGHT\"} (answered done)"},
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

// TestTell: a chain told on a fake Ollama: one sentence per chain, its rules and rows beside it; chains that
// wait while the model is busy are told together and marked so, none dropped.
func TestTell(t *testing.T) {
	var mu sync.Mutex
	var users []string
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	n := &Narrator{Log: L, Domains: []string{"lights"}, Cfg: Config{URL: srv.URL, Quiet: "50ms", Batch: 2},
		Rules: func(d string) string {
			return "Script of lights (lights): lighting\n- move light on: \"I turn {L} on.\"; needs cmd light on(L); leaves light lit(L)."
		},
		Emit: func(k string, d map[string]any) { mu.Lock(); got = append(got, d); mu.Unlock() }}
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
