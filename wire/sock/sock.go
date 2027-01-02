// Package sock is the messaging layer's socket (docs/design/messaging-layer.md): a websocket carrying frames (len24:
// a 3-byte big-endian length before each; or a websocket message each), bytes said once before the first frame (an
// intro), a Noise XX channel whose handshake messages its owner encodes (wire/noise), and a node codec (wire/node), so
// that its owner sees nodes as JSON, never frames. What travels is the owner's: nothing of a service's (URLs,
// headers, schemas) is here.
//
// Its events are pushed to its owner (Config.Deliver), one at a time, from its reading goroutine: open (with Noise:
// our ephemeral key, the handshake's first message for the owner to wrap), each frame, a frame refused (larger than
// its owner takes: its size, the socket stays open), closed. Its sends are queued and never block: a writing
// goroutine sends them. A frame read, opened and decoded allocates nothing once its buffers have grown.
package sock

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nina-ai-dev/nina-live/wire/node"
	"github.com/nina-ai-dev/nina-live/wire/noise"
)

// ErrClosed: a send on a socket closed (by its owner, the other side or the network).
var ErrClosed = errors.New("sock: closed")

// Kind is an event's.
type Kind int

const (
	Open    Kind = 1 // connected: with Noise, our ephemeral public key (32 bytes)
	Frame   Kind = 2 // a frame: a node's JSON (a codec), or its bytes
	Closed  Kind = 3 // closed by the other side or the network: why
	Refused Kind = 4 // a frame not delivered: why ("needs N bytes" when larger than its owner takes)
)

// Limits (the maintainer, 2026-12-08: 256 KB in, 64 KB out; larger refused and reported, never cut).
const (
	MaxIn    = 256 << 10 // a delivered frame (a node's JSON, or bytes)
	MaxOut   = 64 << 10  // a sent one, before encoding
	MaxFrame = 1 << 20   // a frame on the wire (a compressed node inflates to at most this)
	maxQueue = 1 << 20   // sends waiting
)

// Codecs a socket speaks.
const (
	Raw      = "raw"
	WABinary = "wa-binary" // the binary XMPP-like form (wire/node)
	XML      = "xml"       // XML text (allocates: wire/node's encoding/xml)
)

// Spec is what a socket is: its URL, its request's headers, its options.
type Spec struct {
	URL      *url.URL
	Header   [][2]string
	Len24    bool
	Intro    []byte
	Noise    bool
	NoiseKey string // the held key Noise's static key is
	Standard bool   // Noise-Variant: standard (rev. 34: message 1's empty payload hashed); else WhatsApp's
	MaxFrame int    // Max-Frame: a len24 frame longer than this closes the socket before it is read (0: MaxFrame, refused)
	Prologue []byte
	Codec    string
	Text     bool // its messages go as text frames (Home Assistant's websocket API takes no binary one); a raw socket's
}

var reserved = map[string]bool{"host": true, "upgrade": true, "connection": true, "sec-websocket-key": true,
	"sec-websocket-version": true, "sec-websocket-extensions": true, "content-length": true}

