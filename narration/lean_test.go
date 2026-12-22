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

	nlog "github.com/nina-ai-dev/nina-core/log"
)

// TestTheLocalModelGetsTheChainsMovesNotTheScripts: the lean prompt (revisor, 2026-12-15). Her local model's system
// prompt is the instructions alone, no domain's script; the chain's own moves go with the chain, each once; the
// context is 8192 by default, and the language is named only in the request's last line.
func TestTheLocalModelGetsTheChainsMovesNotTheScripts(t *testing.T) {
	var mu sync.Mutex
	type call struct {
		system, user string
		ctx          float64
	}
	var calls []call
	ol := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			w.Write([]byte(`{"models":[{"name":"gpt-oss:20b"}]}`))
			return
		}
		var b struct {
			Messages []struct{ Role, Content string }
			Options  map[string]any
		}
		json.NewDecoder(r.Body).Decode(&b)
		c := call{user: b.Messages[len(b.Messages)-1].Content}
		for _, m := range b.Messages {
			if m.Role == "system" {
				c.system += m.Content
			}
		}
		c.ctx, _ = b.Options["num_ctx"].(float64)
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		w.Write([]byte(`{"message":{"content":"Told locally."},"done":true}` + "\n"))
	}))
	defer ol.Close()
	L, _ := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	defer L.Close()
	var told []string
	n := &Narrator{Log: L, Domains: []string{"lights", "air"}, Cfg: Config{On: &switchedOn, URL: ol.URL, Quiet: "50ms", Provider: Local},
		Rules: func(d string) string {
			return map[string]string{
				"lights": "Script of lights (lights): lighting\n- move light on: \"I turn {L} on.\"; needs cmd light on(L); leaves light lit(L).",
				"air":    "Script of air (air): airing\n- move sweep night stopped: \"{U} is stopped: nothing to quiet for the night.\"; needs mode(night); leaves nothing.",
			}[d]
		},
		Emit: func(k string, d map[string]any) {
			if it, ok := d["item"].(map[string]any); ok {
				mu.Lock()
				told = append(told, it["text"].(string))
				mu.Unlock()
			}
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.Run(ctx)
	time.Sleep(100 * time.Millisecond)
	ev(t, L, float64(time.Now().Unix()), "reasoning", "result", "lights", map[string]any{"line": "lights done: I turn the desk lamp on.", "status": "done", "text": "I turn the desk lamp on.", "rule": "light_on[L=l8]"})
	if !waitFor(func() bool { mu.Lock(); defer mu.Unlock(); return len(told) == 1 }) {
		t.Fatal("not told locally")
	}
	mu.Lock()
	defer mu.Unlock()
	c := calls[len(calls)-1]
	if c.system != Instructions || strings.Contains(c.system, "Script of") {
		t.Errorf("the system prompt holds more than the instructions (%d chars)", len(c.system))
	}
	if !strings.Contains(c.user, "- lights: move light on:") || strings.Contains(c.user, "sweep night stopped") {
		t.Errorf("the chain's own moves, and only them: %q", c.user)
	}
	if c.ctx != 8192 {
		t.Errorf("num_ctx %v, want 8192", c.ctx)
	}
	if !strings.HasSuffix(strings.TrimSpace(c.user), "Tell this chain to the person in English, in one or two sentences.") ||
		strings.Contains(Instructions, "English") {
		t.Errorf("the language is named only in the request's last line")
	}
}

// TestAnAskedLineNotInTheFirstPersonIsStillAsked: music's "Something you like now: jazz radio." is a command sent, not
// confirmed; told bare, the lean prompt said "it started playing" 3 of 3 (revisor's held-out set, 2026-12-15).
func TestAnAskedLineNotInTheFirstPersonIsStillAsked(t *testing.T) {
	r := asked([]Row{{Text: "music (result, done) [asked] by move play liked [S=jazz_radio]: Something you like now: jazz radio."}})[0]
	if !strings.Contains(r.Text, "]: I asked for this (sent to the device, not yet confirmed): Something you like now: jazz radio.") {
		t.Fatalf("%q", r.Text)
	}
	plain := asked([]Row{{Text: "music (result, done) [did] by move volume set: I set the volume to 30."}})[0]
	if strings.Contains(plain.Text, "asked for this") {
		t.Fatalf("a row that is not asked was framed as asked: %q", plain.Text)
	}
}
