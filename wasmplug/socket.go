package wasmplug

// The messaging layer's transport for modules (docs/design/messaging-layer.md; wire/sock, wire/node, wire/proto):
// its sockets (sock_open, sock_send, sock_close), the Noise handshake's two steps (noise_hello, noise_finish), the
// node codec (node_decode, node_encode) and protobuf (proto_schema, proto_decode, proto_encode). A socket's events
// are pushed to the module's nina_recv export, under the same lock as its other calls.

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/tetratelabs/wazero/api"

	"github.com/nina-ai-dev/nina-live/wire/keys"
	"github.com/nina-ai-dev/nina-live/wire/node"
	wproto "github.com/nina-ai-dev/nina-live/wire/proto"
	"github.com/nina-ai-dev/nina-live/wire/sock"
)

// MaxSockets a module has open at once.
const MaxSockets = 4

// socketState is a plugin's sockets, codec and schemas.
type socketState struct {
	recv    api.Function         // its nina_recv (none: no sockets)
	byID    map[uint32]modSocket // a websocket (*sock.Sock) or a service's stream (*lineSock, stream.go)
	ids     map[modSocket]uint32
	pull    map[uint32]*pulled // its pulled sockets' queues (pull.go)
	next    uint32
	tr      *node.Transcoder // node_decode, node_encode
	schemas *wproto.Schemas
	dial    sock.Dialer
	tls     *tls.Config
	reason  [64]byte // a refusal delivered (its in-buffer too small)
}

// heldStatic is a socket's Noise static key: a key Nina holds for the module.
type heldStatic struct {
	r    *keys.Ring
	name []byte
}

func (h heldStatic) Public(pub *[32]byte) error   { return h.r.Public(h.name, pub) }
func (h heldStatic) DH(peer, out *[32]byte) error { return h.r.DH(h.name, peer, out) }

func (p *Plugin) defSockets(def func(string, api.GoModuleFunc, []api.ValueType, []api.ValueType)) {
	n := func(k int) []api.ValueType {
		t := make([]api.ValueType, k)
		for i := range t {
			t[i] = i32
		}
		return t
	}
	r32 := []api.ValueType{i32}
	def("sock_open", p.fSockOpen, n(4), r32)
	def("sock_send", p.fSockSend, n(3), r32)
	def("sock_close", p.fSockClose, n(1), r32)
	def("noise_hello", p.fNoiseHello, n(5), r32)
	def("noise_finish", p.fNoiseFinish, n(5), r32)
	def("node_decode", p.fNodeDecode, n(6), r32)
	def("node_encode", p.fNodeEncode, n(6), r32)
	def("proto_schema", p.fProtoSchema, n(4), r32)
	def("proto_decode", p.fProtoDecode, n(6), r32)
	def("proto_encode", p.fProtoEncode, n(6), r32)
	p.defPull(def)
}

// closeSockets closes its sockets (no events follow): to wait for, after its lock is let go.
func (p *Plugin) closeSockets() []modSocket {
	var all []modSocket
	for s := range p.s.ids {
		s.Close()
		all = append(all, s)
	}
	for id := range p.s.pull {
		p.closePulled(id)
	}
	p.s.byID, p.s.ids = nil, nil
	return all
}

// deliver is a socket's event, pushed to nina_recv(sock, kind, n) with its payload in the in-buffer; its answer, when
// not empty, is sent on the socket at once. Allocates nothing.
func (p *Plugin) deliver(s modSocket, k sock.Kind, b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, ok := p.s.ids[s]
	if !ok || p.mod == nil {
		return
	}
	if k == sock.Closed {
		delete(p.s.ids, s)
		delete(p.s.byID, id)
	}
	ctx := context.Background()
	if err := p.put(ctx, b); err != nil { // its in-buffer is smaller: refused, with its size
		r := append(append(append(p.s.reason[:0], "needs "...), strconv.Itoa(len(b))...), " bytes"...)
		if k != sock.Frame || p.put(ctx, r) != nil {
			fmt.Fprintf(p.c.Log, "socket %d: an event of %d bytes, past its in-buffer\n", id, len(b))
			return
		}
		k, b = sock.Refused, r
	}
	p.stack[0], p.stack[1], p.stack[2] = uint64(id), uint64(k), uint64(len(b))
	a, err := p.answer(ctx, p.s.recv)
	if err != nil {
		fmt.Fprintf(p.c.Log, "its nina_recv: %v\n", err)
		return
	}
	if len(a) > 0 && k != sock.Closed {
		if err := s.Send(a); err != nil {
			fmt.Fprintf(p.c.Log, "socket %d: its answer not sent: %v\n", id, err)
		}
	}
}

