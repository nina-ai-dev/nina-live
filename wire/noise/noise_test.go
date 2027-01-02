package noise

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/socket"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
)

// a static key held in the test (Nina's are held by wire/keys)
type held struct{ priv, pub [32]byte }

func newHeld() *held {
	h := &held{}
	rand.Read(h.priv[:])
	crypt.Clamp(&h.priv)
	crypt.Public(&h.pub, &h.priv)
	return h
}
func (h *held) Public(pub *[32]byte) error   { *pub = h.pub; return nil }
func (h *held) DH(peer, out *[32]byte) error { return crypt.X25519(out, &h.priv, peer) }

var prologue = []byte{'W', 'A', 6, 3}

// Our initiator and our responder agree, and their transports open each other's messages; a tampered message does
// not authenticate; a step out of turn is refused.
func TestOurTwoSidesAgree(t *testing.T) {
	a, b := newHeld(), newHeld()
	i, _ := New(Name, prologue, true, a)
	r, _ := New(Name, prologue, false, b)
	e := i.Ephemeral()
	if err := r.ReadEphemeral(&e); err != nil {
		t.Fatal(err)
	}
	var st [48]byte
	out := make([]byte, 100)
	n, err := r.WriteHello([]byte("certificate"), &st, out)
	if err != nil {
		t.Fatal(err)
	}
	re := r.Ephemeral()
	got := make([]byte, 100)
	m, err := i.ReadHello(&re, st[:], out[:n], got)
	if err != nil || string(got[:m]) != "certificate" || i.Peer() != b.pub {
		t.Fatalf("hello: %v %q", err, got[:m])
	}
	if _, err := i.ReadHello(&re, st[:], out[:n], got); err != ErrState {
		t.Errorf("CONTROL: a second hello: %v", err)
	}
	n, err = i.WriteFinish([]byte("client payload"), &st, out)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte{}, out[:n]...)
	tampered[3] ^= 1
	r2 := *r
	if _, err := r2.ReadFinish(st[:], tampered, got); err != ErrOpen {
		t.Errorf("CONTROL: a tampered finish: %v", err)
	}
	m, err = r.ReadFinish(st[:], out[:n], got)
	if err != nil || string(got[:m]) != "client payload" || r.Peer() != a.pub {
		t.Fatalf("finish: %v %q", err, got[:m])
	}
	is, ir, _ := i.Split()
	rs, rr, _ := r.Split()
	for k := 0; k < 5; k++ {
		c := is.Seal(nil, []byte("to the server"))
		if p, err := rr.Open(nil, c); err != nil || string(p) != "to the server" {
			t.Fatalf("%d: %v", k, err)
		}
		c = rs.Seal(nil, []byte("to the client"))
		if p, err := ir.Open(nil, c); err != nil || string(p) != "to the client" {
			t.Fatalf("%d: %v", k, err)
		}
	}
	rs.Seal(nil, []byte("refused unread"))
	c := rs.Seal(nil, []byte("after"))
	ir.Skip() // the one refused unread: the next opens with its own nonce
	if p, err := ir.Open(nil, c); err != nil || string(p) != "after" {
		t.Errorf("after a skip: %v", err)
	}
}

// The specification's variant (rev. 34: message 1's empty payload hashed): two such sides agree; it and WhatsApp's do
// not (the hello does not open), so the two are really different and each end must say which it speaks.
func TestTheStandardVariant(t *testing.T) {
	try := func(iStd, rStd bool) error {
		a, b := newHeld(), newHeld()
		ni, nr := New, New
		if iStd {
			ni = NewStandard
		}
		if rStd {
			nr = NewStandard
		}
		i, _ := ni(Name, []byte("chair_link 1"), true, a)
		r, _ := nr(Name, []byte("chair_link 1"), false, b)
		e := i.Ephemeral()
		r.ReadEphemeral(&e)
		var st [48]byte
		out, got := make([]byte, 100), make([]byte, 100)
		n, _ := r.WriteHello([]byte("chair"), &st, out)
		re := r.Ephemeral()
		if _, err := i.ReadHello(&re, st[:], out[:n], got); err != nil {
			return err
		}
		n, _ = i.WriteFinish(nil, &st, out)
		_, err := r.ReadFinish(st[:], out[:n], got)
		return err
	}
	if err := try(true, true); err != nil {
		t.Fatalf("standard with standard: %v", err)
	}
	if try(true, false) == nil || try(false, true) == nil {
		t.Fatal("CONTROL: standard and WhatsApp's agreed: they would be the same")
	}
}

