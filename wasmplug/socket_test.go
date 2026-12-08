package wasmplug

import (
	"bufio"
	"bytes"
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
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
	"github.com/nina-ai-dev/nina-live/wire/node"
	"github.com/nina-ai-dev/nina-live/wire/noise"
)

var waIntro = []byte{'W', 'A', 6, 3}

const waSpec = "\nOrigin: https://example.test\n\nFrame: len24\nIntro: 57410603\nNoise: XX_25519_AESGCM_SHA256\n" +
	"Noise-Key: noise\nPrologue: 57410603\nCodec: wa-binary\n"

func loadedWith(t *testing.T, c Config) *Plugin {
	t.Helper()
	c.Name, c.Tick = "guest", -1
	if c.Data == "" {
		c.Data = t.TempDir()
	}
	p, err := Load(context.Background(), guestOnce(t), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	return p
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// waitFor polls its events until they contain want.
func waitFor(t *testing.T, p *Plugin, want string) string {
	t.Helper()
	var got string
	for i := 0; i < 200; i++ {
		got = tool(t, p, "events", `{}`)
		if strings.Contains(got, want) {
			return got
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("no %q in its events:\n%s", want, got)
	return ""
}

// A module links by code the way the maintainer's lesson says (2026-12-08): it opens the socket, completes the Noise
// handshake with noise_hello and noise_finish (its protobuf wrapping its own), WAITS for the server's first node (a
// login's pair-device), and only then asks for a pairing code. The server is built of whatsmeow's own parts (its
// NoiseHandshake as the responder, its binary codec) and checks that the first node it reads is that request. Then a
// node larger than the module's in-buffer is refused with its size (the socket stays open), the next is delivered,
// and the server's close reaches the module.
func TestAModuleLinksByCodeOverItsSocket(t *testing.T) {
	srvStatic, _ := ecdh.X25519().GenerateKey(rand.Reader)
	firstFromClient := make(chan *waBinary.Node, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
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
				b, first = bytes.TrimPrefix(b, waIntro), false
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
		nh.Start(socket.NoiseStartPattern, waIntro)
		nh.Authenticate(ce[:])
		nh.Authenticate(se[:])
		nh.MixSharedSecretIntoKey([32]byte(eph.Bytes()), ce)
		st := nh.Encrypt(srvStatic.PublicKey().Bytes())
		nh.MixSharedSecretIntoKey([32]byte(srvStatic.Bytes()), ce)
		pl := nh.Encrypt([]byte("its certificate"))
		b, _ := proto.Marshal(&waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{Ephemeral: se[:], Static: st, Payload: pl}})
		send(b)
		proto.Unmarshal(read(), &hm)
		cs, err := nh.Decrypt(hm.GetClientFinish().GetStatic())
		if err != nil {
			t.Errorf("server: its static key: %v", err)
			return
		}
		nh.MixSharedSecretIntoKey([32]byte(eph.Bytes()), [32]byte(cs))
		if p, err := nh.Decrypt(hm.GetClientFinish().GetPayload()); err != nil || string(p) != "its client payload" {
			t.Errorf("server: its payload: %v %q", err, p)
			return
		}
		keys, _ := hkdf.Key(sha256.New, nil, reflect.ValueOf(nh).Elem().FieldByName("salt").Bytes(), "", 64)
		rd, wr := gcmOf(keys[:32]), gcmOf(keys[32:])
		var rn, wn uint32
		sendNode := func(n waBinary.Node) {
			b, _ := waBinary.Marshal(n)
			send(wr.Seal(nil, ivOf(wn), b, nil))
			wn++
		}
		time.Sleep(100 * time.Millisecond) // had it asked before this, the request would be first
		sendNode(waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"from": types.ServerJID, "type": "set", "id": "1"},
			Content: []waBinary.Node{{Tag: "pair-device", Content: []waBinary.Node{{Tag: "ref", Content: []byte("ref-1")}}}}})
		pb, err := rd.Open(nil, ivOf(rn), read(), nil)
		rn++
		if err != nil {
			t.Errorf("server open: %v", err)
			return
		}
		n, _ := waBinary.Unmarshal(pb[1:])
		firstFromClient <- n
		sendNode(waBinary.Node{Tag: "message", Content: bytes.Repeat([]byte{1}, 100<<10)}) // past its 64 KB in-buffer
		sendNode(waBinary.Node{Tag: "success"})
		c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4000, "bye"), time.Now().Add(time.Second))
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()

	p := loadedWith(t, Config{})
	tool(t, p, "keys", `{}`) // its held key "noise"
	spec := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/chat" + waSpec
	if id := tool(t, p, "connect", `{"spec":`+jsonString(spec)+`}`); id != "1" {
		t.Fatalf("connect: %s", id)
	}
	select {
	case n := <-firstFromClient:
		if n == nil || n.Tag != "iq" || len(n.GetChildren()) != 1 || n.GetChildren()[0].Tag != "link_code_companion_reg" {
			t.Fatalf("the first node the server read: %v", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no request; its events:\n%s", tool(t, p, "events", `{}`))
	}
	got := waitFor(t, p, "closed ")
	lines := strings.Split(strings.TrimSpace(got), "\n")
	want := []string{"open ", "hello its certificate", `frame {"tag":"iq"`, "sent ", "refused needs ", `frame {"tag":"success"}`, "closed "}
	if len(lines) != len(want) {
		t.Fatalf("its events:\n%s", got)
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], w) {
			t.Errorf("event %d: %q, wanted %q…", i, lines[i], w)
		}
	}
	if !strings.Contains(lines[2], `"pair-device"`) || !strings.Contains(lines[6], "4000") {
		t.Errorf("its events:\n%s", got)
	}
}

