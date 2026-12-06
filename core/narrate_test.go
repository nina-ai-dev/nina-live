package core

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/explain"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// sayVoice is her voice with its Do (the dialogue's "say": her narration, a SAY line).
type sayVoice struct {
	voice
	smu  sync.Mutex
	said []string
}

func (v *sayVoice) Do(verb, arg string) error {
	v.smu.Lock()
	defer v.smu.Unlock()
	if verb == "say" {
		v.said = append(v.said, arg)
	}
	return nil
}

// A (the Pixel, 2026-12-05): "why do you play the music?" left the person 15 to 30 s in silence while her explanation
// was made, then her turn was given up on. Now the narrate tool answers at once (she says "Let me look at what I
// did."), and the explanation follows by itself as her narration once it is ready. CONTROL: her tasks (no voice's Do)
// get the explanation itself as the result, as before.
func TestNarrateAnswersAtOnce(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := float64(time.Now().Unix())
	if _, err := L.Append(now-1, "reasoning", "result", "music", "", map[string]string{"line": "music done: I play the music."}, 1); err != nil {
		t.Fatal(err)
	}
	k := &Core{Explain: &explain.Explainer{Log: L, Now: func() float64 { return now },
		Ask: func(context.Context, string, string) (string, error) { return "The radio was played.", nil }}}
	v := &sayVoice{}
	k.voice = v
	tool := k.ExplainTool()
	t0 := time.Now()
	st, text := tool.Call(context.Background(), map[string]any{"intent": "NARRATE", "focus": "recent", "question": "why do you play the music?"})
	if st != "started" || !strings.Contains(text, "Let me look at what I did.") || time.Since(t0) > time.Second {
		t.Fatalf("at once: %s %q (%s)", st, text, time.Since(t0))
	}
	for i := 0; i < 200; i++ {
		v.smu.Lock()
		n := len(v.said)
		v.smu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	v.smu.Lock()
	if len(v.said) != 1 || v.said[0] != "The radio was played." {
		t.Fatalf("her narration: %q", v.said)
	}
	v.smu.Unlock()

	k.voice = &voice{} // CONTROL: no Do
	if st, text := tool.Call(context.Background(), map[string]any{"intent": "NARRATE"}); st != "done" || text != "The radio was played." {
		t.Fatalf("CONTROL: her tasks: %s %q", st, text)
	}
}

// "Why?" is answered from her narration's reading of the act asked about when one covers it: at once, no model (the
// maintainer, 2026-12-05). CONTROL: a reading that does not cover the last act is not used (the explainer's own answer).
func TestWhyFromHerNarrationFirst(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := float64(time.Now().Unix())
	L.Append(now-30, "reasoning", "result", "music", "", map[string]string{"line": "music done: I play calm music."}, 1)
	var seq int64
	L.Read(context.Background(), 0, func(e nlog.Event) error { seq = e.Seq; return nil })
	k := &Core{Explain: &explain.Explainer{Log: L, Now: func() float64 { return now }}}
	k.voice = &voice{}
	k.Readings = func() []Reading {
		return []Reading{{Text: "You came home late, so I played something calm.", SeqFrom: seq, SeqTo: seq}}
	}
	tool := k.ExplainTool()
	t0 := time.Now()
	st, text := tool.Call(context.Background(), map[string]any{"intent": "NARRATE", "focus": "last", "question": "why the music?"})
	if st != "done" || text != "You came home late, so I played something calm." || time.Since(t0) > time.Second {
		t.Fatalf("from her reading: %s %q", st, text)
	}
	k.Readings = func() []Reading { return []Reading{{Text: "Something older.", SeqFrom: seq + 10, SeqTo: seq + 12}} }
	if _, text := tool.Call(context.Background(), map[string]any{"intent": "NARRATE", "focus": "last"}); text == "Something older." {
		t.Fatal("CONTROL: a reading of another act used")
	}
	if ev, ok, err := L.Latest(context.Background(), nlog.DiagnosticStream, "error"); err != nil || !ok ||
		ev.At != now || !strings.Contains(string(ev.Data), "no model to narrate with") {
		t.Fatal("the failure did not reach the explainer's private log with its configured time")
	}
}

// "Why did you put on that radio station?" asks about the station's choice (the person's home_music PLAY), not the
// music's own ducking that followed it (the Pixel, 2026-12-05: answered "the floor is free and the music comes back
// up"). A reading of the ducking is not used; CONTROL: the reading of the request is, at once.
func TestWhyAnswersTheActAskedAbout(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	now := float64(time.Now().Unix())
	L.Append(now-60, "dialog", "tool", "", "", map[string]any{"name": "home_music", "args": map[string]any{"intent": "PLAY", "genre": "jazz"},
		"result": map[string]any{"status": "done"}, "ms": 300}, 1)
	L.Append(now-20, "reasoning", "event", "music", "", map[string]string{"line": "music noticed: The floor is free: the music comes back up.", "rule": "floor_free[]"}, 1)
	var seqs []int64
	L.Read(context.Background(), 0, func(e nlog.Event) error { seqs = append(seqs, e.Seq); return nil })
	k := &Core{Explain: &explain.Explainer{Log: L, Now: func() float64 { return now }}}
	k.voice = &voice{}
	duck := Reading{Text: "I noticed the floor is free and the music comes back up.", SeqFrom: seqs[1], SeqTo: seqs[1], Rules: []string{"floor_free"}}
	act, found := k.Explain.AskedAct(context.Background(), "why did you put on that radio station?")
	if !found || act.Seq != seqs[0] {
		t.Fatalf("the question selected %+v, want the station request", act)
	}
	k.Readings = func() []Reading { return []Reading{duck} }
	if r := k.readingFor(act); r != "" {
		t.Fatalf("the ducking's reading used: %q", r)
	}
	play := Reading{Text: "You asked for jazz, so I put on a jazz station you liked before.", SeqFrom: seqs[0], SeqTo: seqs[0]}
	k.Readings = func() []Reading { return []Reading{play, duck} }
	if r := k.readingFor(act); r != play.Text {
		t.Fatalf("CONTROL: the request's reading not used: %q", r)
	}
}