func (p *Plugin) sockOf(st []uint64) modSocket { return p.s.byID[uint32(st[0])] }

// wsOf is a Noise-capable socket by its id: a websocket, or a service's stream in len24 frames (a line's has none).
func (p *Plugin) wsOf(st []uint64) *sock.Sock {
	s, _ := p.s.byID[uint32(st[0])].(*sock.Sock)
	return s
}

// sock_open(spec, out) → id: a socket (its events: nina_recv). spec: `URL\n` + headers + `\n` + options.
func (p *Plugin) fSockOpen(_ context.Context, m api.Module, st []uint64) {
	what := "sock_open"
	raw, pull, err := pullOption(view(m, st[0], st[1])) // pull.go: its events taken by sock_recv, not pushed
	if err != nil {
		i32res(st, refuse(m, st[2], st[3], what+": "+err.Error()))
		return
	}
	if p.s.recv == nil && !pull {
		i32res(st, refuse(m, st[2], st[3], what+": the module has no nina_recv export"))
		return
	}
	if len(p.s.ids) >= MaxSockets {
		i32res(st, refuse(m, st[2], st[3], what+": "+strconv.Itoa(MaxSockets)+" sockets open already"))
		return
	}
	if bytes.HasPrefix(raw, []byte("service://")) {
		i32res(st, p.openService(m, st, raw, pull))
		return
	}
	spec, err := sock.ParseSpec(raw)
	if err != nil {
		i32res(st, refuse(m, st[2], st[3], what+": "+err.Error()))
		return
	}
	i32res(st, p.openSock(m, st, spec, pull, nil))
}

// sock_send(id, payload) → n: queued (a node's JSON with a codec, or bytes); -1 closed or no such socket, -2
// refused (too large, not a node, its queue full): her log says why.
func (p *Plugin) fSockSend(_ context.Context, m api.Module, st []uint64) {
	s := p.sockOf(st)
	if s == nil {
		i32res(st, -1)
		return
	}
	b := view(m, st[1], st[2])
	if err := s.Send(b); err != nil {
		fmt.Fprintf(p.c.Log, "sock_send: %v\n", err)
		if err == sock.ErrClosed {
			i32res(st, -1)
		} else {
			i32res(st, -2)
		}
		return
	}
	i32res(st, int32(len(b)))
}

// sock_close(id) → 0: closed (no event follows).
func (p *Plugin) fSockClose(_ context.Context, m api.Module, st []uint64) {
	if s := p.sockOf(st); s != nil {
		s.Close()
		delete(p.s.ids, s)
		delete(p.s.byID, uint32(st[0]))
	}
	p.closePulled(uint32(st[0]))
	i32res(st, 0)
}

// noise_hello(id, hello, out) → n: hello = the responder's ephemeral key (32), its static key sealed (48), its
// payload sealed; out: its static key (32) and its payload.
func (p *Plugin) fNoiseHello(_ context.Context, m api.Module, st []uint64) {
	s := p.wsOf(st)
	if s == nil {
		i32res(st, refuse(m, st[3], st[4], "noise_hello: no such websocket"))
		return
	}
	n, err := s.Hello(view(m, st[1], st[2]), out(m, st[3], st[4]))
	done(m, st, st[3], st[4], "noise_hello", n, err)
}

