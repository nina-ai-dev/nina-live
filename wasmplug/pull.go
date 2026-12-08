package wasmplug

// Pulled sockets (ABI.md: sock_open's `Pull: yes`, sock_recv): a socket whose events the module takes in its own call
// instead of having them pushed to its nina_recv. A pushed socket serves a stream (a channel's frames, Home Assistant's
// state changes); a pulled one serves an exchange inside one call: a tool that must ask a server over a websocket and
// answer with what it said (Home Assistant's registries for her home's discovery: auth, three requests, their
// results), as http serves one over HTTP. Nothing of any server's here.
//
// The option is wasmplug's, not wire/sock's: it is taken out of the spec before the socket's own options are read.
// A pulled socket's events are copied into a queue of its own (allocating: an exchange is rare, a stream is pushed);
// sock_recv waits on that queue while the module's call holds its lock, and its deliveries never take that lock, so
// neither waits for the other. A full queue holds the socket's reader until the module takes an event or closes it.

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/tetratelabs/wazero/api"

	"github.com/nina-ai-dev/nina-live/wire/sock"
)

// MaxRecvWait is the longest sock_recv waits.
const MaxRecvWait = 60 * time.Second

// pullQueue is how many events of a pulled socket wait for the module.
const pullQueue = 64

type pulled struct {
	ch   chan pullEvent
	done chan struct{} // closed when the module closes the socket (or is closed): its deliveries stop waiting
}

type pullEvent struct {
	k sock.Kind
	b []byte
}

func (p *Plugin) defPull(def func(string, api.GoModuleFunc, []api.ValueType, []api.ValueType)) {
	def("sock_recv", p.fSockRecv, []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i64})
}

// pullOption takes `Pull: yes` out of a socket's spec (an option: after the headers' blank line): the spec without
// it, and whether it was there. Any other value of Pull is a refusal.
func pullOption(spec []byte) ([]byte, bool, error) {
	head, opts, ok := bytes.Cut(spec, []byte("\n\n"))
	if !ok {
		return spec, false, nil
	}
	pull := false
	var kept [][]byte
	for _, l := range bytes.Split(opts, []byte("\n")) {
		k, v, ok := strings.Cut(string(l), ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "pull") {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "yes", "true":
				pull = true
			case "no", "false":
			default:
				return nil, false, errPullValue
			}
			continue
		}
		kept = append(kept, l)
	}
	if !pull {
		return spec, false, nil
	}
	out := append(append(bytes.Clone(head), '\n', '\n'), bytes.Join(kept, []byte("\n"))...)
	return out, true, nil
}

var errPullValue = errors.New("sock: Pull is yes or no")

// pulledDeliver is a pulled socket's delivery: the event copied into its queue (its reader waits while the queue is
// full, until the module takes one or closes the socket).
func pulledDeliver(pl *pulled) func(*sock.Sock, sock.Kind, []byte) {
	return func(_ *sock.Sock, k sock.Kind, b []byte) {
		select {
		case pl.ch <- pullEvent{k, bytes.Clone(b)}:
		case <-pl.done:
		}
	}
}

// closePulled stops a pulled socket's deliveries waiting (its queue is let go).
func (p *Plugin) closePulled(id uint32) {
	if pl := p.s.pull[id]; pl != nil {
		close(pl.done)
		delete(p.s.pull, id)
	}
}

// sock_recv(id, wait_ms, out) → kind<<32 | n: a pulled socket's next event (kind 1 open, 2 a frame, 3 closed: why,
// 4 refused: why), waiting at most wait_ms (≤ 60 s); a failure: "timeout", "needs N bytes" (the event larger than out:
// dropped), or no such socket.
func (p *Plugin) fSockRecv(ctx context.Context, m api.Module, st []uint64) {
	id, outP, outCap := uint32(st[0]), st[2], st[3]
	fail := func(why string) { st[0] = uint64(int64(refuse(m, outP, outCap, why))) }
	pl := p.s.pull[id]
	if pl == nil {
		fail("sock_recv: no pulled socket " + strconv.Itoa(int(id)))
		return
	}
	wait := time.Duration(uint32(st[1])) * time.Millisecond
	if wait > MaxRecvWait {
		wait = MaxRecvWait
	}
	var e pullEvent
	select {
	case e = <-pl.ch:
	default:
		t := time.NewTimer(wait)
		select {
		case e = <-pl.ch:
			t.Stop()
		case <-t.C:
			fail("timeout")
			return
		case <-ctx.Done():
			t.Stop()
			fail("sock_recv: " + ctx.Err().Error())
			return
		}
	}
	if e.k == sock.Closed { // gone: no event follows
		if s := p.s.byID[id]; s != nil {
			delete(p.s.ids, s)
			delete(p.s.byID, id)
		}
		p.closePulled(id)
	}
	n := give(m, outP, outCap, e.b)
	if n < 0 {
		st[0] = uint64(int64(n))
		return
	}
	st[0] = uint64(e.k)<<32 | uint64(n)
}
