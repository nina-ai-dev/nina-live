package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

func TestMemoryWritesNeedThePersonsRequestAndForgetIsExact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	L, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	for _, fact := range []string{"preferences", "preferences", "preferences for hiking"} {
		// Old versions wrote the fact and its recall episode separately.
		ev, err := L.Append(100, "memory", "fact", "", "", map[string]string{"fact": fact}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := L.Episode(ev, "the person asked me to remember: "+fact); err != nil {
			t.Fatal(err)
		}
	}
	conversation, err := L.Append(101, "dialog", "typed", "", "", map[string]string{"text": "preferences"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := L.Episode(conversation, "preferences"); err != nil {
		t.Fatal(err)
	}
	k := &Core{Log: L, Cfg: Config{WakeName: "Orla", Now: func() float64 { return 102 }}}
	tool := k.MemoryTool()
	ctx := context.Background()
	call := func(words, ask, fact string) (string, string) {
		return tool.Call(dialoguegate.WithPersonWords(ctx, words), map[string]any{"ask": ask, "fact": fact})
	}
	const question = "What do you know about my preferences?"
	const forget = "Orla, please forget the note that only says preferences."
	last := L.Last()
	// What the turn was is its interpreter's word (the call's force), not a reading of the words here: the same
	// words with a request's force would write. A request still writes only what its words support.
	for _, trial := range []struct{ force, words, ask, target string }{
		{"question", question, "KEEP", "preferences"},
		{"question", question, "FORGET", "preferences"},
		{"question", "Remember when we went hiking?", "KEEP", "when we went hiking"},
		{"question", "What do you remember about hiking", "KEEP", "hiking"},
		{"question", "Could you remember what I said about hiking?", "KEEP", "what I said about hiking"},
		{"supposition", "If I asked you to, would you forget preferences", "FORGET", "preferences"},
		{"withdrawal", "Remember that I like hiking. No, leave it.", "KEEP", "I like hiking"},
		{"request", forget, "FORGET", "preferences for hiking"},
		{"request", "Remember that I like hiking.", "KEEP", "I dislike swimming"},
		{"request", "", "KEEP", "preferences"},
	} {
		forced := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, trial.words), trial.force)
		if status, reply := tool.Call(forced, map[string]any{"ask": trial.ask, "fact": trial.target}); status != "refused" || L.Last() != last {
			t.Fatalf("an unauthorized %s from %q changed memory: %s %q", trial.ask, trial.words, status, reply)
		}
	}
	// a statement tells her so, and is hers to remember ("I'm vegetarian": the live gate, 2026-12-10, where she said
	// "I've made a note of that" and had no way to); what its words do not support is still refused
	told := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, "By the way, I'm vegetarian."), "statement")
	if status, reply := tool.Call(told, map[string]any{"ask": "KEEP", "fact": "I love fishing"}); status != "refused" || L.Last() != last {
		t.Fatalf("CONTROL: a statement kept what it did not say: %s %q", status, reply)
	}
	if status, reply := tool.Call(told, map[string]any{"ask": "KEEP", "fact": "I'm vegetarian"}); status != "done" {
		t.Fatalf("a statement was not remembered: %s %q", status, reply)
	}
	if status, reply := tool.Call(told, map[string]any{"ask": "FORGET", "fact": "I'm vegetarian"}); status != "done" {
		t.Fatalf("tidying the statement's note away: %s %q", status, reply)
	}
	last = L.Last()
	call(forget, "KEEP", "preferences")
	if L.Last() != last {
		t.Fatal("an existing note was duplicated")
	}
	if status, reply := call(forget, "FORGET", "preferences"); status != "done" || !strings.Contains(reply, `"preferences"`) {
		t.Fatalf("the exact removal failed: %s %q", status, reply)
	}
	if status, reply := call(forget, "FORGET", "preferences"); status != "refused" {
		t.Fatalf("repeating removal reported success: %s %q", status, reply)
	}
	if status, reply := call("Orla, remember that I like hiking.", "KEEP", "I like hiking"); status != "done" {
		t.Fatalf("the explicit keep failed: %s %q", status, reply)
	}
	if err := L.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Read(ctx, 0, func(event nlog.Event) error {
		if strings.Contains(string(event.Data), `"fact":"preferences"`) {
			t.Error("an exact duplicate survived in the fact log")
		}
		return nil
	}, "memory"); err != nil {
		t.Fatal(err)
	}
	episodes, err := reopened.Recall(ctx, `"preferences" OR "hiking"`, 20)
	if err != nil || len(episodes) != 3 {
		t.Fatalf("the recall index after restart: %+v, %v", episodes, err)
	}
	if !strings.HasPrefix(episodes[0].Text, "the person asked me to remember: I like hiking\nSource: ") || episodes[1].Seq != conversation.Seq ||
		episodes[2].Text != "the person asked me to remember: preferences for hiking" {
		t.Fatalf("forget affected an adjacent note or the conversation: %+v", episodes)
	}
}

