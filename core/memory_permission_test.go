package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Whether a turn asks her to note it is her agency's (adhoc-to-rules A10: note or end on a statement, with the turn's
// force), so the core under test asks a rig's director; what changed is read in the memory stream (asking her rules
// journals the question itself).
func TestMemoryWritesNeedThePersonsRequestAndForgetIsExact(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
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
	k := &Core{Log: L, Cfg: Config{WakeName: "Orla", Now: func() float64 { return 102 }}, gate: r.k.gate, Home: r.k.Home}
	tool := k.MemoryTool()
	ctx := context.Background()
	memory := func() (n int) { // the memory stream's length: what a write or a removal changes
		_ = L.Read(ctx, 0, func(nlog.Event) error { n++; return nil }, "memory")
		return n
	}
	call := func(words, ask, fact string) (string, string) {
		return tool.Call(dialoguegate.WithPersonWords(ctx, words), map[string]any{"ask": ask, "fact": fact})
	}
	const question = "What do you know about my preferences?"
	const forget = "Orla, please forget the note that only says preferences."
	last := memory()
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
		want := "refused"
		if trial.force == dialoguegate.Question { // asked about: answered from what is kept, nothing written (keptAbout)
			want = "done"
		}
		if status, reply := tool.Call(forced, map[string]any{"ask": trial.ask, "fact": trial.target}); status != want || memory() != last {
			t.Fatalf("an unauthorized %s from %q changed memory: %s %q", trial.ask, trial.words, status, reply)
		}
	}
	// a statement tells her so, and is hers to remember ("I'm vegetarian": the live gate, 2026-12-10, where she said
	// "I've made a note of that" and had no way to); what its words do not support is still refused
	told := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, "By the way, I'm vegetarian."), "statement")
	if status, reply := tool.Call(told, map[string]any{"ask": "KEEP", "fact": "I love fishing"}); status != "refused" || memory() != last {
		t.Fatalf("CONTROL: a statement kept what it did not say: %s %q", status, reply)
	}
	if status, reply := tool.Call(told, map[string]any{"ask": "KEEP", "fact": "I'm vegetarian"}); status != "done" {
		t.Fatalf("a statement was not remembered: %s %q", status, reply)
	}
	// someone they know, asked to be kept in mind (K7, 2026-12-19): a fact of the people around her is hers to remember,
	// with either force the interpreter names
	for _, force := range []string{"statement", dialoguegate.Request} {
		other := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, "Keep in mind that Ana prefers tea."), force)
		if status, reply := tool.Call(other, map[string]any{"ask": "KEEP", "fact": "Ana prefers tea"}); status != "done" {
			t.Fatalf("a fact of someone they know, as a %s: %s %q", force, status, reply)
		}
	}
	// a question about what was kept is answered from the notes kept, never a guess (nina-controller, Pocket 191:
	// "What does Ana766 like to drink?", a name never kept, got "I remember Ana766 prefers tea"); CONTROL: a name never
	// kept gets nothing kept, and nothing is written either way
	asked := func(words string) string {
		q := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, words), dialoguegate.Question)
		_, reply := tool.Call(q, map[string]any{"ask": "KEEP", "fact": "Ana prefers tea"})
		return reply
	}
	before := memory()
	if r := asked("What does Ana like to drink?"); !strings.Contains(r, "Ana prefers tea") {
		t.Fatalf("a question about what was kept: %q", r)
	}
	if r := asked("What does Ana766 like to drink?"); !strings.Contains(r, "Nothing is kept") || strings.Contains(r, "Ana prefers tea") {
		t.Fatalf("CONTROL: a name never kept: %q", r)
	}
	if memory() != before {
		t.Fatal("a question wrote to her memory")
	}
	// a note is forgotten by the words that name it, the rest unsaid (claudia, Pocket 193, F2: "You can forget the
	// spare key now." refused "I have no saved note like that"); one word names too little: the notes near it are
	// given for her to ask which (CONTROL), and none is forgotten on it
	keyNote := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, "Remember that the spare key is under the invented blue pot."), dialoguegate.Request)
	if status, reply := tool.Call(keyNote, map[string]any{"ask": "KEEP", "fact": "The spare key is under the invented blue pot."}); status != "done" {
		t.Fatalf("the key's note: %s %q", status, reply)
	}
	byOne := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, "You can forget the key now."), dialoguegate.Request)
	if status, reply := tool.Call(byOne, map[string]any{"ask": "FORGET", "fact": "key"}); status != "refused" ||
		!strings.Contains(reply, "spare key is under") || !strings.Contains(reply, "which one they mean") {
		t.Fatalf("CONTROL: one word forgot or gave nothing near: %s %q", status, reply)
	}
	byName := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, "You can forget the spare key now."), dialoguegate.Request)
	if status, reply := tool.Call(byName, map[string]any{"ask": "FORGET", "fact": "spare key"}); status != "done" ||
		!strings.Contains(reply, "spare key is under") {
		t.Fatalf("a note named by its words: %s %q", status, reply)
	}
	// a statement asks for its note and nothing else (her agency heeds it for note only): the note is tidied away by
	// a request (before A10 the statement's own turn ended it too)
	if status, _ := tool.Call(told, map[string]any{"ask": "FORGET", "fact": "I'm vegetarian"}); status != "refused" {
		t.Fatalf("a statement ended a note: %s", status)
	}
	tidy := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, "Forget that I'm vegetarian."), dialoguegate.Request)
	if status, reply := tool.Call(tidy, map[string]any{"ask": "FORGET", "fact": "I'm vegetarian"}); status != "done" {
		t.Fatalf("tidying the statement's note away: %s %q", status, reply)
	}
	last = memory()
	call(forget, "KEEP", "preferences")
	if memory() != last {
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

// ruled: a core of its own log that asks a rig's director whether the turn asks for a note (A10).
func ruled(t *testing.T, L *nlog.Log) *Core {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	return &Core{Log: L, Cfg: Config{Now: func() float64 { return 100 }}, gate: r.k.gate, Home: r.k.Home}
}

func TestGroundedMemoryParaphrasesAndAmbiguousRemoval(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := ruled(t, L)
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
	k := ruled(t, L)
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

// With no director to ask (no gate), whether a turn asks for a note cannot be said: nothing is written, even on a
// request (adhoc-to-rules A10: the force is her agency's to weigh, not the host's).
func TestNoNoteIsWrittenWithoutHerRulesToAsk(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return 100 }}}
	ctx := dialoguegate.WithForce(dialoguegate.WithPersonWords(context.Background(), "Remember that I like hiking."), dialoguegate.Request)
	if status, _ := k.MemoryTool().Call(ctx, map[string]any{"ask": "KEEP", "fact": "I like hiking"}); status != "refused" || L.Last() != 0 {
		t.Fatalf("written with no rules to ask: %s, last %d", status, L.Last())
	}
}