// ParseSpec reads a spec: `URL\n` + `Header: value\n`… + `\n` + options, one a line (`Frame: len24`, `Intro: <hex>`,
// `Noise: XX_25519_AESGCM_SHA256`, `Noise-Key: <held key>`, `Noise-Variant: whatsapp | standard`, `Prologue: <hex>`, `Codec: wa-binary | xml | raw`, `Text: yes`).
func ParseSpec(b []byte) (*Spec, error) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	if !sc.Scan() {
		return nil, errors.New("sock: a spec begins with its URL")
	}
	u, err := url.Parse(strings.TrimSpace(sc.Text()))
	if err != nil || (u.Scheme != "wss" && u.Scheme != "ws") || u.Host == "" {
		return nil, errors.New("sock: its URL is ws:// or wss://")
	}
	s := &Spec{URL: u, Codec: Raw}
	line := func() (string, string, bool, error) {
		t := sc.Text()
		k, v, ok := strings.Cut(t, ":")
		if !ok {
			return "", "", false, fmt.Errorf("sock: %q is not `Name: value`", t)
		}
		return strings.TrimSpace(k), strings.TrimSpace(v), true, nil
	}
	for sc.Scan() && sc.Text() != "" {
		k, v, _, err := line()
		if err != nil {
			return nil, err
		}
		if reserved[strings.ToLower(k)] || strings.ContainsAny(k+v, "\r\n") {
			return nil, fmt.Errorf("sock: the header %s is the socket's own", k)
		}
		s.Header = append(s.Header, [2]string{k, v})
	}
	for sc.Scan() {
		if sc.Text() == "" {
			continue
		}
		k, v, _, err := line()
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(k) {
		case "frame":
			if v != "len24" && v != "message" {
				return nil, errors.New("sock: Frame is len24 or message")
			}
			s.Len24 = v == "len24"
		case "intro":
			if s.Intro, err = hex.DecodeString(v); err != nil {
				return nil, errors.New("sock: Intro is hex")
			}
		case "prologue":
			if s.Prologue, err = hex.DecodeString(v); err != nil {
				return nil, errors.New("sock: Prologue is hex")
			}
		case "noise":
			if "Noise_"+v != noise.Name {
				return nil, errors.New("sock: Noise is XX_25519_AESGCM_SHA256")
			}
			s.Noise = true
		case "noise-key":
			s.NoiseKey = v
		case "max-frame": // a len24 frame past it ends the socket unread (a link where nothing may hold up the next)
			n, err := strconv.Atoi(v)
			if err != nil || n < 64 || n > MaxFrame {
				return nil, fmt.Errorf("sock: Max-Frame is bytes, 64 to %d", MaxFrame)
			}
			s.MaxFrame = n
		case "noise-variant": // whatsapp (its servers', the default) or standard (the specification's, rev. 34)
			if v != "whatsapp" && v != "standard" {
				return nil, errors.New("sock: Noise-Variant is whatsapp or standard")
			}
			s.Standard = v == "standard"
		case "text": // its messages as text frames: a server that refuses binary ones (Home Assistant closes the
			// connection, 1000, without a word; claudia, 2026-12-09)
			if v != "yes" && v != "no" {
				return nil, errors.New("sock: Text is yes or no")
			}
			s.Text = v == "yes"
		case "codec":
			if v != Raw && v != WABinary && v != XML {
				return nil, errors.New("sock: Codec is wa-binary, xml or raw")
			}
			s.Codec = v
		default:
			return nil, fmt.Errorf("sock: no option %s", k)
		}
	}
	if s.MaxFrame > 0 && !s.Len24 {
		return nil, errors.New("sock: Max-Frame is len24's")
	}
	if s.Standard && !s.Noise {
		return nil, errors.New("sock: Noise-Variant without Noise")
	}
	if s.Noise && s.NoiseKey == "" {
		return nil, errors.New("sock: Noise needs Noise-Key (a held key)")
	}
	if s.Text && (s.Noise || s.Len24 || len(s.Intro) > 0 || s.Codec != Raw) {
		return nil, errors.New("sock: Text is a raw socket's (no Noise, len24, Intro or codec: those are bytes)")
	}
	return s, nil
}

// Config is how a socket is made.
type Config struct {
	Static  noise.Static // Noise's static key (the spec's Noise-Key, held by its owner's ring)
	Dial    Dialer       // nil: the network
	TLS     *tls.Config  // nil: the system's roots
	Deliver func(s *Sock, k Kind, payload []byte)
	// Stream, when set, is the socket's connection instead of a websocket at the spec's URL: a plain stream (a
	// service's, wasmplug stream.go), its frames len24 (required), Noise and the rest as on a websocket.
	Stream func(ctx context.Context) (net.Conn, error)
}

// Sock is one socket.
type Sock struct {
	spec *Spec
	cfg  Config

	mu         sync.Mutex // the owner's calls and the goroutines
	hs         *noise.Handshake
	send, recv *noise.Cipher
	rawNext    bool // the handshake's last message goes as it is
	introSent  bool
	queue, ctl []byte // waiting: [4-byte length][a websocket message]…; control frames, framed
	closing    bool   // its owner closed it (no event of it then)
	ended      bool
	enc        *node.Transcoder // sends'
	binBuf     []byte           // a send's node encoded
	encBuf     []byte           // a send sealed
	wake       chan struct{}

	ws           *ws
	dec          *node.Transcoder // the reader's
	frame, out   []byte
	hdr          [3]byte
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	wq, cq, wbuf []byte // the writer's: sends, control frames, what it writes
	ephemeral    [32]byte
}