// noise_finish(id, payload, out) → n: our static key sealed (48) and the payload sealed. The next frame it sends is
// the handshake's last, as it is; every frame after it is encrypted, both ways.
func (p *Plugin) fNoiseFinish(_ context.Context, m api.Module, st []uint64) {
	s := p.wsOf(st)
	if s == nil {
		i32res(st, refuse(m, st[3], st[4], "noise_finish: no such websocket"))
		return
	}
	n, err := s.Finish(view(m, st[1], st[2]), out(m, st[3], st[4]))
	done(m, st, st[3], st[4], "noise_finish", n, err)
}

func (p *Plugin) transcoder() *node.Transcoder {
	if p.s.tr == nil {
		p.s.tr = node.NewTranscoder(sock.MaxFrame)
	}
	return p.s.tr
}

// node_decode(codec, in, out) → n: a frame (wa-binary: its flags byte first) or XML text, as the node's JSON.
func (p *Plugin) fNodeDecode(_ context.Context, m api.Module, st []uint64) {
	codec, in, o := view(m, st[0], st[1]), view(m, st[2], st[3]), out(m, st[4], st[5])
	switch string(codec) {
	case sock.WABinary:
		n, err := p.transcoder().BinaryToJSON(in, o)
		done(m, st, st[4], st[5], "node_decode", n, err)
	case sock.XML:
		nd, err := node.DecodeXML(in)
		if err != nil {
			done(m, st, st[4], st[5], "node_decode", 0, err)
			return
		}
		b, err := nd.MarshalJSON()
		if err != nil {
			done(m, st, st[4], st[5], "node_decode", 0, err)
			return
		}
		i32res(st, give(m, st[4], st[5], b))
	default:
		i32res(st, refuse(m, st[4], st[5], "node_decode: a codec is wa-binary or xml"))
	}
}

// node_encode(codec, json, out) → n: a node's JSON as a frame (wa-binary: its flags byte 0 first) or XML text.
func (p *Plugin) fNodeEncode(_ context.Context, m api.Module, st []uint64) {
	codec, in, o := view(m, st[0], st[1]), view(m, st[2], st[3]), out(m, st[4], st[5])
	switch string(codec) {
	case sock.WABinary:
		n, err := p.transcoder().JSONToBinary(in, o)
		done(m, st, st[4], st[5], "node_encode", n, err)
	case sock.XML:
		var nd node.Node
		if err := nd.UnmarshalJSON(in); err != nil {
			done(m, st, st[4], st[5], "node_encode", 0, err)
			return
		}
		b, err := node.EncodeXML(nd)
		if err != nil {
			done(m, st, st[4], st[5], "node_encode", 0, err)
			return
		}
		i32res(st, give(m, st[4], st[5], b))
	default:
		i32res(st, refuse(m, st[4], st[5], "node_encode: a codec is wa-binary or xml"))
	}
}

func (p *Plugin) schemas() *wproto.Schemas {
	if p.s.schemas == nil {
		p.s.schemas = wproto.New()
	}
	return p.s.schemas
}

// proto_schema(fdset, out) → n: a FileDescriptorSet's files added to its schemas (how many; a file there already is
// kept); a failure's reason in out.
func (p *Plugin) fProtoSchema(_ context.Context, m api.Module, st []uint64) {
	n, err := p.schemas().Load(view(m, st[0], st[1]))
	done(m, st, st[2], st[3], "proto_schema", n, err)
}

// proto_decode(type, bytes, out) → n: a message of its schemas' type (a full name) as JSON (protojson's).
func (p *Plugin) fProtoDecode(_ context.Context, m api.Module, st []uint64) {
	n, err := p.schemas().Decode(view(m, st[0], st[1]), view(m, st[2], st[3]), out(m, st[4], st[5]))
	done(m, st, st[4], st[5], "proto_decode", n, err)
}

// proto_encode(type, json, out) → n: a message's JSON in its wire form.
func (p *Plugin) fProtoEncode(_ context.Context, m api.Module, st []uint64) {
	n, err := p.schemas().Encode(view(m, st[0], st[1]), view(m, st[2], st[3]), out(m, st[4], st[5]))
	done(m, st, st[4], st[5], "proto_encode", n, err)
}

