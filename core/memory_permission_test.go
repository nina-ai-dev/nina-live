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
	for _, trial := range []struct{ words, ask, target string }{
		{question, "KEEP", "preferences"},
		{question, "FORGET", "preferences"},
		{forget, "KEEP", "preferences"},
		{"Remember when we went hiking?", "KEEP", "when we went hiking"},
		{"Remember when we went hiking", "KEEP", "when we went hiking"},
		{"Could you remember what I said about hiking?", "KEEP", "what I said about hiking"},
		{"Don't forget preferences.", "FORGET", "preferences"},
		{"Forget preferences if I ask again.", "FORGET", "preferences"},
		{forget, "FORGET", "preferences for hiking"},
		{"Remember that I like hiking.", "KEEP", "I dislike hiking"},
		{"", "KEEP", "preferences"},
	} {
		if status, reply := call(trial.words, trial.ask, trial.target); status != "refused" || L.Last() != last {
			t.Fatalf("an unauthorized %s from %q changed memory: %s %q", trial.ask, trial.words, status, reply)
		}
	}
	if status, reply := call(forget, "FORGET", "preferences"); status != "done" {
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
	if episodes[0].Text != "the person asked me to remember: I like hiking" || episodes[1].Seq != conversation.Seq ||
		episodes[2].Text != "the person asked me to remember: preferences for hiking" {
		t.Fatalf("forget affected an adjacent note or the conversation: %+v", episodes)
	}
}