// A note kept before and taken back ("you can forget the spare key now", its interpreter's withdrawal: her voice's
// charter calls what undoes a deed done already as a withdrawal) is forgotten, and recall no longer finds it, not
// even in the words it was kept from. A withdrawal of what was never kept changes nothing (CONTROL), and neither does
// the note's own keeping taken back in its turn ("…no, leave it": nothing was done).
func TestANoteTakenBackIsForgottenAndRecallNoLongerFindsIt(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := ruled(t, L)
	ctx := context.Background()
	tool, recall := k.MemoryTool(), k.Recall()
	const keep = "Remember that the spare key is under the blue pot."
	say := func(text string) { // her conversation indexes a turn as typed and as heard
		for _, kind := range []string{"typed", "turn"} {
			ev, err := L.Append(100, "dialog", kind, "", "", map[string]string{"text": text}, 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := L.Episode(ev, text); err != nil {
				t.Fatal(err)
			}
		}
	}
	call := func(force, words, ask, fact string) (string, string) {
		c := dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, words), force)
		return tool.Call(c, map[string]any{"ask": ask, "fact": fact})
	}
	say(keep)
	if status, reply := call(dialoguegate.Request, keep, "KEEP", "the spare key is under the blue pot"); status != "done" {
		t.Fatalf("keeping: %s %q", status, reply)
	}
	say("Remember that the invented bike is in the cellar.")
	if status, reply := call(dialoguegate.Request, "Remember that the invented bike is in the cellar.", "KEEP", "the invented bike is in the cellar"); status != "done" {
		t.Fatalf("keeping the second: %s %q", status, reply)
	}
	if status, reply := call(dialoguegate.Withdrawal, "You can forget the red scooter now.", "FORGET", "red scooter"); status != "refused" {
		t.Fatalf("CONTROL: a withdrawal of nothing kept: %s %q", status, reply)
	}
	if status, reply := call(dialoguegate.Withdrawal, "You can forget the spare key now.", "FORGET", "spare key"); status != "done" {
		t.Fatalf("a kept note taken back was not forgotten: %s %q", status, reply)
	}
	const where = "Where is the spare key?"
	say(where)
	asked := dialoguegate.WithPersonWords(ctx, where)
	if status, found := recall.Call(asked, map[string]any{"query": "spare key"}); strings.Contains(found, "blue pot") {
		t.Fatalf("recall still finds the forgotten note: %s %q", status, found)
	}
	if _, found := recall.Call(asked, map[string]any{"query": "bike cellar"}); !strings.Contains(found, "in the cellar") {
		t.Fatalf("CONTROL: the other note left recall: %q", found)
	}
}

// Recall's lines say whose words they were (never the log's kinds), once each, and the question itself, asked now
// or before, is no answer to it (F5).
func TestRecallSaysWhoseWordsAndLeavesTheQuestionOut(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return 100000 }}}
	add := func(at float64, kind, field, text string) {
		ev, err := L.Append(at, "dialog", kind, "", "", map[string]string{field: text}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := L.Episode(ev, text); err != nil {
			t.Fatal(err)
		}
	}
	const where = "When does the invented dentist open?"
	add(10, "typed", "text", where)
	add(10, "turn", "text", where)
	add(11, "reply_done", "said", "The invented dentist opens at nine.")
	add(99000, "typed", "text", "The invented dentist moved to Oak Street.")
	add(99000, "turn", "text", "The invented dentist moved to Oak Street.")
	add(99990, "typed", "text", where)
	add(99990, "turn", "text", where)
	status, found := k.Recall().Call(dialoguegate.WithPersonWords(context.Background(), where), map[string]any{"query": "invented dentist"})
	if status != "done" || strings.Contains(found, "dialog.") || strings.Contains(found, "When does") {
		t.Fatalf("recall's lines: %s %q", status, found)
	}
	if !strings.Contains(found, "I said: The invented dentist opens at nine.") || strings.Count(found, "the person said: The invented dentist moved") != 1 {
		t.Fatalf("recall's lines, whose and once: %q", found)
	}
}
