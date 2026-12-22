// Package ivxaudio is a plugin host's client of the car's audio service (ivx-audiod's port, version 1: ivx-hmi
// audiod/README.md at 4d15911, agreed on s-5a657c06 step 3): it gives a module the audio facility's ops (wasmplug
// audio.go) and tells it the service's decisions as the facility's events.
//
// One connection per host, SOCK_SEQPACKET, one JSON object a packet. Who the host is, the service learns from the
// process (its supervisor's name); the client says nothing of it, except to the test fixture (Options.Hello), which
// runs outside a supervisor. A request's answer comes before the events it causes.
//
// Leases are GAIN, 30 s; the client renews every 10 s while the module answered within the last 20 s (Options.Alive),
// so a module that hangs loses its sound within 30 s; a closed one loses it at once (Close).
package ivxaudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// Renew: how often a held lease is renewed; Fresh: how recent the module's last answer must be for it.
const (
	Renew = 10 * time.Second
	Fresh = 20 * time.Second
)

// Options of a client.
type Options struct {
	Socket string // the service's socket (/run/ivx/audio.sock)
	Stream string // the system part its manifest names and the module plays on (mpd)
	// Hello: only for ivx-audiod-fixture, which knows nobody by process: the plugin's name, said first. "" in a
	// product: the real service would close the connection on it.
	Hello string
	// Event: an event for the module (wasmplug Plugin.AudioEvent), JSON. Called in order from a goroutine of the
	// client's own, never from its reader and never under a Do: the module may call an op inside it, whose answer
	// only the reader brings (ivx-plugin, s-5a657c06: a pause's intent waited 5 s for the reader that called it).
	Event func(ev []byte)
	// Alive: when the module last answered a call (the host's); nil: always.
	Alive func() time.Time
	Log   func(format string, args ...any)
	// Renew and Fresh: 0 the constants (a test's shorter)
	Renew, Fresh time.Duration
}

// Client is the connection and the module's one lease.
type Client struct {
	o Options

	mu      sync.Mutex
	conn    *net.UnixConn
	next    int
	waiting map[int]chan map[string]any
	stream  bool  // registered on this connection
	lease   int64 // held lease (0: none)
	state   string
	paused  bool // suspended: the next Restored is a resume
	done    chan struct{}
	closed  bool

	tmu  sync.Mutex
	told [][]byte      // events not yet given to the module, in order
	wake chan struct{} // something was told
}

// New is a client; it connects at its first op.
func New(o Options) *Client {
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	if o.Alive == nil {
		o.Alive = time.Now
	}
	if o.Renew <= 0 {
		o.Renew = Renew
	}
	if o.Fresh <= 0 {
		o.Fresh = Fresh
	}
	c := &Client{o: o, waiting: map[int]chan map[string]any{}, done: make(chan struct{}), wake: make(chan struct{}, 1)}
	if o.Event != nil {
		go c.deliver()
	}
	return c
}

// tell queues an event for the module; the reader never waits on it.
func (c *Client) tell(ev map[string]any) {
	if c.o.Event == nil {
		return
	}
	b, _ := json.Marshal(ev)
	c.tmu.Lock()
	c.told = append(c.told, b)
	c.tmu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// deliver gives the module its events one by one, in the order told, until the client is closed.
func (c *Client) deliver() {
	for {
		select {
		case <-c.done:
			return
		case <-c.wake:
		}
		for {
			c.tmu.Lock()
			if len(c.told) == 0 {
				c.tmu.Unlock()
				break
			}
			b := c.told[0]
			c.told = c.told[1:]
			c.tmu.Unlock()
			select {
			case <-c.done:
				return
			default:
			}
			c.o.Event(b)
		}
	}
}

// Do answers an op of the module's audio facility.
func (c *Client) Do(ctx context.Context, op, arg string) (string, error) {
	switch op {
	case "focus":
		return c.focus(ctx)
	case "release":
		return "{}", c.release(ctx)
	case "intent":
		w, ok := intents[arg]
		if !ok {
			return "", fmt.Errorf("intent %q: playing, paused, stopped or source_changed", arg)
		}
		_, err := c.ask(ctx, map[string]any{"op": "ReportPlaybackIntent", "stream": c.o.Stream, "intent": w})
		return "{}", err
	case "state":
		c.mu.Lock()
		defer c.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"held": c.lease != 0, "state": c.state})
		return string(b), nil
	}
	return "", fmt.Errorf("no op %s", op)
}