// Dial makes a socket and connects in the background: its first event is Open (or Closed, why).
func Dial(spec *Spec, cfg Config) (*Sock, error) {
	if cfg.Deliver == nil {
		return nil, errors.New("sock: no one to deliver to")
	}
	if cfg.Stream != nil && (!spec.Len24 || spec.Text || spec.Codec != Raw) {
		return nil, errors.New("sock: a plain stream's frames are len24, raw bytes")
	}
	s := &Sock{spec: spec, cfg: cfg, wake: make(chan struct{}, 1),
		enc: node.NewTranscoder(MaxFrame), dec: node.NewTranscoder(MaxFrame)}
	if spec.Noise {
		if cfg.Static == nil {
			return nil, errors.New("sock: Noise without its static key")
		}
		begin := noise.New
		if spec.Standard {
			begin = noise.NewStandard
		}
		hs, err := begin(noise.Name, spec.Prologue, true, cfg.Static)
		if err != nil {
			return nil, err
		}
		s.hs, s.ephemeral = hs, hs.Ephemeral()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go s.run(ctx)
	return s, nil
}

// Wait waits for its goroutines (after Close, or its end).
func (s *Sock) Wait() { s.wg.Wait() }

// Close closes it (its queued sends first, briefly); no Closed event follows. It does not wait.
func (s *Sock) Close() {
	s.mu.Lock()
	s.closing = true
	w := s.ws
	s.mu.Unlock()
	if w == nil {
		s.cancel() // still dialing
	} else {
		time.AfterFunc(5*time.Second, func() { w.c.Close() }) // a writer stuck on a dead network
	}
	s.signal()
}

func (s *Sock) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Sock) run(ctx context.Context) {
	defer s.wg.Done()
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	var w *ws
	var err error
	if s.cfg.Stream != nil {
		var c net.Conn
		if c, err = s.cfg.Stream(dctx); err == nil {
			w = rawStream(c)
		}
	} else {
		w, err = dialWS(dctx, s.spec.URL, s.spec.Header, s.cfg.Dial, s.cfg.TLS)
	}
	cancel()
	if err != nil {
		s.end(err)
		return
	}
	s.mu.Lock()
	s.ws = w
	closing := s.closing
	s.mu.Unlock()
	if closing {
		w.c.Close()
		s.end(nil)
		return
	}
	w.pong = func(p []byte) { s.control(10, p) }
	w.close = func(code int, _ string) { s.control(8, []byte{byte(code >> 8), byte(code)}) }
	s.wg.Add(1)
	go s.writer(w)
	if s.hs != nil {
		s.deliver(Open, s.ephemeral[:])
	} else {
		s.deliver(Open, nil)
	}
	s.end(s.read(w))
	w.c.Close()
	s.signal()
}

// end: its last event (unless its owner closed it).
func (s *Sock) end(err error) {
	s.mu.Lock()
	s.ended = true
	closing := s.closing
	s.mu.Unlock()
	s.cancel()
	if closing {
		return
	}
	why := "closed"
	if err != nil && err != io.EOF {
		why = err.Error()
	}
	s.cfg.Deliver(s, Closed, []byte(why))
}

func (s *Sock) deliver(k Kind, b []byte) {
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if !closing {
		s.cfg.Deliver(s, k, b)
	}
}

// refused: a frame not delivered (why: its size when that is why).
func (s *Sock) refused(need int, err error) {
	var buf [40]byte
	b := buf[:0]
	if err != nil {
		b = append(b, err.Error()...)
	} else {
		b = append(append(append(b, "needs "...), strconv.Itoa(need)...), " bytes"...)
	}
	s.deliver(Refused, b)
}

