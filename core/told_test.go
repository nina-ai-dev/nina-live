package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// What a person tells her about somebody is kept by the world when her rules took it: who is here, their part here
// (for this conversation: it ends when they leave), somebody by name; a question keeps nothing; what is none of the
// relations is not kept as a statement; forgetting takes back only what stands.
func TestWhatSheIsToldIsKeptByTheWorld(t *testing.T) {
	r := newRig(t, tasks.All)
	call := func(force string, args map[string]any) (string, string) {
		ctx, cancel := context.WithTimeout(dialoguegate.WithForce(context.Background(), force), 5*time.Second)
		defer cancel()
		for _, h := range r.k.HomeToolsFrom(FromVoice) {
			if h.Name == "home_told" {
				return h.Call(ctx, args)
			}
		}
		t.Skip("the composition has no told member")
		return "", ""
	}
	told := func(id, rel string) (string, bool) {
		r.k.World.Home.W.Lock()
		defer r.k.World.Home.W.Unlock()
		s, ok := r.k.World.Home.W.Told(id, rel, r.k.Cfg.Now())
		return s.Value, ok
	}
	if status, text := call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "me", "relation": "named", "value": "Ana"}); status != "done" {
		t.Fatalf("I'm Ana: %s %q", status, text)
	}
	if v, ok := told(Here, "named"); !ok || v != "Ana" {
		t.Fatalf("the person here: %q %v", v, ok)
	}
	if status, _ := call("question", map[string]any{"intent": "KEEP", "about": "me", "relation": "part", "value": "administrator"}); status == "done" {
		t.Fatal("a question was kept as a statement")
	}
	if _, ok := told(Here, "part"); ok {
		t.Fatal("a part nobody stated")
	}
	if status, text := call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "me", "relation": "part", "value": "administrator"}); status != "done" {
		t.Fatalf("I am the administrator: %s %q", status, text)
	}
	if status, text := call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "Maria", "relation": "away", "value": "until Friday"}); status != "done" {
		t.Fatalf("Maria is away: %s %q", status, text)
	}
	if status, _ := call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "me", "relation": "favourite colour", "value": "green"}); status != "refused" {
		t.Fatalf("what is none of the relations: %s", status)
	}
	if status, _ := call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "me", "relation": "named"}); status != "refused" {
		t.Fatalf("a statement with no value: %s", status)
	}
	lines := strings.Join(r.k.ToldLines(), "\n")
	for _, want := range []string{"the person here now is Ana", "administrator", "maria is away (until Friday)"} {
		if !strings.Contains(lines, want) {
			t.Fatalf("her context lacks %q:\n%s", want, lines)
		}
	}
	if status, text := call(dialoguegate.Request, map[string]any{"intent": "FORGET", "about": "Teodor", "relation": "away"}); status != "refused" || !strings.Contains(text, "nothing") {
		t.Fatalf("forgetting what was never told: %s %q", status, text)
	}
	if status, text := call(dialoguegate.Request, map[string]any{"intent": "FORGET", "about": "Maria", "relation": "away"}); status != "done" {
		t.Fatalf("forgetting: %s %q", status, text)
	}
	if _, ok := told("person_maria", "away"); ok {
		t.Fatal("not taken back")
	}
	// they leave: what was said of "me" is over; what was said of others by name is not touched
	r.k.Presence(Presence{Present: true, Near: true, Distance: 1})
	r.k.Presence(Presence{})
	if _, ok := told(Here, "named"); ok {
		t.Fatal("the next person here would be called Ana")
	}
	if _, ok := told(Here, "part"); ok {
		t.Fatal("the next person here would be the administrator")
	}
}
