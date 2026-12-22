package wasmplug

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

type fakeAudio struct {
	mu  sync.Mutex
	ops []string
}

func (f *fakeAudio) Do(_ context.Context, op, arg string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, strings.TrimSpace(op+" "+arg))
	switch op {
	case "focus":
		return `{"state":"waiting"}`, nil
	case "intent":
		if arg == "" {
			return "", errors.New("intent: what it does is needed")
		}
	}
	return "{}", nil
}

// The audio facility: a module's ops reach the plugin host's client as they were asked, its answers and refusals come
// back in words, and the service's events reach the module as kind 7, in order. CONTROL: with no client the facility
// refuses ("no audio service here"), and an op it does not know is refused before the client hears it.
func TestTheAudioFacility(t *testing.T) {
	ctx := context.Background()
	wasm := guestOnce(t)
	a := &fakeAudio{}
	p, err := Load(ctx, wasm, Config{Name: "radio", Data: t.TempDir(), Tick: -1, Audio: a})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close(ctx)
	call := func(args string) (string, error) {
		b, err := p.Tool(ctx, []byte("audio"), []byte(args))
		return string(b), err
	}
	if got, err := call("focus"); err != nil || got != `{"state":"waiting"}` {
		t.Fatalf("focus: %q %v", got, err)
	}
	if _, err := call("intent playing"); err != nil {
		t.Fatal(err)
	}
	if _, err := call("intent"); err == nil || !strings.Contains(err.Error(), "audio: intent: what it does is needed") {
		t.Fatalf("the client's refusal: %v", err)
	}
	if _, err := call("unmute"); err == nil || !strings.Contains(err.Error(), "audio: no op unmute") {
		t.Fatalf("an unknown op: %v", err)
	}
	if strings.Join(a.ops, "|") != "focus|intent playing|intent" {
		t.Fatalf("the client heard %q", a.ops)
	}
	for _, ev := range []string{`{"event":"granted"}`, `{"event":"ducked","on":true}`, `{"event":"paused"}`, `{"event":"resumed","resume":true}`} {
		if err := p.AudioEvent(ctx, []byte(ev)); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := p.Tool(ctx, []byte("audio_events"), nil)
	if want := "{\"event\":\"granted\"}\n{\"event\":\"ducked\",\"on\":true}\n{\"event\":\"paused\"}\n{\"event\":\"resumed\",\"resume\":true}\n"; string(got) != want {
		t.Fatalf("the module was told:\n%s", got)
	}

	q, err := Load(ctx, wasm, Config{Name: "radio", Data: t.TempDir(), Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close(ctx)
	if _, err := q.Tool(ctx, []byte("audio"), []byte("focus")); err == nil || !strings.Contains(err.Error(), "no audio service here") {
		t.Fatalf("no client: %v", err)
	}
}