var intents = map[string]string{"playing": "Playing", "paused": "Paused", "stopped": "Stopped", "source_changed": "SourceChanged"}

// waitStates: the answer's state as the module's word.
var waitStates = map[string]string{"Pending": "waiting", "Delayed": "delayed", "Denied": "denied"}

func (c *Client) focus(ctx context.Context) (string, error) {
	c.mu.Lock()
	held, registered := c.lease, c.stream && c.conn != nil
	c.mu.Unlock()
	if held != 0 {
		return `{"state":"granted"}`, nil
	}
	if !registered {
		if _, err := c.ask(ctx, map[string]any{"op": "RegisterStream", "stream": c.o.Stream}); err != nil {
			return "", err
		}
		c.mu.Lock()
		c.stream = true
		c.mu.Unlock()
	}
	a, err := c.ask(ctx, map[string]any{"op": "RequestFocus", "stream": c.o.Stream, "mode": "GAIN"})
	if err != nil {
		return "", err
	}
	st, _ := a["state"].(string)
	word := waitStates[st]
	if word == "" {
		word = "waiting"
	}
	c.mu.Lock()
	if st != "Denied" {
		if l, ok := a["lease"].(float64); ok && c.lease == 0 { // an event may have granted it already
			c.lease, c.state = int64(l), word
		}
	}
	c.mu.Unlock()
	return `{"state":"` + word + `"}`, nil
}

func (c *Client) release(ctx context.Context) error {
	c.mu.Lock()
	l := c.lease
	c.lease, c.state, c.paused = 0, "", false
	c.mu.Unlock()
	if l == 0 {
		return nil
	}
	_, err := c.ask(ctx, map[string]any{"op": "ReleaseFocus", "lease": l})
	return err
}

// ask sends a request and waits for its answer; a reason other than None is the error, in the service's word.
func (c *Client) ask(ctx context.Context, req map[string]any) (map[string]any, error) {
	if err := c.connect(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.next++
	id := c.next
	req["id"] = id
	ch := make(chan map[string]any, 1)
	c.waiting[id] = ch
	conn := c.conn
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.waiting, id); c.mu.Unlock() }()
	b, _ := json.Marshal(req)
	if _, err := conn.Write(b); err != nil {
		c.lost("the audio service went away")
		return nil, fmt.Errorf("the audio service: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	select {
	case a, ok := <-ch:
		if !ok {
			return nil, errors.New("the audio service went away")
		}
		if r, _ := a["reason"].(string); r != "" && r != "None" {
			return a, fmt.Errorf("the audio service refused %s: %s", req["op"], r)
		}
		return a, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("the audio service did not answer %s", req["op"])
	}
}

func (c *Client) connect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("closed")
	}
	if c.conn != nil {
		return nil
	}
	conn, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: c.o.Socket, Net: "unixpacket"})
	if err != nil {
		return errors.New("the audio service is not there")
	}
	if c.o.Hello != "" {
		b, _ := json.Marshal(map[string]any{"op": "Hello", "client": c.o.Hello})
		if _, err := conn.Write(b); err != nil {
			conn.Close()
			return errors.New("the audio service is not there")
		}
	}
	c.conn, c.stream = conn, false
	go c.read(conn)
	if c.next == 0 {
		go c.renew()
	}
	return nil
}

