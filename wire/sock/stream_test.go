package sock

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/wire/noise"
)

// readLen24 reads one len24 frame of a plain stream.
func readLen24(t *testing.T, c net.Conn) []byte {
	t.Helper()
	var h [3]byte
	if _, err := io.ReadFull(c, h[:]); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, int(h[0])<<16|int(h[1])<<8|int(h[2]))
	if _, err := io.ReadFull(c, b); err != nil {
		t.Fatal(err)
	}
	return b
}

func len24(b []byte) []byte {
	return append([]byte{byte(len(b) >> 16), byte(len(b) >> 8), byte(len(b))}, b...)
}

// A plain stream (Config.Stream: a service's, a cable's) carries the websocket's Noise channel as it is: the same
// handshake, len24 frames, and every frame after it sealed both ways; no websocket framing on the wire.
func TestNoiseOnAPlainStream(t *testing.T) {
	cli, srv := net.Pipe()
	defer srv.Close()
	spec, err := ParseSpec([]byte("ws://service\n\nFrame: len24\nNoise: XX_25519_AESGCM_SHA256\nNoise-Key: n\n"))
	if err != nil {
		t.Fatal(err)
	}
	spec.URL = nil
	got, deliver := events()
	s, err := Dial(spec, Config{Static: newHeld(), Deliver: deliver,
		Stream: func(context.Context) (net.Conn, error) { return cli, nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Wait()
	defer s.Close()

	e := [32]byte(next(t, got, Open))
	chair := newHeld() // the responder: the far end's fixed key
	r, _ := noise.New(noise.Name, nil, false, chair)
	r.ReadEphemeral(&e)
	var st [48]byte
	pl := make([]byte, 64)
	n, _ := r.WriteHello([]byte("chair"), &st, pl)
	re := r.Ephemeral()
	out := make([]byte, 200)
	k, err := s.Hello(append(append(re[:], st[:]...), pl[:n]...), out)
	if err != nil {
		t.Fatal(err)
	}
	if [32]byte(out[:32]) != chair.pub || string(out[32:k]) != "chair" {
		t.Fatalf("the far end's static key and payload: %x %q", out[:32], out[32:k])
	}
	n, _ = s.Finish(nil, out)
	if err := s.Send(out[:n]); err != nil { // the handshake's last message, as it is
		t.Fatal(err)
	}
	fin := readLen24(t, srv) // its static key sealed (48), its payload sealed
	if _, err := r.ReadFinish(fin[:48], fin[48:], pl); err != nil {
		t.Fatal(err)
	}
	send, recv, _ := r.Split()

	if err := s.Send([]byte("X 1")); err != nil {
		t.Fatal(err)
	}
	plain, err := recv.Open(nil, readLen24(t, srv))
	if err != nil || string(plain) != "X 1" {
		t.Fatalf("the far end read %q (%v)", plain, err)
	}
	go srv.Write(len24(send.Seal(nil, []byte("S 7 + drives(person)"))))
	if b := next(t, got, Frame); string(b) != "S 7 + drives(person)" {
		t.Fatalf("delivered %q", b)
	}
	srv.Close()
	next(t, got, Closed)
}

// A plain stream's frames are len24 bytes: no websocket messages, no text, no codec.
func TestAPlainStreamIsLen24Raw(t *testing.T) {
	stream := func(context.Context) (net.Conn, error) { return nil, io.EOF }
	for _, raw := range []string{"ws://s\n\nFrame: message\n", "ws://s\n\nText: yes\n", "ws://s\n\nFrame: len24\nCodec: xml\n"} {
		spec, err := ParseSpec([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(spec, Config{Deliver: func(*Sock, Kind, []byte) {}, Stream: stream}); err == nil {
			t.Fatalf("%q: a plain stream took it", raw)
		}
	}
}

// Max-Frame: a frame past it ends the socket before it is read (its bytes never taken), and a send past it is refused.
func TestMaxFrameEndsTheSessionUnread(t *testing.T) {
	cli, srv := net.Pipe()
	defer srv.Close()
	spec, err := ParseSpec([]byte("ws://service\n\nFrame: len24\nMax-Frame: 100\n"))
	if err != nil {
		t.Fatal(err)
	}
	got, deliver := events()
	s, err := Dial(spec, Config{Deliver: deliver, Stream: func(context.Context) (net.Conn, error) { return cli, nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Wait()
	next(t, got, Open)
	if err := s.Send(make([]byte, 101)); err == nil {
		t.Fatal("a send past Max-Frame was taken")
	}
	go srv.Write(len24(make([]byte, 100)))
	if b := next(t, got, Frame); len(b) != 100 {
		t.Fatalf("a frame at the bound: %d bytes", len(b))
	}
	go srv.Write([]byte{0, 0, 101}) // only its length: the socket must not wait for its bytes
	if why := next(t, got, Closed); !strings.Contains(string(why), "past its 100") {
		t.Fatalf("closed: %q", why)
	}
	for _, bad := range []string{"Frame: message\nMax-Frame: 100\n", "Frame: len24\nMax-Frame: 10\n"} {
		if _, err := ParseSpec([]byte("ws://s\n\n" + bad)); err == nil {
			t.Fatalf("%q taken", bad)
		}
	}
}