// openService opens a service's stream (stream.go): its name from the plugin's own (Config.Services, the deployment's
// addresses of the services its plugin.yaml names), never an address from the module. Returns its id, or a refusal.
func (p *Plugin) openService(m api.Module, st []uint64, raw []byte, pull bool) int32 {
	const what = "sock_open"
	name, spec, err := serviceSpec(raw)
	if err != nil {
		return refuse(m, st[2], st[3], what+": "+err.Error())
	}
	where, ok := p.c.Services[name]
	if !ok {
		return refuse(m, st[2], st[3], what+": no service "+name+" here (its plugin.yaml's system.services, "+
			"placed by the deployment)")
	}
	network, addr, err := serviceAddr(where)
	if err != nil {
		fmt.Fprintf(p.c.Log, "sock_open: service %s: %v\n", name, err)
		return refuse(m, st[2], st[3], what+": service "+name+": its address here is not usable (her log)")
	}
	if spec != nil { // len24, Noise perhaps: the websocket's socket on this stream
		return p.openSock(m, st, spec, pull, func(ctx context.Context) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, errors.New("not reached") // never its address: the deployment's
			}
			return c, nil
		})
	}
	if p.s.byID == nil {
		p.s.byID, p.s.ids = map[uint32]modSocket{}, map[modSocket]uint32{}
	}
	p.s.next++
	id := p.s.next
	var s *lineSock
	if pull {
		pl := &pulled{ch: make(chan pullEvent, pullQueue), done: make(chan struct{})}
		if p.s.pull == nil {
			p.s.pull = map[uint32]*pulled{}
		}
		p.s.pull[id] = pl
		s = dialLine(network, addr, pulledDeliver(pl))
	} else {
		var self *lineSock
		ready := make(chan struct{})
		s = dialLine(network, addr, func(k sock.Kind, b []byte) { <-ready; p.deliver(self, k, b) })
		self = s
		defer close(ready) // its first event waits until it is registered (below)
	}
	p.s.byID[id], p.s.ids[s] = s, id
	return int32(id)
}

// openSock opens a socket of spec: a websocket, or (stream set) the same over a service's plain stream.
func (p *Plugin) openSock(m api.Module, st []uint64, spec *sock.Spec, pull bool,
	stream func(context.Context) (net.Conn, error)) int32 {
	const what = "sock_open"
	cfg := sock.Config{Dial: p.s.dial, TLS: p.s.tls, Stream: stream,
		Deliver: func(s *sock.Sock, k sock.Kind, b []byte) { p.deliver(s, k, b) }}
	var pl *pulled
	if pull {
		pl = &pulled{ch: make(chan pullEvent, pullQueue), done: make(chan struct{})}
		f := pulledDeliver(pl)
		cfg.Deliver = func(_ *sock.Sock, k sock.Kind, b []byte) { f(k, b) }
	}
	if spec.Noise {
		w, err := p.store()
		if err != nil {
			return refuse(m, st[2], st[3], what+": its store: "+err.Error())
		}
		h := heldStatic{w.ring, []byte(spec.NoiseKey)}
		var pub [32]byte
		if err := h.Public(&pub); err != nil {
			return refuse(m, st[2], st[3], what+": its Noise-Key "+spec.NoiseKey+": "+err.Error())
		}
		cfg.Static = h
	}
	if p.s.byID == nil {
		p.s.byID, p.s.ids = map[uint32]modSocket{}, map[modSocket]uint32{}
	}
	p.s.next++
	id := p.s.next
	s, err := sock.Dial(spec, cfg)
	if err != nil {
		if pl != nil {
			close(pl.done)
		}
		return refuse(m, st[2], st[3], what+": "+err.Error())
	}
	// its first event waits for this call's lock, so it finds it registered
	p.s.byID[id], p.s.ids[s] = s, id
	if pl != nil {
		if p.s.pull == nil {
			p.s.pull = map[uint32]*pulled{}
		}
		p.s.pull[id] = pl
	}
	return int32(id)
}