func gcmOf(key []byte) cipher.AEAD {
	b, _ := aes.NewCipher(key)
	a, _ := cipher.NewGCM(b)
	return a
}

func ivOf(n uint32) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint32(b[8:], n)
	return b
}

// pipeDial is a websocket server on a pipe for its socket: it upgrades, then the test writes server frames.
func pipeDial(t *testing.T) (func(context.Context, string, string) (net.Conn, error), chan net.Conn) {
	conns := make(chan net.Conn, 1)
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, srv := net.Pipe()
		go func() {
			br := bufio.NewReader(srv)
			req, err := http.ReadRequest(br)
			if err != nil {
				return
			}
			sum := sha1.Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
			fmt.Fprintf(srv, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
				base64.StdEncoding.EncodeToString(sum[:]))
			conns <- &clientSide{srv, br}
		}()
		return c, nil
	}, conns
}

// clientSide is the server's end: what the client sends, read as websocket messages (unmasked).
type clientSide struct {
	net.Conn
	br *bufio.Reader
}

func (c *clientSide) message() []byte {
	var h [14]byte
	c.br.Read(h[:2])
	n := int(h[1] & 0x7f)
	switch n {
	case 126:
		c.br.Read(h[2:4])
		n = int(h[2])<<8 | int(h[3])
	case 127:
		c.br.Read(h[2:10])
		n = int(binary.BigEndian.Uint64(h[2:10]))
	}
	var mask [4]byte
	c.br.Read(mask[:])
	b := make([]byte, n)
	for i := 0; i < n; {
		k, _ := c.br.Read(b[i:])
		i += k
	}
	for i := range b {
		b[i] ^= mask[i&3]
	}
	return b
}

func serverMessage(p []byte) []byte {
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

func len24(b []byte) []byte {
	return append([]byte{byte(len(b) >> 16), byte(len(b) >> 8), byte(len(b))}, b...)
}

type heldKey struct{ priv, pub [32]byte }

func (h *heldKey) Public(pub *[32]byte) error   { *pub = h.pub; return nil }
func (h *heldKey) DH(peer, out *[32]byte) error { return crypt.X25519(out, &h.priv, peer) }

// A frame delivered to the module (read, opened, decoded to JSON, pushed through nina_recv) allocates nothing on her
// side once warm.
func TestADeliveredFrameAllocatesNothingOnHerSide(t *testing.T) {
	dial, conns := pipeDial(t)
	p := loadedWith(t, Config{SockDial: dial})
	tool(t, p, "keys", `{}`)
	tool(t, p, "connect", `{"spec":`+jsonString("ws://pipe/"+waSpec)+`}`)
	srv := (<-conns).(*clientSide)
	hello := srv.message() // intro, len24, the client hello
	var hm waWa6.HandshakeMessage
	if err := proto.Unmarshal(hello[len(waIntro)+3:], &hm); err != nil {
		t.Fatal(err)
	}
	h := &heldKey{}
	rand.Read(h.priv[:])
	crypt.Clamp(&h.priv)
	crypt.Public(&h.pub, &h.priv)
	r, _ := noise.New(noise.Name, waIntro, false, h)
	e := [32]byte(hm.GetClientHello().GetEphemeral())
	r.ReadEphemeral(&e)
	var st [48]byte
	pl := make([]byte, 64)
	n, _ := r.WriteHello([]byte("cert"), &st, pl)
	re := r.Ephemeral()
	b, _ := proto.Marshal(&waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{Ephemeral: re[:], Static: st[:], Payload: pl[:n]}})
	srv.Write(serverMessage(len24(b)))
	proto.Unmarshal(srv.message()[3:], &hm)
	if _, err := r.ReadFinish(hm.GetClientFinish().GetStatic(), hm.GetClientFinish().GetPayload(), pl); err != nil {
		t.Fatal(err)
	}
	ss, _, _ := r.Split()
	go func() { // what it sends from now on: dropped
		for {
			if _, err := srv.br.Read(make([]byte, 4096)); err != nil {
				return
			}
		}
	}()
	tool(t, p, "count", `{}`)
	frame, _ := node.EncodeBinary(node.Node{Tag: "message", Attrs: []node.Attr{{Key: "from", Value: "4915100000000@s.whatsapp.net"}, {Key: "id", Value: "3EB0AB"}},
		Content: []node.Node{{Tag: "enc", Attrs: []node.Attr{{Key: "type", Value: "pkmsg"}, {Key: "v", Value: "2"}}, Content: bytes.Repeat([]byte{7}, 300)}}})
	const runs = 100
	msgs := make([][]byte, runs+3)
	for i := range msgs {
		msgs[i] = serverMessage(len24(ss.Seal(nil, frame)))
	}
	name, args, ctx := []byte("count"), []byte("{}"), context.Background()
	count := func() int { // allocates nothing (its tool call, the number read by hand)
		b, _ := p.Tool(ctx, name, args)
		c := 0
		for _, d := range b {
			c = c*10 + int(d-'0')
		}
		return c
	}
	i := 0
	deliver := func() {
		srv.Write(msgs[i])
		i++
		for count() < i { // the module has it (count's tool call allocates nothing either)
		}
	}
	deliver()
	deliver()
	if a := testing.AllocsPerRun(runs, deliver); a != 0 {
		t.Errorf("%v allocations a delivered frame (and a count)", a)
	}
}