func TestGroundedMemoryParaphrasesAndAmbiguousRemoval(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return 100 }}}
	ctx := context.Background()
	tool := k.MemoryTool()
	call := func(words, ask, fact string) (string, string) {
		return tool.Call(dialoguegate.WithPersonWords(ctx, words), map[string]any{"ask": ask, "fact": fact})
	}
	for _, fixture := range []struct{ words, fact string }{
		{"Remember that my sister's birthday is on the third of May", "Sister's birthday: May 3"},
		{"Don't forget I'm allergic to nuts", "Allergic to nuts"},
		{"ține minte că cheile sunt în sertar", "cheile sunt în sertar"},
		{"My house keys are silver", "house keys"},
		{"My car keys are black", "car keys"},
	} {
		if status, reply := call(fixture.words, "KEEP", fixture.fact); status != "done" {
			t.Fatalf("grounded paraphrase %q was refused: %s %q", fixture.fact, status, reply)
		}
	}
	episodes, err := L.Recall(ctx, `"birthday"`, 5)
	if err != nil || len(episodes) != 1 || !strings.Contains(episodes[0].Text, "on the third of May") {
		t.Fatal("recall lost the source phrasing")
	}
	if status, reply := call("Forget what I said about nuts", "FORGET", "nuts"); status != "done" ||
		!strings.Contains(reply, "Allergic to nuts") {
		t.Fatalf("paraphrased deletion: %s %q", status, reply)
	}
	if status, reply := call("Forget what I said about the keys", "FORGET", "keys"); status != "refused" ||
		!strings.Contains(reply, "house keys") || !strings.Contains(reply, "car keys") {
		t.Fatalf("ambiguous deletion: %s %q", status, reply)
	}
	if episodes, err := L.Recall(ctx, `"keys"`, 5); err != nil || len(episodes) != 2 {
		t.Fatal("an ambiguous deletion affected a note")
	}
	if status, reply := call("Forget what I said about cycling", "FORGET", "cycling"); status != "refused" ||
		reply != "I have no saved note like that." {
		t.Fatalf("unknown deletion: %s %q", status, reply)
	}
}

func TestTaskMemoryCannotWriteEvenWithAnOriginatingTurn(t *testing.T) {
	k := &Core{Cfg: Config{Now: func() float64 { return 100 }}}
	tool := k.MemoryReadTool()
	ctx := dialoguegate.WithPersonWords(context.Background(), "Remember that my keys are silver")
	for _, ask := range []string{"KEEP", "FORGET", "TELL"} {
		if status, reply := tool.Call(ctx, map[string]any{"ask": ask, "fact": "keys are silver", "liked": true}); status != "refused" {
			t.Fatalf("task memory permitted %s: %s %q", ask, status, reply)
		}
	}
}

func TestMemoryKeepsFactsWithTemporalWords(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return 100 }}}
	tool := k.MemoryTool()
	for _, fixture := range []struct{ words, fact string }{
		{"Remember that I take my pills after breakfast", "I take my pills after breakfast"},
		{"Remember that the cleaner comes when I am at work", "The cleaner comes when I am at work"},
		{"Remember I water the plants once a week", "I water the plants once a week"},
		{"Ține minte că plec după ce mănânc", "plec după ce mănânc"},
	} {
		ctx := dialoguegate.WithPersonWords(context.Background(), fixture.words)
		if status, reply := tool.Call(ctx, map[string]any{"ask": "KEEP", "fact": fixture.fact}); status != "done" {
			t.Errorf("the temporal fact %q was refused: %s %q", fixture.fact, status, reply)
		}
	}
}