// read reads frames until the socket ends.
func (s *Sock) read(w *ws) error {
	for {
		var f []byte
		if s.spec.Len24 {
			if _, err := io.ReadFull(w, s.hdr[:]); err != nil {
				return err
			}
			n := int(s.hdr[0])<<16 | int(s.hdr[1])<<8 | int(s.hdr[2])
			if s.spec.MaxFrame > 0 && n > s.spec.MaxFrame { // its link's bound: the session ends, the frame unread
				return fmt.Errorf("a frame of %d bytes, past its %d", n, s.spec.MaxFrame)
			}
			if n > MaxFrame {
				if err := w.discard(n); err != nil {
					return err
				}
				s.skip()
				s.refused(n, nil)
				continue
			}
			if cap(s.frame) < n {
				s.frame = make([]byte, n, max(n, 64<<10))
			}
			f = s.frame[:n]
			if _, err := io.ReadFull(w, f); err != nil {
				return err
			}
		} else {
			b, n, err := w.message(&s.frame, MaxFrame)
			if err == errBig {
				s.skip()
				s.refused(n, nil)
				continue
			}
			if err != nil {
				return err
			}
			f = b
		}
		s.mu.Lock()
		recv, coded := s.recv, s.recv != nil || s.hs == nil
		s.mu.Unlock()
		if recv != nil {
			var err error
			if f, err = recv.Open(f[:0], f); err != nil {
				return errors.New("sock: a frame does not authenticate (the channel is broken)")
			}
		}
		if !coded || s.spec.Codec == Raw {
			if len(f) > MaxIn {
				s.refused(len(f), nil)
				continue
			}
			s.deliver(Frame, f)
			continue
		}
		b, need, err := s.decode(f)
		if err != nil || need > 0 {
			s.refused(need, err)
			continue
		}
		s.deliver(Frame, b)
	}
}

// skip: a frame refused unread still counts in the channel's nonces.
func (s *Sock) skip() {
	s.mu.Lock()
	if s.recv != nil {
		s.recv.Skip()
	}
	s.mu.Unlock()
}

// decode is frame's node as JSON (into s.out, kept): its bytes, or what it needs past MaxIn.
func (s *Sock) decode(f []byte) ([]byte, int, error) {
	if s.spec.Codec == XML {
		n, err := node.DecodeXML(f)
		if err != nil {
			return nil, 0, err
		}
		b, err := n.MarshalJSON()
		if err != nil || len(b) > MaxIn {
			return nil, len(b), err
		}
		return b, 0, nil
	}
	if s.out == nil {
		s.out = make([]byte, MaxIn)
	}
	n, err := s.dec.BinaryToJSON(f, s.out)
	if short, ok := err.(*node.ShortError); ok { // not errors.As: its target would escape, an allocation a frame
		return nil, short.Need, nil
	}
	return s.out[:n], 0, err
}

// Hello is noise_hello: hello is the responder's ephemeral key (32), its sealed static key (48) and its sealed
// payload; into out its static key (32) and the payload: their length.
func (s *Sock) Hello(hello, out []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hs == nil {
		return 0, errors.New("sock: no Noise handshake on it")
	}
	if len(hello) < 32+48+noise.Overhead {
		return 0, errors.New("sock: a hello is an ephemeral key (32), a sealed static key (48), a sealed payload")
	}
	if len(out) < 32+len(hello)-80-noise.Overhead {
		return 0, &node.ShortError{Need: 32 + len(hello) - 80 - noise.Overhead}
	}
	re := (*[32]byte)(hello[:32])
	n, err := s.hs.ReadHello(re, hello[32:80], hello[80:], out[32:])
	if err != nil {
		return 0, err
	}
	rs := s.hs.Peer()
	copy(out, rs[:])
	return 32 + n, nil
}

// Finish is noise_finish: into out our static key sealed (48) and payload sealed: their length. The next frame sent
// is the handshake's last, as it is; every frame after it is encrypted, both ways.
func (s *Sock) Finish(payload, out []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hs == nil {
		return 0, errors.New("sock: no Noise handshake on it")
	}
	if len(out) < 48+len(payload)+noise.Overhead {
		return 0, &node.ShortError{Need: 48 + len(payload) + noise.Overhead}
	}
	n, err := s.hs.WriteFinish(payload, (*[48]byte)(out[:48]), out[48:])
	if err != nil {
		return 0, err
	}
	if s.send, s.recv, err = s.hs.Split(); err != nil {
		return 0, err
	}
	s.rawNext = true
	return 48 + n, nil
}

