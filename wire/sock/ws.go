package sock

// A websocket client (RFC 6455), just what a channel needs: binary messages, pings answered, a close. Its own (and
// small) so that reading a message allocates nothing: its buffers are made once and a message's bytes are read
// straight into the socket's frame buffer.

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Dialer makes a socket's connection (nil: the network's; tests give a pipe).
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// ws is one websocket connection: its reading side (one goroutine) and the writing side's framing.
type ws struct {
	c     net.Conn
	br    *bufio.Reader
	left  int64 // a data frame's payload bytes not yet read
	fin   bool  // the frame being read is its message's last
	ended bool  // a message ended (no frame of it left)
	ctl   [125]byte
	hdr   [14]byte
	mask  *mrand.ChaCha8
	pong  func(payload []byte) // the reader's pings, answered by the writer
	close func(code int, reason string)
	raw   bool // a plain stream, no websocket framing (Config.Stream: a service's stream with len24 frames)
}

// rawStream is a plain stream as a ws: its bytes are read and written as they are; len24 frames it.
func rawStream(c net.Conn) *ws { return &ws{c: c, br: bufio.NewReaderSize(c, 64<<10), raw: true} }

// dialWS connects and upgrades: u is ws:// or wss://, header the caller's (Origin and the like).
func dialWS(ctx context.Context, u *url.URL, header [][2]string, dial Dialer, tc *tls.Config) (*ws, error) {
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	if dial == nil {
		d := &net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}
		dial = d.DialContext
	}
	c, err := dial(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*ws, error) { c.Close(); return nil, err }
	if u.Scheme == "wss" {
		cfg := &tls.Config{}
		if tc != nil {
			cfg = tc.Clone()
		}
		if cfg.ServerName == "" {
			cfg.ServerName = u.Hostname()
		}
		cfg.NextProtos = []string{"http/1.1"}
		t := tls.Client(c, cfg)
		if err := t.HandshakeContext(ctx); err != nil {
			return fail(err)
		}
		c = t
	}
	if dl, ok := ctx.Deadline(); ok {
		c.SetDeadline(dl)
	}
	var k [16]byte
	rand.Read(k[:])
	key := base64.StdEncoding.EncodeToString(k[:])
	path := u.RequestURI()
	var b strings.Builder
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", path, u.Host, key)
	for _, h := range header {
		fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	if _, err := io.WriteString(c, b.String()); err != nil {
		return fail(err)
	}
	br := bufio.NewReaderSize(c, 64<<10)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		return fail(err)
	}
	resp.Body.Close()
	sum := sha1.Sum([]byte(key + wsGUID))
	if resp.StatusCode != http.StatusSwitchingProtocols {
		return fail(fmt.Errorf("websocket: the server answered %s", resp.Status))
	}
	if !strings.EqualFold(resp.Header.Get("Upgrade"), "websocket") ||
		resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return fail(errors.New("websocket: not an upgrade to a websocket"))
	}
	c.SetDeadline(time.Time{})
	var seed [32]byte
	rand.Read(seed[:])
	return &ws{c: c, br: br, ended: true, mask: mrand.NewChaCha8(seed)}, nil
}

var errClosed = errors.New("websocket: closed by the server")

// next reads frame headers until a data frame's (answering control frames): its payload is then left bytes.
func (w *ws) next() error {
	for {
		if _, err := io.ReadFull(w.br, w.hdr[:2]); err != nil {
			return err
		}
		b0, b1 := w.hdr[0], w.hdr[1]
		if b0&0x70 != 0 {
			return errors.New("websocket: an extension's bits (none was agreed)")
		}
		if b1&0x80 != 0 {
			return errors.New("websocket: a masked frame from the server")
		}
		op, n := b0&0x0f, int64(b1&0x7f)
		switch n {
		case 126:
			if _, err := io.ReadFull(w.br, w.hdr[2:4]); err != nil {
				return err
			}
			n = int64(w.hdr[2])<<8 | int64(w.hdr[3])
		case 127:
			if _, err := io.ReadFull(w.br, w.hdr[2:10]); err != nil {
				return err
			}
			n = 0
			for _, c := range w.hdr[2:10] {
				n = n<<8 | int64(c)
			}
			if n < 0 {
				return errors.New("websocket: a frame's length")
			}
		}
		if op >= 8 { // control: at most 125 bytes, never fragmented
			if n > 125 || b0&0x80 == 0 {
				return errors.New("websocket: a control frame too long or fragmented")
			}
			p := w.ctl[:n]
			if _, err := io.ReadFull(w.br, p); err != nil {
				return err
			}
			switch op {
			case 8:
				code, reason := 1005, ""
				if len(p) >= 2 {
					code, reason = int(p[0])<<8|int(p[1]), string(p[2:])
				}
				if w.close != nil {
					w.close(code, reason)
				}
				if reason != "" {
					return fmt.Errorf("%w (%d: %s)", errClosed, code, reason)
				}
				return fmt.Errorf("%w (%d)", errClosed, code)
			case 9:
				if w.pong != nil {
					w.pong(p)
				}
			}
			continue
		}
		switch {
		case op == 0 && w.ended:
			return errors.New("websocket: a continuation without its message")
		case op != 0 && !w.ended:
			return errors.New("websocket: a message inside another")
		case op != 0 && op != 1 && op != 2:
			return fmt.Errorf("websocket: opcode %d", op)
		}
		w.left, w.fin, w.ended = n, b0&0x80 != 0, false
		if n == 0 && w.fin {
			w.ended = true
			if op == 0 { // an empty last frame ends its message (gorilla's server writes a large one so): its reader sees
				return nil // the end; else it read on into the next message and waited for ever (plugin-unification §9)
			}
		}
		if n > 0 {
			return nil
		}
	}
}

