package wasmplug

// The audio facility (s-5a657c06 step 3; the audio port agreed with ivx-plugin, ivx-hmi audiod/README.md): a module
// that plays sound asks for the right to through Nina, never the audio service itself, and is told what the service
// decides as events of kind RecvAudio.
//
//	audio(op, arg, out) → n
//	  focus             ask to play (its service's stream, held while it plays): out {"state": "granted"|"waiting"|"delayed"|"denied"}
//	  release           the right given back (also when it is not held)
//	  intent WHAT       what it does now: playing, paused, stopped, source_changed
//	  state             {"held": bool, "state": …}
//
// Events, nina_recv(0, RecvAudio, n), JSON: {"event": "granted"|"delayed"|"denied"|"ducked"|"paused"|"resumed"|
// "lost"|"revoked", "on": bool (ducked), "resume": bool (resumed), "why": words (lost, revoked)}. The module stops a
// live stream on paused and starts it again on resumed with resume true; on lost and revoked it stops and releases.
//
// Who the module is, is never its word: the client knows it from the process it runs in (the platform's supervisor),
// and the module names no stream, unit or socket.

import (
	"context"
	"fmt"
	"strings"

	"github.com/tetratelabs/wazero/api"
)

// RecvAudio: an audio event (nina_recv's kind; its id 0).
const RecvAudio = 7

// Audio is the client of the platform's audio service a plugin host gives its module (Config.Audio): Do answers an
// op of the facility; events it learns it gives to Plugin.AudioEvent.
type Audio interface {
	Do(ctx context.Context, op, arg string) (string, error)
}

func (p *Plugin) fAudio(ctx context.Context, m api.Module, st []uint64) {
	op, arg, _ := strings.Cut(string(view(m, st[0], st[1])), " ")
	if a := string(view(m, st[2], st[3])); a != "" {
		arg = a
	}
	if p.c.Audio == nil {
		i32res(st, refuse(m, st[4], st[5], "audio: no audio service here"))
		return
	}
	switch op {
	case "focus", "release", "intent", "state":
	default:
		i32res(st, refuse(m, st[4], st[5], "audio: no op "+op))
		return
	}
	out, err := p.c.Audio.Do(ctx, op, arg)
	if err != nil {
		i32res(st, refuse(m, st[4], st[5], "audio: "+err.Error()))
		return
	}
	i32res(st, give(m, st[4], st[5], []byte(out)))
}

// AudioEvent gives the module an event of the audio service (JSON, as above), under its lock like its other calls.
// A module without nina_recv is not told (and plays no sound it was not granted: the service mutes it).
func (p *Plugin) AudioEvent(ctx context.Context, ev []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mod == nil {
		return errClosed
	}
	if p.s.recv == nil {
		return fmt.Errorf("it takes no events (no nina_recv)")
	}
	ctx, cancel := p.bound(ctx)
	defer cancel()
	if err := p.put(ctx, ev); err != nil {
		return err
	}
	p.stack[0], p.stack[1], p.stack[2] = 0, RecvAudio, uint64(len(ev))
	_, err := p.answer(ctx, p.s.recv)
	return err
}