// Send queues a frame: a node's JSON (a codec, its channel open) or bytes. Never blocks.
func (s *Sock) Send(payload []byte) error {
	if len(payload) > MaxOut {
		return fmt.Errorf("sock: a frame of %d bytes (at most %d)", len(payload), MaxOut)
	}
	if s.spec.Text && !utf8.Valid(payload) {
		return errors.New("sock: a text socket's message is UTF-8")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.ended {
		return ErrClosed
	}
	f := payload
	coded := s.hs == nil || (s.send != nil && !s.rawNext)
	if coded && s.spec.Codec != Raw {
		var err error
		if f, err = s.encode(payload); err != nil {
			return err
		}
	}
	if s.send != nil && !s.rawNext {
		if cap(s.encBuf) < len(f)+noise.Overhead {
			s.encBuf = make([]byte, 0, max(len(f)+noise.Overhead, 64<<10))
		}
		f = s.send.Seal(s.encBuf[:0], f)
	}
	s.rawNext = false
	size := len(f)
	if s.spec.MaxFrame > 0 && size > s.spec.MaxFrame {
		return fmt.Errorf("sock: a frame of %d bytes, past its Max-Frame %d", size, s.spec.MaxFrame)
	}
	if s.spec.Len24 {
		if size >= 1<<24 {
			return errors.New("sock: a frame past len24")
		}
		size += 3
	}
	if !s.introSent {
		size += len(s.spec.Intro)
	}
	if len(s.queue)+4+size > maxQueue {
		return errors.New("sock: its queue is full")
	}
	q := append(s.queue, byte(size>>24), byte(size>>16), byte(size>>8), byte(size))
	if !s.introSent {
		q = append(q, s.spec.Intro...)
		s.introSent = true
	}
	if s.spec.Len24 {
		q = append(q, byte(len(f)>>16), byte(len(f)>>8), byte(len(f)))
	}
	s.queue = append(q, f...)
	s.signal()
	return nil
}

// encode is a node's JSON in the codec's form (into its buffer). Under mu.
func (s *Sock) encode(doc []byte) ([]byte, error) {
	if s.spec.Codec == XML {
		var n node.Node
		if err := n.UnmarshalJSON(doc); err != nil {
			return nil, err
		}
		return node.EncodeXML(n)
	}
	if s.binBuf == nil {
		s.binBuf = make([]byte, 64<<10)
	}
	n, err := s.enc.JSONToBinary(doc, s.binBuf)
	if short, ok := err.(*node.ShortError); ok && short.Need <= MaxFrame {
		s.binBuf = make([]byte, short.Need)
		n, err = s.enc.JSONToBinary(doc, s.binBuf)
	}
	if err != nil {
		return nil, err
	}
	return s.binBuf[:n], nil
}

// control queues a control frame (a pong, a close's answer).
func (s *Sock) control(op byte, p []byte) {
	s.mu.Lock()
	s.ctl = append(s.ctl, op, byte(len(p)))
	s.ctl = append(s.ctl, p...)
	s.mu.Unlock()
	s.signal()
}

// writer sends what is queued, until the socket ends or its owner closes it (then its queue first, and a close).
func (s *Sock) writer(w *ws) {
	defer s.wg.Done()
	for {
		<-s.wake
		s.mu.Lock()
		s.wq, s.queue = s.queue, s.wq[:0]
		s.cq, s.ctl = s.ctl, s.cq[:0]
		closing, ended := s.closing, s.ended
		s.mu.Unlock()
		out := s.wbuf[:0]
		for i := 0; i < len(s.cq); { // control frames: op, length, payload
			op, n := s.cq[i], int(s.cq[i+1])
			out = w.frame(out, op, s.cq[i+2:i+2+n])
			i += 2 + n
		}
		op := byte(2) // binary; Text: yes, text
		if s.spec.Text {
			op = 1
		}
		for i := 0; i < len(s.wq); {
			n := int(s.wq[i])<<24 | int(s.wq[i+1])<<16 | int(s.wq[i+2])<<8 | int(s.wq[i+3])
			out = w.frame(out, op, s.wq[i+4:i+4+n])
			i += 4 + n
		}
		if closing {
			out = w.frame(out, 8, normalClose[:])
		}
		if len(out) > 0 { // no deadline a write (a pipe's allocates): a closing socket's conn is closed regardless
			if _, err := w.c.Write(out); err != nil {
				closing = true
			}
		}
		s.wbuf = out[:0]
		if closing || ended {
			w.c.Close()
			return
		}
	}
}

var normalClose = [2]byte{0x03, 0xe8} // 1000