// Read reads a message's data, across its frames and across messages (a stream: len24 frames span them).
func (w *ws) Read(p []byte) (int, error) {
	if w.raw {
		return w.br.Read(p)
	}
	for w.left == 0 {
		if !w.ended && w.fin {
			w.ended = true
		}
		if err := w.next(); err != nil {
			return 0, err
		}
	}
	if int64(len(p)) > w.left {
		p = p[:w.left]
	}
	n, err := w.br.Read(p)
	w.left -= int64(n)
	if w.left == 0 && w.fin {
		w.ended = true
	}
	return n, err
}

// message reads one whole message into buf (grown up to max, kept): its bytes; past max, its length and errBig
// (its bytes read and dropped).
func (w *ws) message(buf *[]byte, max int) ([]byte, int, error) {
	if w.raw {
		return nil, 0, errors.New("sock: a plain stream has no messages (its frames are len24)")
	}
	b, total, drop := (*buf)[:0], 0, false
	for {
		if w.left == 0 {
			if err := w.next(); err != nil {
				return nil, 0, err
			}
		}
		if !drop && total+int(w.left) > max {
			drop = true
		}
		if drop {
			n, err := w.br.Discard(int(min(w.left, 1<<30)))
			w.left -= int64(n)
			total += n
			if err != nil {
				return nil, 0, err
			}
		} else {
			if cap(b) < total+int(w.left) {
				nb := make([]byte, total, max)
				copy(nb, b)
				b = nb
			}
			b = b[:total+int(w.left)]
			n, err := io.ReadFull(w.br, b[total:])
			total += n
			w.left -= int64(n)
			if err != nil {
				return nil, 0, err
			}
		}
		if w.left == 0 && w.fin {
			w.ended = true
			*buf = b[:0]
			if drop {
				return nil, total, errBig
			}
			return b, total, nil
		}
	}
}

// discard reads and drops n bytes of the stream.
func (w *ws) discard(n int) error {
	if w.raw {
		_, err := w.br.Discard(n)
		return err
	}
	for n > 0 {
		if w.left == 0 {
			if w.fin {
				w.ended = true
			}
			if err := w.next(); err != nil {
				return err
			}
		}
		k, err := w.br.Discard(int(min(int64(n), w.left)))
		w.left -= int64(k)
		n -= k
		if err != nil {
			return err
		}
	}
	if w.left == 0 && w.fin {
		w.ended = true
	}
	return nil
}

var errBig = errors.New("too large")

// frame appends one masked frame (FIN, opcode op) of payload p to dst.
func (w *ws) frame(dst []byte, op byte, p []byte) []byte {
	if w.raw { // a plain stream: its data as it is; a websocket's control frames (pong, close) have no place in it
		if op == 1 || op == 2 {
			dst = append(dst, p...)
		}
		return dst
	}
	dst = append(dst, 0x80|op)
	switch n := len(p); {
	case n < 126:
		dst = append(dst, 0x80|byte(n))
	case n < 1<<16:
		dst = append(dst, 0x80|126, byte(n>>8), byte(n))
	default:
		dst = append(dst, 0x80|127, 0, 0, 0, 0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	m := uint32(w.mask.Uint64())
	k := [4]byte{byte(m >> 24), byte(m >> 16), byte(m >> 8), byte(m)}
	dst = append(dst, k[:]...)
	at := len(dst)
	dst = append(dst, p...)
	for i := range p {
		dst[at+i] ^= k[i&3]
	}
	return dst
}
