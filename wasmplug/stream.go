package wasmplug

// A service's socket (ABI.md, sock_open `service://NAME`): a plain stream to a service its plugin.yaml names in
// system.services (the radio's mpd), its frames lines (`Frame: line`), or len24 bytes (`Frame: len24`: wire/sock's
// socket on the plain stream, so Noise may seal it). A module names a service, never an address:
// where NAME is (tcp://host:port or unix:///path) is the deployment's (Config.Services: her setting on a host, the
// image's table in the car), so a plugin reaches no other local port (the car's signal broker, etcd) by a new door.
// The same calls as a websocket's: sock_send, sock_close, nina_recv or sock_recv (Pull: yes), at most MaxSockets.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nina-ai-dev/nina-live/wire/sock"
)

// MaxLine is the longest line a service's socket delivers or sends (without its newline).
const MaxLine = 64 << 10

// modSocket is what a module's socket id names: a websocket (wire/sock) or a service's stream.
type modSocket interface {
	Send(payload []byte) error
	Close()
	Wait()
}

// serviceSpec reads a `service://NAME` spec: the name, and its options. `Frame: line` (a line a frame, plain) or
// `Frame: len24` (a 3-byte length before each frame, its bytes raw), one of them required, since a stream has no
// frames of its own; with len24 also `Noise: XX_25519_AESGCM_SHA256`, `Noise-Key: <held key>` and `Prologue: <hex>`,
// as on a websocket (wire/sock): the same handshake (noise_hello, noise_finish) and every frame after it sealed.
// Headers are a websocket's: none here. A len24 spec comes back as the socket's (nil for a line's).
func serviceSpec(b []byte) (string, *sock.Spec, error) {
	head, opts, _ := bytes.Cut(b, []byte("\n\n"))
	first, rest, _ := bytes.Cut(head, []byte("\n"))
	u, err := url.Parse(strings.TrimSpace(string(first)))
	if err != nil || u.Scheme != "service" || u.Host == "" || (u.Path != "" && u.Path != "/") || u.User != nil ||
		u.RawQuery != "" {
		return "", nil, errors.New("sock: a service is service://NAME")
	}
	if len(bytes.TrimSpace(rest)) > 0 {
		return "", nil, errors.New("sock: a service's socket has no headers")
	}
	frame, noiseOpts := "", []string{}
	for _, l := range bytes.Split(opts, []byte("\n")) {
		if len(bytes.TrimSpace(l)) == 0 {
			continue
		}
		k, v, ok := strings.Cut(string(l), ":")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch {
		case ok && k == "frame" && (v == "line" || v == "len24"):
			frame = v
		case ok && k == "frame":
			return "", nil, errors.New("sock: a service's Frame is line or len24")
		case ok && (k == "noise" || k == "noise-key" || k == "noise-variant" || k == "prologue" || k == "max-frame"):
			noiseOpts = append(noiseOpts, strings.TrimSpace(string(l)))
		default:
			return "", nil, fmt.Errorf("sock: no option %s for a service", strings.TrimSpace(string(l)))
		}
	}
	switch {
	case frame == "":
		return "", nil, errors.New("sock: a service's socket says `Frame: line` or `Frame: len24`")
	case frame == "line" && len(noiseOpts) > 0:
		return "", nil, errors.New("sock: Noise on a service is len24's (its frames are sealed bytes, not lines)")
	case frame == "line":
		return u.Host, nil, nil
	}
	// the socket's own parser, on a stand-in URL: the options mean on a stream what they mean on a websocket
	spec, err := sock.ParseSpec([]byte("ws://service\n\nFrame: len24\n" + strings.Join(noiseOpts, "\n") + "\n"))
	if err != nil {
		return "", nil, err
	}
	spec.URL = nil
	return u.Host, spec, nil
}

// serviceAddr is where a service is: tcp://host:port, unix:///path or app://NAME, as the deployment says it.
func serviceAddr(where string) (network, addr string, err error) {
	u, err := url.Parse(where)
	switch {
	case err != nil:
	case u.Scheme == "tcp" && u.Host != "" && (u.Path == "" || u.Path == "/"):
		return "tcp", u.Host, nil
	case u.Scheme == "unix" && u.Host == "" && u.Path != "":
		return "unix", u.Path, nil
	case u.Scheme == "app" && u.Host != "" && (u.Path == "" || u.Path == "/"): // the app's stream (appstream.go)
		return "app", u.Host, nil
	}
	return "", "", fmt.Errorf("its address %q is not tcp://host:port, unix:///path or app://NAME", where)
}