// whatsmeow's own client (its FrameSocket, NoiseHandshake and NoiseSocket, as its handshake.go drives them) against
// our responder over a websocket: the handshake completes, and frames go both ways through its transport and ours.
func TestWhatsmeowsClientAgainstOurResponder(t *testing.T) {
	server := newHeld()
	client := newHeld()
	got := make(chan []byte, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer c.Close()
		read := func(intro bool) []byte {
			_, b, err := c.ReadMessage()
			if err != nil {
				t.Errorf("server read: %v", err)
				return nil
			}
			if intro {
				if !bytes.HasPrefix(b, prologue) {
					t.Errorf("no intro: %x", b[:4])
				}
				b = b[4:]
			}
			if n := int(b[0])<<16 | int(b[1])<<8 | int(b[2]); n != len(b)-3 {
				t.Errorf("len24 %d for %d", n, len(b)-3)
			}
			return b[3:]
		}
		send := func(b []byte) {
			c.WriteMessage(websocket.BinaryMessage, append([]byte{byte(len(b) >> 16), byte(len(b) >> 8), byte(len(b))}, b...))
		}
		var hello waWa6.HandshakeMessage
		proto.Unmarshal(read(true), &hello)
		r, _ := New(Name, prologue, false, server)
		e := [32]byte(hello.GetClientHello().GetEphemeral())
		r.ReadEphemeral(&e)
		var st [48]byte
		out := make([]byte, 200)
		n, _ := r.WriteHello([]byte("a certificate"), &st, out)
		re := r.Ephemeral()
		b, _ := proto.Marshal(&waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{
			Ephemeral: re[:], Static: st[:], Payload: out[:n]}})
		send(b)
		var fin waWa6.HandshakeMessage
		proto.Unmarshal(read(false), &fin)
		m, err := r.ReadFinish(fin.GetClientFinish().GetStatic(), fin.GetClientFinish().GetPayload(), out)
		if err != nil || string(out[:m]) != "its client payload" || r.Peer() != client.pub {
			t.Errorf("finish: %v %q", err, out[:m])
			return
		}
		ss, sr, _ := r.Split()
		for k := 0; k < 3; k++ {
			p, err := sr.Open(nil, read(false))
			if err != nil {
				t.Errorf("server open %d: %v", k, err)
				return
			}
			send(ss.Seal(nil, append([]byte("echo: "), p...)))
		}
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()

	fs := socket.NewFrameSocket(waLog.Noop, srv.Client())
	fs.URL = "ws" + strings.TrimPrefix(srv.URL, "http")
	if err := fs.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer fs.Close(0)
	eph, _ := ecdh.X25519().GenerateKey(rand.Reader)
	ephPub := [32]byte(eph.PublicKey().Bytes())
	nh := socket.NewNoiseHandshake()
	nh.Start(socket.NoiseStartPattern, fs.Header)
	nh.Authenticate(ephPub[:])
	b, _ := proto.Marshal(&waWa6.HandshakeMessage{ClientHello: &waWa6.HandshakeMessage_ClientHello{Ephemeral: ephPub[:]}})
	fs.SendFrame(b)
	var resp waWa6.HandshakeMessage
	select {
	case f := <-fs.Frames:
		proto.Unmarshal(f, &resp)
	case <-time.After(5 * time.Second):
		t.Fatal("no server hello")
	}
	sh := resp.GetServerHello()
	se := [32]byte(sh.GetEphemeral())
	nh.Authenticate(se[:])
	ephPriv := [32]byte(eph.Bytes())
	nh.MixSharedSecretIntoKey(ephPriv, se)
	static, err := nh.Decrypt(sh.GetStatic())
	if err != nil || !bytes.Equal(static, server.pub[:]) {
		t.Fatalf("whatsmeow read our static key: %v", err)
	}
	nh.MixSharedSecretIntoKey(ephPriv, [32]byte(static))
	if cert, err := nh.Decrypt(sh.GetPayload()); err != nil || string(cert) != "a certificate" {
		t.Fatalf("whatsmeow read our payload: %v %q", err, cert)
	}
	encStatic := nh.Encrypt(client.pub[:])
	nh.MixSharedSecretIntoKey(client.priv, se)
	encPayload := nh.Encrypt([]byte("its client payload"))
	b, _ = proto.Marshal(&waWa6.HandshakeMessage{ClientFinish: &waWa6.HandshakeMessage_ClientFinish{Static: encStatic, Payload: encPayload}})
	fs.SendFrame(b)
	ns, err := nh.Finish(fs, func(_ context.Context, p []byte) { got <- append([]byte{}, p...) }, func(context.Context, *socket.NoiseSocket, bool) {})
	if err != nil {
		t.Fatal(err)
	}
	for k, msg := range []string{"one", "two", "three"} {
		ns.SendFrame(context.Background(), []byte(msg))
		select {
		case p := <-got:
			if string(p) != "echo: "+msg {
				t.Errorf("%d: %q", k, p)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%d: no echo", k)
		}
	}
}

// Our initiator against whatsmeow's NoiseHandshake playing the server (its steps, mirrored): it reads our static key
// and payload, we read its; the transport keys are its chaining key split as Noise says (HKDF, no input).
func TestOurInitiatorAgainstWhatsmeowsHandshake(t *testing.T) {
	client := newHeld()
	srvStatic, _ := ecdh.X25519().GenerateKey(rand.Reader)
	srvEph, _ := ecdh.X25519().GenerateKey(rand.Reader)
	i, _ := New(Name, prologue, true, client)
	nh := socket.NewNoiseHandshake()
	nh.Start(socket.NoiseStartPattern, prologue)
	e := i.Ephemeral()
	nh.Authenticate(e[:])
	se := [32]byte(srvEph.PublicKey().Bytes())
	nh.Authenticate(se[:])
	nh.MixSharedSecretIntoKey([32]byte(srvEph.Bytes()), e)
	st := nh.Encrypt(srvStatic.PublicKey().Bytes())
	nh.MixSharedSecretIntoKey([32]byte(srvStatic.Bytes()), e)
	pl := nh.Encrypt([]byte("the server's certificate"))
	out := make([]byte, 100)
	n, err := i.ReadHello(&se, st, pl, out)
	if err != nil || string(out[:n]) != "the server's certificate" || i.Peer() != [32]byte(srvStatic.PublicKey().Bytes()) {
		t.Fatalf("hello: %v %q", err, out[:n])
	}
	var fst [48]byte
	n, err = i.WriteFinish([]byte("our payload"), &fst, out)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := nh.Decrypt(fst[:])
	if err != nil || !bytes.Equal(cs, client.pub[:]) {
		t.Fatalf("whatsmeow read our static key: %v", err)
	}
	nh.MixSharedSecretIntoKey([32]byte(srvEph.Bytes()), [32]byte(cs))
	if p, err := nh.Decrypt(out[:n]); err != nil || string(p) != "our payload" {
		t.Fatalf("whatsmeow read our payload: %v", err)
	}
	ck := reflect.ValueOf(nh).Elem().FieldByName("salt").Bytes()
	keys, _ := hkdf.Key(sha256.New, nil, ck, "", 64)
	send, recv, _ := i.Split()
	var srvSend, srvRecv Cipher
	srvRecv.a, _ = aead(keys[:32]) // the initiator writes with the first
	srvSend.a, _ = aead(keys[32:])
	for k := 0; k < 3; k++ {
		if p, err := srvRecv.Open(nil, send.Seal(nil, []byte("up"))); err != nil || string(p) != "up" {
			t.Fatalf("up %d: %v", k, err)
		}
		if p, err := recv.Open(nil, srvSend.Seal(nil, []byte("down"))); err != nil || string(p) != "down" {
			t.Fatalf("down %d: %v", k, err)
		}
	}
}

// A transport message sealed and opened in place allocates nothing.
func TestItsTransportAllocatesNothing(t *testing.T) {
	a, _ := aead(make([]byte, 32))
	b, _ := aead(make([]byte, 32))
	s, r := &Cipher{a: a}, &Cipher{a: b}
	buf := make([]byte, 0, 1024)
	msg := bytes.Repeat([]byte("x"), 500)
	if n := testing.AllocsPerRun(100, func() {
		c := s.Seal(buf[:0], msg)
		if _, err := r.Open(c[:0], c); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Errorf("%v allocations a message", n)
	}
}
