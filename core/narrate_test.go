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
	k := &Core{Explain: &explain.Explainer{Log: L, Now: func() float64 { return float64(time.Now().Unix()) }}}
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
	if len(v.said) != 1 || !strings.Contains(v.said[0], "Nothing happened") {
		t.Fatalf("her narration: %q", v.said)
	}
	v.smu.Unlock()

	k.voice = &voice{} // CONTROL: no Do
	if st, text := tool.Call(context.Background(), map[string]any{"intent": "NARRATE"}); st != "done" || !strings.Contains(text, "Nothing happened") {
		t.Fatalf("CONTROL: her tasks: %s %q", st, text)
	}
}
