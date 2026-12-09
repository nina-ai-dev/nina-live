package sock

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
	"github.com/nina-ai-dev/nina-live/wire/node"
	"github.com/nina-ai-dev/nina-live/wire/noise"
)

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

var intro = []byte{'W', 'A', 6, 3}

type event struct {
	k Kind
	b []byte
}

// events collects a socket's events (copied: a payload is valid during its call only).
func events() (chan event, func(*Sock, Kind, []byte)) {
	ch := make(chan event, 32)
	return ch, func(_ *Sock, k Kind, b []byte) { ch <- event{k, append([]byte{}, b...)} }
}

func next(t *testing.T, ch chan event, want Kind) []byte {
	t.Helper()
	select {
	case e := <-ch:
		if e.k != want {
			t.Fatalf("event %d %q, wanted %d", e.k, e.b, want)
		}
		return e.b
	case <-time.After(10 * time.Second):
		t.Fatalf("no event %d", want)
	}
	return nil
}

func gcm(key []byte) cipher.AEAD {
	b, _ := aes.NewCipher(key)
	a, _ := cipher.NewGCM(b)
	return a
}

// iv is whatsmeow's transport nonce (its noisesocket.go).
func iv(n uint32) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint32(b[8:], n)
	return b
}

// A server built of whatsmeow's own parts: its NoiseHandshake as the responder, its binary codec for nodes; our socket
// as the client, driven as a module drives it. The first node after the handshake (a login's first event) reaches us
// before we send anything; nodes go both ways; a compressed node is read; a node larger than a module takes is refused
// with its size and one past the wire's limit is skipped unread, the socket staying open both times; the server's
// close is an event.
func TestASocketAgainstWhatsmeowsServerSide(t *testing.T) {
	srvStatic, _ := ecdh.X25519().GenerateKey(rand.Reader)
	client := newHeld()
	big := bytes.Repeat([]byte{0xab}, 300<<10)
	fromClient := make(chan *waBinary.Node, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Origin") != "https://example.test" {
			t.Errorf("its header: %q", req.Header.Get("Origin"))
		}
		c, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer c.Close()
		first := true
		read := func() []byte {
			_, b, err := c.ReadMessage()
			if err != nil {
				t.Errorf("server: %v", err)
				return nil
			}
			if first {
				if !bytes.HasPrefix(b, intro) {
					t.Errorf("no intro before the first frame")
				}
				b, first = b[len(intro):], false
			}
			if n := int(b[0])<<16 | int(b[1])<<8 | int(b[2]); n != len(b)-3 {
				t.Errorf("len24 %d for %d", n, len(b)-3)
			}
			return b[3:]
		}
		send := func(b []byte) {
			c.WriteMessage(websocket.BinaryMessage, append([]byte{byte(len(b) >> 16), byte(len(b) >> 8), byte(len(b))}, b...))
		}
		var hm waWa6.HandshakeMessage
		proto.Unmarshal(read(), &hm)
		ce := [32]byte(hm.GetClientHello().GetEphemeral())
		eph, _ := ecdh.X25519().GenerateKey(rand.Reader)
		se := [32]byte(eph.PublicKey().Bytes())
		nh := socket.NewNoiseHandshake()
		nh.Start(socket.NoiseStartPattern, intro)
		nh.Authenticate(ce[:])
		nh.Authenticate(se[:])
		nh.MixSharedSecretIntoKey([32]byte(eph.Bytes()), ce)
		st := nh.Encrypt(srvStatic.PublicKey().Bytes())
		nh.MixSharedSecretIntoKey([32]byte(srvStatic.Bytes()), ce)
		pl := nh.Encrypt([]byte("a certificate chain"))
		b, _ := proto.Marshal(&waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{Ephemeral: se[:], Static: st, Payload: pl}})
		send(b)
		proto.Unmarshal(read(), &hm)
		cs, err := nh.Decrypt(hm.GetClientFinish().GetStatic())
		if err != nil || !bytes.Equal(cs, client.pub[:]) {
			t.Errorf("server: the client's static key: %v", err)
			return
		}
		nh.MixSharedSecretIntoKey([32]byte(eph.Bytes()), [32]byte(cs))
		if p, err := nh.Decrypt(hm.GetClientFinish().GetPayload()); err != nil || string(p) != "its client payload" {
			t.Errorf("server: the client's payload: %v", err)
			return
		}
		ck := reflect.ValueOf(nh).Elem().FieldByName("salt").Bytes()
		keys, _ := hkdf.Key(sha256.New, nil, ck, "", 64)
		rd, wr := gcm(keys[:32]), gcm(keys[32:])
		var rn, wn uint32
		sendNode := func(n waBinary.Node, compress bool) {
			b, err := waBinary.Marshal(n)
			if err != nil {
				t.Errorf("marshal: %v", err)
			}
			if compress {
				var z bytes.Buffer
				z.WriteByte(2)
				zw := zlib.NewWriter(&z)
				zw.Write(b[1:])
				zw.Close()
				b = z.Bytes()
			}
			send(wr.Seal(nil, iv(wn), b, nil))
			wn++
		}
		readNode := func() *waBinary.Node {
			b, err := rd.Open(nil, iv(rn), read(), nil)
			rn++
			if err != nil {
				t.Errorf("server open: %v", err)
				return nil
			}
			n, err := waBinary.Unmarshal(b[1:])
			if err != nil {
				t.Errorf("server unmarshal: %v", err)
			}
			return n
		}
		// a login's first event, at once
		sendNode(waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"from": types.ServerJID, "type": "set", "id": "1"},
			Content: []waBinary.Node{{Tag: "pair-device", Content: []waBinary.Node{{Tag: "ref", Content: []byte("ref-1")}}}}}, false)
		fromClient <- readNode()
		sendNode(waBinary.Node{Tag: "success", Attrs: waBinary.Attrs{"t": "1765000000"}}, true)
		sendNode(waBinary.Node{Tag: "message", Content: big}, false) // its JSON past 256 KB
		huge := make([]byte, MaxFrame+10)                            // past the wire's limit
		send(wr.Seal(nil, iv(wn), huge, nil))
		wn++
		sendNode(waBinary.Node{Tag: "ib", Content: []waBinary.Node{{Tag: "offline", Attrs: waBinary.Attrs{"count": "0"}}}}, false)
		fromClient <- readNode()
		c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4000, "bye"), time.Now().Add(time.Second))
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()

	spec, err := ParseSpec([]byte("ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/chat\nOrigin: https://example.test\n\n" +
		"Frame: len24\nIntro: 57410603\nNoise: XX_25519_AESGCM_SHA256\nNoise-Key: noise\nPrologue: 57410603\nCodec: wa-binary\n"))
	if err != nil {
		t.Fatal(err)
	}
	ch, deliver := events()
	s, err := Dial(spec, Config{Static: client, Deliver: deliver})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Wait()
	defer s.Close()
	e := next(t, ch, Open)
	b, _ := proto.Marshal(&waWa6.HandshakeMessage{ClientHello: &waWa6.HandshakeMessage_ClientHello{Ephemeral: e}})
	if err := s.Send(b); err != nil {
		t.Fatal(err)
	}
	var hm waWa6.HandshakeMessage
	proto.Unmarshal(next(t, ch, Frame), &hm)
	sh := hm.GetServerHello()
	hello := append(append(append([]byte{}, sh.GetEphemeral()...), sh.GetStatic()...), sh.GetPayload()...)
	out := make([]byte, 200)
	n, err := s.Hello(hello, out)
	if err != nil || !bytes.Equal(out[:32], srvStatic.PublicKey().Bytes()) || string(out[32:n]) != "a certificate chain" {
		t.Fatalf("hello: %v %q", err, out[32:n])
	}
	n, err = s.Finish([]byte("its client payload"), out)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = proto.Marshal(&waWa6.HandshakeMessage{ClientFinish: &waWa6.HandshakeMessage_ClientFinish{Static: out[:48], Payload: out[48:n]}})
	if err := s.Send(b); err != nil {
		t.Fatal(err)
	}
	first := next(t, ch, Frame)
	var nd node.Node
	if err := json.Unmarshal(first, &nd); err != nil || nd.Tag != "iq" || nd.Attr("from") != "@s.whatsapp.net" ||
		len(nd.Children()) != 1 || nd.Children()[0].Tag != "pair-device" {
		t.Fatalf("the first event: %v %s", err, first)
	}
	if err := s.Send([]byte(`{"tag":"iq","attrs":{"to":"@s.whatsapp.net","type":"result","id":"1"}}`)); err != nil {
		t.Fatal(err)
	}
	if got := <-fromClient; got == nil || got.Tag != "iq" || got.AttrGetter().JID("to") != types.ServerJID || got.AttrGetter().String("id") != "1" {
		t.Fatalf("whatsmeow read: %v", got)
	}
	if b := next(t, ch, Frame); !bytes.Contains(b, []byte(`"tag":"success"`)) {
		t.Errorf("the compressed node: %s", b)
	}
	if b := string(next(t, ch, Refused)); !strings.HasPrefix(b, "needs ") {
		t.Errorf("a node past 256 KB: %q", b)
	}
	if b := string(next(t, ch, Refused)); b != fmt.Sprintf("needs %d bytes", MaxFrame+10+noise.Overhead) {
		t.Errorf("a frame past the wire's limit: %q", b)
	}
	if b := next(t, ch, Frame); !bytes.Contains(b, []byte(`"offline"`)) {
		t.Errorf("after them: %s", b)
	}
	s.Send([]byte(`{"tag":"presence","attrs":{"type":"available"}}`))
	if got := <-fromClient; got == nil || got.Tag != "presence" {
		t.Fatalf("whatsmeow read: %v", got)
	}
	if b := string(next(t, ch, Closed)); !strings.Contains(b, "4000") || !strings.Contains(b, "bye") {
		t.Errorf("closed: %q", b)
	}
	if err := s.Send([]byte(`{"tag":"x"}`)); err == nil {
		t.Error("CONTROL: a send on a closed socket")
	}
}