// lineSock is a service's stream, its frames lines.
type lineSock struct {
	network, addr string
	deliver       func(k sock.Kind, b []byte)

	mu      sync.Mutex
	c       net.Conn
	queue   []byte // lines to write, each with its newline
	closing bool
	ended   bool
	wake    chan struct{}
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// dialLine connects in the background: its first event is Open, or Closed (why).
func dialLine(network, addr string, deliver func(sock.Kind, []byte)) *lineSock {
	ctx, cancel := context.WithCancel(context.Background())
	s := &lineSock{network: network, addr: addr, deliver: deliver, wake: make(chan struct{}, 1), cancel: cancel}
	s.wg.Add(1)
	go s.run(ctx)
	return s
}

func (s *lineSock) run(ctx context.Context) {
	defer s.wg.Done()
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	c, err := dialService(dctx, s.network, s.addr)
	cancel()
	if err != nil {
		s.end(errors.New("not reached")) // never its address: the deployment's, not the module's to learn
		return
	}
	s.mu.Lock()
	s.c = c
	closing := s.closing
	s.mu.Unlock()
	if closing {
		c.Close()
		s.end(nil)
		return
	}
	s.wg.Add(1)
	go s.writer(c)
	s.event(sock.Open, nil)
	r := bufio.NewReaderSize(c, 4<<10)
	var line []byte
	for {
		chunk, more, err := r.ReadLine()
		if err != nil {
			s.end(err)
			break
		}
		if len(line)+len(chunk) > MaxLine {
			s.end(fmt.Errorf("a line past %d bytes", MaxLine))
			break
		}
		line = append(line, chunk...)
		if more {
			continue
		}
		s.event(sock.Frame, line)
		line = line[:0]
	}
	c.Close()
	s.signal()
}

func (s *lineSock) writer(c net.Conn) {
	defer s.wg.Done()
	for {
		s.mu.Lock()
		q, closing, ended := s.queue, s.closing, s.ended
		s.queue = nil
		s.mu.Unlock()
		if len(q) > 0 {
			c.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := c.Write(q); err != nil {
				c.Close()
				return
			}
			continue
		}
		if closing || ended {
			c.Close()
			return
		}
		<-s.wake
	}
}

func (s *lineSock) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *lineSock) event(k sock.Kind, b []byte) {
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if !closing {
		s.deliver(k, b)
	}
}

func (s *lineSock) end(err error) {
	s.mu.Lock()
	s.ended = true
	closing := s.closing
	s.mu.Unlock()
	s.cancel()
	s.signal()
	if closing {
		return
	}
	why := "closed"
	if err != nil && err.Error() != "EOF" {
		why = err.Error()
	}
	s.deliver(sock.Closed, []byte(why))
}

// Send queues one line (its newline added). Never blocks.
func (s *lineSock) Send(payload []byte) error {
	if len(payload) > MaxLine {
		return fmt.Errorf("sock: a line of %d bytes (at most %d)", len(payload), MaxLine)
	}
	if bytes.ContainsAny(payload, "\r\n") {
		return errors.New("sock: a line has no newline of its own")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.ended {
		return sock.ErrClosed
	}
	if len(s.queue)+len(payload)+1 > maxLineQueue {
		return errors.New("sock: its queue is full")
	}
	s.queue = append(append(s.queue, payload...), '\n')
	s.signal()
	return nil
}

const maxLineQueue = 256 << 10

// Close closes it (its queued lines first, briefly); no Closed event follows. It does not wait.
func (s *lineSock) Close() {
	s.mu.Lock()
	s.closing = true
	c := s.c
	s.mu.Unlock()
	if c == nil {
		s.cancel()
	} else {
		time.AfterFunc(5*time.Second, func() { c.Close() })
		go func() { // the reader ends when the writer has written what was queued and closed the connection
			s.signal()
		}()
	}
	s.signal()
}

// Wait waits for its goroutines (after Close, or its end).
func (s *lineSock) Wait() { s.wg.Wait() }
