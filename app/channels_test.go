package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A channel module (module: {channel: telegram}) carries only its transport: what it tells through chat_in is hers
// (kept in her store, shown, answered as her channel layer decides), and her answer goes out through its /chat/send.
// Her home card's switch (chat_set answering) says whether she answers; her tasks read the chat
// (chat_read). CONTROL: with the switch off she keeps the message but does not answer; a card's plugin_call cannot
// reach its /chat/send; a process's chat_in without its token is refused.
func TestAChannelModuleIsOnHerChannelLayer(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "plugin.yaml"), []byte(`name: chan
module:
  wasm: guest.wasm
  channel: telegram
  mcp: true
  tools:
    - {name: chat, description: a message in, input_schema: {type: object}}
`), 0o644)
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", filepath.Join(root, "bin", "guest.wasm"), ".")
	cmd.Dir = "../wasmplug/testdata/guest"
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the guest: %v\n%s", err, b)
	}
	lg := &logs{}
	var mu sync.Mutex
	var goals, events []string
	p := &procs{logf: lg.logf, data: filepath.Join(t.TempDir(), "plugins-data"), tool: func(t tasks.Tool) tasks.Tool { return t },
		task: func(ctx context.Context, goal string) (string, error) {
			mu.Lock()
			goals = append(goals, goal)
			mu.Unlock()
			return "Hi Ana, it is sunny.", nil
		},
		event: func(kind string, data map[string]any) {
			mu.Lock()
			events = append(events, kind+" "+asString(data["plugin"])+" "+asString(data["event"]))
			mu.Unlock()
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.start(ctx, []Plugin{{Name: "chan", Path: root}})
	for i := 0; i < 600; i++ {
		if st := p.Status(); len(st) == 1 && st[0].State == "ready" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if st := p.Status(); len(st) != 1 || st[0].State != "ready" {
		t.Fatalf("not ready: %+v %q", st, lg.l)
	}
	in := func(msg string) string {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "chat", "arguments": map[string]any{"msg": msg}}})
		resp, err := pluginHTTP.Post("http://chan"+moduleHost+"/mcp", "application/json", strings.NewReader(string(b)))
		if err != nil {
			return "error: " + err.Error()
		}
		defer resp.Body.Close()
		a, _ := io.ReadAll(resp.Body)
		return string(a)
	}
	msg := `{"chat":"42","chat_name":"Ana","kind":"direct","id":"1","sender":"42","from":"Ana","text":"weather?"}`
	if _, err := p.Action("chat_set", `{"channel":"telegram","answering":false}`); err != nil {
		t.Fatal(err)
	}
	if got := in(msg); !strings.Contains(got, "kept: her answering switch off") {
		t.Errorf("her switch off: %s", got)
	}
	if _, err := p.Action("chat_set", `{"channel":"telegram","answering":true,"show":{"42":true}}`); err != nil {
		t.Fatal(err)
	}
	if got := in(strings.Replace(msg, `"id":"1"`, `"id":"2"`, 1)); !strings.Contains(got, `"text":"answering"`) {
		t.Errorf("her switch on: %s", got)
	}
	tools := p.chatTools()
	if len(tools) != 3 || tools[0].Name != "chat_read" || tools[1].Name != "chat_send" || tools[2].Name != "chat_group_create" {
		t.Fatalf("her tasks' tools: %v", tools)
	}
	var read string
	for i := 0; i < 100; i++ {
		_, read = tools[0].Call(ctx, map[string]any{"chat": "Ana"})
		if strings.Contains(read, "Nina (") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.HasPrefix(read, "Telegram, Ana:\n") || !strings.Contains(read, "- Ana (") || !strings.Contains(read, ": Hi Ana, it is sunny.") {
		t.Errorf("chat_read: %q", read)
	}
	mu.Lock()
	if len(goals) != 1 || !strings.Contains(goals[0], `Telegram: Ana wrote to you directly: "weather?"`) {
		t.Errorf("her goals: %q", goals)
	}
	ev := strings.Join(events, ",")
	mu.Unlock()
	for _, want := range []string{"plugin chan chat_state", "plugin chan chat_message", "plugin chan chat"} {
		if !strings.Contains(ev, want) {
			t.Errorf("no %q in her screens' events %s", want, ev)
		}
	}
	if _, err := p.Action("plugin_call", `{"plugin":"chan","path":"/chat/send","body":{"chat":"42","text":"forged"}}`); err == nil {
		t.Error("CONTROL: a card reached its /chat/send")
	}
	if ok, err := p.Action("chat_in", `{"token":"nope","msg":{}}`); !ok || err == nil {
		t.Errorf("CONTROL: a chat_in without its token: %v %v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p.data), "chat.db")); err != nil {
		t.Errorf("her store beside plugins-data: %v", err)
	}
}

func asString(v any) string { s, _ := v.(string); return s }

// Her screens' chat card reads the kind of its channel ("whatsapp": the process plugin's event before the channel
// layer): at the channel's attach its shown chats (none: empty, so a page loading says no group chosen, not "not
// linked"), and each message to a shown chat, with at in milliseconds (the maintainer's Pixel, 2026-12-09).
// CONTROL: a message to a chat not shown leaves it as it was.
func TestHerScreensChatCardHearsItsChannel(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	p := &procs{logf: t.Logf, chatPath: filepath.Join(t.TempDir(), "chat.db"), tokens: map[string]string{"tok": "communication"},
		event: func(kind string, d map[string]any) {
			if kind == "whatsapp" {
				mu.Lock()
				got = append(got, d)
				mu.Unlock()
			}
		}}
	last := func() map[string]any {
		mu.Lock()
		defer mu.Unlock()
		if len(got) == 0 {
			return nil
		}
		return got[len(got)-1]
	}
	p.attachChannel("communication", Process{Channel: "whatsapp"})
	if s := last(); s == nil || len(s["chats"].([]map[string]any)) != 0 {
		t.Fatalf("at its attach: %v", s)
	}
	p.screens() // again once her panel listens
	if n := len(got); n != 2 {
		t.Fatalf("screens: %d events", n)
	}
	at := time.Now().Unix() // kept: her store sweeps old messages
	msg := func(chat, text string) string {
		b, _ := json.Marshal(map[string]any{"chat": chat, "chat_name": "Office", "kind": "group", "id": text, "sender": "s1",
			"from": "Ana", "text": text, "type": "text", "at": at})
		return string(b)
	}
	if _, err := p.chatIn("communication", msg("g2", "elsewhere")); err != nil {
		t.Fatal(err)
	}
	if n := len(got); n != 2 {
		t.Fatalf("CONTROL: a chat not shown redrew it (%d events)", n)
	}
	if _, err := p.Action("chat_set", `{"channel":"whatsapp","show":{"g1":true}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.chatIn("communication", msg("g1", "hello")); err != nil {
		t.Fatal(err)
	}
	s := last()
	chats := s["chats"].([]map[string]any)
	if len(chats) != 1 || chats[0]["chat"] != "g1" {
		t.Fatalf("its chats: %v", s)
	}
	ms := chats[0]["messages"].([]map[string]any)
	if len(ms) != 1 || ms[0]["at"] != at*1000 || ms[0]["from"] != "Ana" || ms[0]["text"] != "hello" || ms[0]["kind"] != "text" {
		t.Errorf("its message: %v", ms)
	}
}