// pipeServer is a websocket server on a pipe: it upgrades, then its test writes server frames (unmasked).
func pipeServer(t *testing.T) (Dialer, chan net.Conn) {
	conns := make(chan net.Conn, 1)
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, srv := net.Pipe()
		go func() {
			br := bufio.NewReader(srv)
			req, err := http.ReadRequest(br)
			if err != nil {
				t.Errorf("pipe server: %v", err)
				return
			}
			sum := sha1.Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + wsGUID))
			fmt.Fprintf(srv, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
				base64.StdEncoding.EncodeToString(sum[:]))
			go func() { // the client's frames: read and dropped
				buf := make([]byte, 4096)
				for {
					if _, err := br.Read(buf); err != nil {
						return
					}
				}
			}()
			conns <- srv
		}()
		return c, nil
	}, conns
}

// wsFrame is a server's binary message (unmasked) of p.
func wsFrame(p []byte) []byte {
	h := []byte{0x82}
	switch n := len(p); {
	case n < 126:
		h = append(h, byte(n))
	case n < 1<<16:
		h = append(h, 126, byte(n>>8), byte(n))
	default:
		h = append(h, 127, 0, 0, 0, 0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	return append(h, p...)
}

// Once warm, a frame read, opened (Noise), inflated or not and decoded to JSON allocates nothing.
func TestADeliveredFrameAllocatesNothing(t *testing.T) {
	dial, conns := pipeServer(t)
	spec, _ := ParseSpec([]byte("ws://pipe/\n\nFrame: len24\nIntro: 57410603\nNoise: XX_25519_AESGCM_SHA256\nNoise-Key: n\nPrologue: 57410603\nCodec: wa-binary\n"))
	got := make(chan event, 4)
	frames := make(chan struct{}, 1)
	ready := false
	s, err := Dial(spec, Config{Static: newHeld(), Dial: dial, Deliver: func(_ *Sock, k Kind, b []byte) {
		if ready && k == Frame {
			frames <- struct{}{}
			return
		}
		got <- event{k, append([]byte{}, b...)}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Wait()
	defer s.Close()
	srv := <-conns
	e := [32]byte(next(t, got, Open))
	r, _ := noise.New(noise.Name, intro, false, newHeld())
	r.ReadEphemeral(&e)
	var st [48]byte
	pl := make([]byte, 64)
	n, _ := r.WriteHello([]byte("cert"), &st, pl)
	re := r.Ephemeral()
	out := make([]byte, 200)
	if _, err := s.Hello(append(append(re[:], st[:]...), pl[:n]...), out); err != nil {
		t.Fatal(err)
	}
	n, _ = s.Finish(nil, out)
	if _, err := r.ReadFinish(out[:48], out[48:n], pl); err != nil {
		t.Fatal(err)
	}
	ss, _, _ := r.Split()
	plain, _ := node.EncodeBinary(node.Node{Tag: "message", Attrs: []node.Attr{{Key: "from", Value: "123@s.whatsapp.net"}, {Key: "id", Value: "ABCDEF"}},
		Content: []node.Node{{Tag: "enc", Attrs: []node.Attr{{Key: "type", Value: "msg"}}, Content: bytes.Repeat([]byte{7}, 400)}}})
	var z bytes.Buffer
	z.WriteByte(2)
	zw := zlib.NewWriter(&z)
	zw.Write(plain[1:])
	zw.Close()
	const runs = 100
	msgs := make([][]byte, 0, 2*runs+4)
	for i := 0; i < cap(msgs); i++ {
		p := plain
		if i%2 == 1 {
			p = z.Bytes()
		}
		c := ss.Seal(nil, p)
		msgs = append(msgs, wsFrame(append([]byte{byte(len(c) >> 16), byte(len(c) >> 8), byte(len(c))}, c...)))
	}
	ready = true
	i := 0
	deliver := func() {
		srv.Write(msgs[i])
		i++
		<-frames
	}
	deliver()
	deliver()
	if a := testing.AllocsPerRun(runs, deliver); a != 0 {
		t.Errorf("%v allocations a delivered frame", a)
	}
	// and a send: encoded, sealed, queued (its writer's framing and writing too, mostly)
	doc := []byte(`{"tag":"iq","attrs":{"to":"@s.whatsapp.net","type":"get","id":"42","xmlns":"w:p"},"content":[{"tag":"ping"}]}`)
	send := func() {
		if err := s.Send(doc); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	send()
	if a := testing.AllocsPerRun(runs, send); a != 0 {
		t.Errorf("%v allocations a send", a)
	}
}

// Specs: what is refused.
// A server that takes text frames only (Home Assistant's websocket API: a binary frame, and it closes, 1000, without a
// word): Text: yes sends each message as a text frame; without it, a binary one, and the server closes.
func TestATextSocketAgainstAServerOfTextFrames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer c.Close()
		c.WriteMessage(websocket.TextMessage, []byte(`{"type":"auth_required"}`))
		kind, b, err := c.ReadMessage()
		if err != nil {
			return
		}
		if kind != websocket.TextMessage { // as Home Assistant: no answer, a normal close
			c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1000, ""), time.Now().Add(time.Second))
			time.Sleep(100 * time.Millisecond)
			return
		}
		c.WriteMessage(websocket.TextMessage, append([]byte("ok "), b...))
		time.Sleep(100 * time.Millisecond)
	}))
	defer srv.Close()
	for _, text := range []bool{true, false} {
		opt := ""
		if text {
			opt = "Text: yes\n"
		}
		spec, err := ParseSpec([]byte("ws" + strings.TrimPrefix(srv.URL, "http") + "/api/websocket\n\n" + opt))
		if err != nil || spec.Text != text {
			t.Fatalf("%v %+v", err, spec)
		}
		ch, deliver := events()
		s, err := Dial(spec, Config{Deliver: deliver})
		if err != nil {
			t.Fatal(err)
		}
		next(t, ch, Open)
		if got := string(next(t, ch, Frame)); got != `{"type":"auth_required"}` {
			t.Fatalf("greeting %q", got)
		}
		if err := s.Send([]byte(`{"type":"auth","access_token":"t"}`)); err != nil {
			t.Fatal(err)
		}
		if text {
			if got := string(next(t, ch, Frame)); got != `ok {"type":"auth","access_token":"t"}` {
				t.Errorf("text: %q", got)
			}
			if err := s.Send([]byte{0xff, 0xfe}); err == nil {
				t.Errorf("text: a message not UTF-8 sent")
			}
		} else {
			next(t, ch, Closed)
		}
		s.Close()
		s.Wait()
	}
}

func TestASpecsRefusals(t *testing.T) {
	for _, bad := range []string{
		"http://x/\n",
		"wss://x/\nHost: y\n",
		"wss://x/\n\nNoise: XX_25519_AESGCM_SHA256\n",
		"wss://x/\n\nCodec: json\n",
		"wss://x/\n\nIntro: zz\n",
		"wss://x/\n\nSpeed: 3\n",
		"wss://x/\n\nText: maybe\n",
		"wss://x/\n\nText: yes\nCodec: wa-binary\n",
		"wss://x/\n\nText: yes\nFrame: len24\n",
	} {
		if _, err := ParseSpec([]byte(bad)); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	s, err := ParseSpec([]byte("wss://web.example/ws\nOrigin: https://web.example\n\nFrame: len24\nIntro: 57410603\nCodec: wa-binary\n"))
	if err != nil || !s.Len24 || !bytes.Equal(s.Intro, intro) || s.Codec != WABinary || s.Header[0] != [2]string{"Origin", "https://web.example"} {
		t.Errorf("%v %+v", err, s)
	}
}