// The codec and protobuf through her facilities: a node's JSON to its binary form (whatsmeow reads it) and back; a
// message's bytes (whatsmeow's generated type wrote them) as JSON and back to the same bytes, its schema from the
// module's data folder.
func TestTheCodecAndProtobufThroughHerFacilities(t *testing.T) {
	data := t.TempDir()
	p := loadedWith(t, Config{Data: data})
	got := tool(t, p, "node", `{"node":`+jsonString(`{"tag":"iq","attrs":{"to":"@s.whatsapp.net","id":"7","type":"get"},"content":[{"tag":"ping"}]}`)+`}`)
	hx, js, _ := strings.Cut(got, " ")
	bin, _ := hex.DecodeString(hx)
	n, err := waBinary.Unmarshal(bin[1:])
	if err != nil || n.Tag != "iq" || n.AttrGetter().JID("to") != types.ServerJID || n.GetChildren()[0].Tag != "ping" {
		t.Errorf("whatsmeow read %s: %v %v", hx, err, n)
	}
	if js != `{"tag":"iq","attrs":{"to":"@s.whatsapp.net","id":"7","type":"get"},"content":[{"tag":"ping"}]}` {
		t.Errorf("back: %s", js)
	}
	var set descriptorpb.FileDescriptorSet
	set.File = append(set.File, protodesc.ToFileDescriptorProto(waWa6.File_waWa6_WAWebProtobufsWa6_proto))
	fd, _ := proto.Marshal(&set)
	os.WriteFile(filepath.Join(data, "schema.fdset"), fd, 0o600)
	m := &waWa6.ClientPayload{Username: proto.Uint64(4915100000000), Passive: proto.Bool(false), Device: proto.Uint32(3),
		UserAgent: &waWa6.ClientPayload_UserAgent{Platform: waWa6.ClientPayload_UserAgent_WEB.Enum()}}
	wire, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	got = tool(t, p, "proto", `{"type":"WAWebProtobufsWa6.ClientPayload","hex":"`+hex.EncodeToString(wire)+`"}`)
	i, j := strings.Index(got, " "), strings.LastIndex(got, " ") // protojson varies its spacing on purpose
	if got[:i] != "1" || !strings.Contains(strings.ReplaceAll(got[i:j], " ", ""), `"username":"4915100000000"`) || got[j+1:] != hex.EncodeToString(wire) {
		t.Errorf("proto: %s", got)
	}
}

// The codec's calls through the boundary (node_encode, node_decode) allocate nothing on her side once warm.
func TestTheCodecsCallsAllocateNothing(t *testing.T) {
	p := loadedWith(t, Config{})
	name := []byte("node")
	args := []byte(`{"node":` + jsonString(`{"tag":"message","attrs":{"to":"4915100000000@s.whatsapp.net","id":"3EB0","type":"text"},"content":[{"tag":"enc","attrs":{"v":"2","type":"msg"},"content":{"b64":"AAECAwQFBgc="}}]}`) + `}`)
	ctx := context.Background()
	if _, err := p.Tool(ctx, name, args); err != nil {
		t.Fatal(err)
	}
	if a := testing.AllocsPerRun(50, func() { p.Tool(ctx, name, args) }); a != 0 {
		t.Errorf("%v allocations a call", a)
	}
}