// read takes the service's packets: answers to their askers, events to the module.
func (c *Client) read(conn *net.UnixConn) {
	buf := make([]byte, 64<<10)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			c.mu.Lock()
			mine := c.conn == conn
			c.mu.Unlock()
			if mine {
				c.lost("the audio service went away")
			}
			return
		}
		var m map[string]any
		if json.Unmarshal(buf[:n], &m) != nil {
			c.o.Log("audio: a packet that is no JSON object")
			continue
		}
		if id, ok := m["id"].(float64); ok {
			c.mu.Lock()
			ch := c.waiting[int(id)]
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		if m["event"] == "FocusStateChanged" {
			c.focusChanged(m)
		}
	}
}

// focusChanged: the service's word on its lease, as the module's event.
func (c *Client) focusChanged(m map[string]any) {
	l, _ := m["lease"].(float64)
	state, _ := m["state"].(string)
	notice, _ := m["notice"].(string)
	reason, _ := m["reason"].(string)
	resume, _ := m["resume"].(bool)
	c.mu.Lock()
	if c.lease == 0 || int64(l) != c.lease {
		if c.lease == 0 && state == "Active" && notice == "Granted" { // granted before its answer was read
			c.lease = int64(l)
		} else {
			c.mu.Unlock()
			return
		}
	}
	var ev map[string]any
	switch {
	case state == "Active" && notice == "Granted":
		c.state, ev = "granted", map[string]any{"event": "granted"}
	case state == "Delayed":
		c.state, ev = "delayed", map[string]any{"event": "delayed"}
	case state == "Denied":
		c.lease, c.state, ev = 0, "", map[string]any{"event": "denied"}
	case state == "Active" && notice == "LossTransientCanDuck":
		ev = map[string]any{"event": "ducked", "on": true}
	case state == "Suspended":
		c.paused, c.state, ev = true, "paused", map[string]any{"event": "paused"}
	case state == "Active" && notice == "Restored" && c.paused:
		c.paused, c.state, ev = false, "granted", map[string]any{"event": "resumed", "resume": resume}
	case state == "Active" && notice == "Restored":
		ev = map[string]any{"event": "ducked", "on": false}
	case state == "Revoked":
		c.lease, c.state, c.paused = 0, "", false
		if reason == "Expired" {
			ev = map[string]any{"event": "revoked", "why": "Its turn to play ran out."}
		} else {
			ev = map[string]any{"event": "lost", "why": "Another source is playing."}
		}
	default: // Pending (also after a pause, before its Restored): nothing for the module
	}
	c.mu.Unlock()
	if ev != nil {
		c.tell(ev)
	}
}

// lost: the connection is gone; a held lease is gone with it, and the module is told.
func (c *Client) lost(why string) {
	c.mu.Lock()
	if c.conn != nil {
		c.conn.Close()
	}
	c.conn, c.stream = nil, false
	for id, ch := range c.waiting {
		close(ch)
		delete(c.waiting, id)
	}
	held := c.lease != 0
	c.lease, c.state, c.paused = 0, "", false
	closed := c.closed
	c.mu.Unlock()
	c.o.Log("audio: %s", why)
	if held && !closed {
		c.tell(map[string]any{"event": "lost", "why": "The car's audio went away."})
	}
}

func (c *Client) renew() {
	t := time.NewTicker(c.o.Renew)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
		}
		c.mu.Lock()
		l := c.lease
		c.mu.Unlock()
		if l == 0 {
			continue
		}
		if time.Since(c.o.Alive()) > c.o.Fresh {
			c.o.Log("audio: its module has not answered for %v: its lease is not renewed", time.Since(c.o.Alive()).Round(time.Second))
			continue
		}
		if _, err := c.ask(context.Background(), map[string]any{"op": "RenewFocus", "lease": l}); err != nil {
			c.o.Log("audio: renew: %v", err)
		}
	}
}

// Close releases what is held and closes the connection (the module closed: its sound ends at once).
func (c *Client) Close() {
	c.release(context.Background())
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.done)
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
}
