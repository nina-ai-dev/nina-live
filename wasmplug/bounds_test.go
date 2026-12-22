package wasmplug

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A plugin host's bounds (s-5a657c06 step 3): on the interpreter, a call that runs past its deadline fails as a Fault
// in words, and the module is closed; a grow past the memory limit faults the call. A Failure (the module's own
// refusal) is an answer, not a Fault. CONTROLs: the same calls within the bounds answer.
func TestTheBoundsOfAPluginHost(t *testing.T) {
	wasm := guest(t)
	ctx := context.Background()
	load := func(c Config) *Plugin {
		t.Helper()
		c.Name, c.Data, c.Tick, c.Interpret = "bounded", t.TempDir(), -1, true
		p, err := Load(ctx, wasm, c)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.Close(ctx) })
		return p
	}

	p := load(Config{Deadline: 300 * time.Millisecond})
	if b, err := p.Tool(ctx, []byte("echo"), []byte(`{"text":"hi"}`)); err != nil || string(b) != "hi" {
		t.Fatalf("echo within its deadline: %q %v", b, err)
	}
	_, err := p.Tool(ctx, []byte("nope"), nil)
	var fl *Failure
	var ft *Fault
	if !errors.As(err, &fl) || errors.As(err, &ft) {
		t.Fatalf("a refusal is a Failure, not a Fault: %T %v", err, err)
	}
	at := time.Now()
	_, err = p.Tool(ctx, []byte("spin"), nil)
	if !errors.As(err, &ft) || !strings.Contains(err.Error(), "passed its deadline of 300ms") || time.Since(at) > 3*time.Second {
		t.Fatalf("spin: %T %v after %v", err, err, time.Since(at))
	}
	if _, err := p.Tool(ctx, []byte("echo"), []byte(`{"text":"hi"}`)); !errors.As(err, &ft) {
		t.Fatalf("after its deadline the module is closed: %v", err)
	}

	m := load(Config{MemoryPages: 1024}) // 64 MiB
	if b, err := m.Tool(ctx, []byte("grow"), []byte("8")); err != nil || string(b) != "held" {
		t.Fatalf("8 MiB within 64: %q %v", b, err)
	}
	if _, err := m.Tool(ctx, []byte("grow"), []byte("128")); !errors.As(err, &ft) {
		t.Fatalf("128 MiB past 64: %T %v", err, err)
	}
}
