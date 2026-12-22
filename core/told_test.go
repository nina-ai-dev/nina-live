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
		homeOf(r.k.World).W.Lock()
		defer homeOf(r.k.World).W.Unlock()
		s, ok := homeOf(r.k.World).W.Told(id, rel, r.k.Cfg.Now())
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
	// said as what it is, a statement, it is taken note of all the same: that is what a statement gives
	if status, text := call("statement", map[string]any{"intent": "KEEP", "about": "Ion", "relation": "away", "value": "today"}); status != "done" {
		t.Fatalf("Ion is away, as a statement: %s %q", status, text)
	}
	if status, _ := call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "me", "relation": "favourite colour", "value": "green"}); status != "refused" {
		t.Fatalf("what is none of the relations: %s", status)
	}
	if status, _ := call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "me", "relation": "named"}); status != "refused" {
		t.Fatalf("a statement with no value: %s", status)
	}
	// a name the person never said is not theirs (Pascal, 2026-12-13: "send her a mail: case ten" kept as "the person
	// here is Mara L."); CONTROL: their own "I'm Ana" was kept above, with no words known
	said := func(words string, args map[string]any) string {
		ctx, cancel := context.WithTimeout(dialoguegate.WithPersonWords(dialoguegate.WithForce(context.Background(), dialoguegate.Request), words), 5*time.Second)
		defer cancel()
		for _, h := range r.k.HomeToolsFrom(FromVoice) {
			if h.Name == "home_told" {
				st, _ := h.Call(ctx, args)
				return st
			}
		}
		return ""
	}
	if st := said("send her a mail: case ten", map[string]any{"intent": "KEEP", "about": "me", "relation": "named", "value": "Mara L."}); st != "refused" {
		t.Errorf("a name they never said: %s", st)
	}
	if v, _ := told(Here, "named"); v != "Ana" {
		t.Errorf("the name they never said was kept: %q", v)
	}
	if st := said("call me Ana Lind", map[string]any{"intent": "KEEP", "about": "me", "relation": "named", "value": "Ana Lind"}); st != "done" {
		t.Errorf("CONTROL: a name in their words: %s", st)
	}
	// a note is not a name (Pascal's harness, 2026-12-19: "the person here now is the person who knows the spare key is
	// under the blue pot"); CONTROL: a name said in lower case, and another's name written as one, are kept
	for _, v := range []string{"spare key under the invented blue pot", "spare key location"} {
		if st := said("Remember that the spare key is under the invented blue pot.", map[string]any{"intent": "KEEP", "about": "me", "relation": "named", "value": v}); st != "refused" {
			t.Errorf("a note kept as a name (%q): %s", v, st)
		}
	}
	if v, _ := told(Here, "named"); v != "Ana Lind" {
		t.Errorf("a note replaced their name: %q", v)
	}
	if st := said("i'm ana", map[string]any{"intent": "KEEP", "about": "me", "relation": "named", "value": "ana"}); st != "done" {
		t.Errorf("CONTROL: a name said in lower case: %s", st)
	}
	if st := said("this is my colleague Maria", map[string]any{"intent": "KEEP", "about": "Maria", "relation": "named", "value": "Maria"}); st != "done" {
		t.Errorf("CONTROL: another's name: %s", st)
	}
	call(dialoguegate.Request, map[string]any{"intent": "KEEP", "about": "me", "relation": "named", "value": "Ana"})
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

// The person speaking is the authority (the maintainer, 2026-12-19): whoever is here notes a thing and removes it,
// with no part said first ("I am the administrator" gives nothing, and is not needed). CONTROL: her rules still know
// the other standings (not deployed until her voice tells people apart): asked as a member, the removal is not done.
func TestWhoeverIsHereRemovesARecordWithNoPartSaid(t *testing.T) {
	r := newRig(t, tasks.All)
	call := func(args map[string]any) (string, string) {
		ctx, cancel := context.WithTimeout(dialoguegate.WithForce(context.Background(), dialoguegate.Request), 5*time.Second)
		defer cancel()
		for _, h := range r.k.HomeToolsFrom(FromVoice) {
			if h.Name == "home_told" {
				return h.Call(ctx, args)
			}
		}
		t.Skip("the composition has no told member")
		return "", ""
	}
	away := map[string]any{"intent": "KEEP", "about": "Maria", "relation": "away", "value": "until Friday"}
	forget := map[string]any{"intent": "FORGET", "about": "Maria", "relation": "away"}
	if status, text := call(away); status != "done" {
		t.Fatalf("noting: %s %q", status, text)
	}
	if status, text := call(forget); status != "done" {
		t.Fatalf("the person here removes a record, no part said: %s %q", status, text)
	}
	r.k.speaker = "member"
	if status, text := call(away); status != "done" {
		t.Fatalf("CONTROL: a member notes: %s %q", status, text)
	}
	if status, text := call(forget); status == "done" {
		t.Fatalf("CONTROL: asked as a member, her rules removed a record: %q", text)
	}
}
