package node

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	wa "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

// whatsmeow is the reference here (a test-only peer): stanzas built with its own types and written by its own
// encoder; what this package makes of them, read back by its own decoder, must be what it reads from its own bytes.

func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + 3)
	}
	return b
}

// stanzas: representative of what the server and a client send (shapes as whatsmeow builds them).
func stanzas() map[string]wa.Node {
	user := types.NewJID("491701234567", types.DefaultUserServer)
	group := types.NewJID("120363012345678901", types.GroupServer)
	kids := make([]wa.Node, 300)
	for i := range kids {
		kids[i] = wa.Node{Tag: "item", Attrs: wa.Attrs{"id": strconv.Itoa(i)}}
	}
	return map[string]wa.Node{
		"usync": {Tag: "iq", Attrs: wa.Attrs{"id": "3EB0A1B2", "to": types.ServerJID, "type": "get", "xmlns": "usync"},
			Content: []wa.Node{{Tag: "usync", Attrs: wa.Attrs{"sid": "1733650000-1", "mode": "query", "last": "true", "index": "0", "context": "message"},
				Content: []wa.Node{
					{Tag: "query", Content: []wa.Node{{Tag: "devices", Attrs: wa.Attrs{"version": "2"}}}},
					{Tag: "list", Content: []wa.Node{{Tag: "user", Attrs: wa.Attrs{"jid": user}}}},
				}}}},
		"message": {Tag: "message", Attrs: wa.Attrs{"id": "3EB0C0FFEE", "to": group, "type": "text", "phash": "2:47DEQpj8"},
			Content: []wa.Node{
				{Tag: "participants", Content: []wa.Node{
					{Tag: "to", Attrs: wa.Attrs{"jid": types.NewADJID("491701234567", 0, 3)}, Content: []wa.Node{
						{Tag: "enc", Attrs: wa.Attrs{"v": "2", "type": "pkmsg"}, Content: pattern(181)}}},
					{Tag: "to", Attrs: wa.Attrs{"jid": types.NewADJID("123456789012345", types.LIDDomain, 2)}, Content: []wa.Node{
						{Tag: "enc", Attrs: wa.Attrs{"v": "2", "type": "msg"}, Content: pattern(90)}}},
				}},
				{Tag: "enc", Attrs: wa.Attrs{"v": "2", "type": "skmsg"}, Content: pattern(300)},
				{Tag: "device-identity", Content: pattern(120)},
			}},
		"receipt": {Tag: "receipt", Attrs: wa.Attrs{"id": "ABCDEF0123", "from": types.NewADJID("123456789012345", types.LIDDomain, 2),
			"participant": user, "t": "1733650000", "type": "read"}},
		"notification": {Tag: "notification", Attrs: wa.Attrs{"from": types.NewJID("123456789012345", types.HiddenUserServer), "type": "devices", "id": "1234567"},
			Content: []wa.Node{
				{Tag: "fb", Attrs: wa.Attrs{"jid": types.JID{User: "100001234567890", Device: 7, Server: types.MessengerServer}}},
				{Tag: "interop", Attrs: wa.Attrs{"jid": types.JID{User: "5551234", Device: 2, Integrator: 7, Server: types.InteropServer}}},
				{Tag: "hosted", Attrs: wa.Attrs{"jid": types.JID{User: "777", Device: 4, Server: types.HostedServer}}},
				{Tag: "hostedlid", Attrs: wa.Attrs{"jid": types.JID{User: "778", Server: types.HostedLIDServer}}},
				{Tag: "bot", Attrs: wa.Attrs{"jid": types.NewJID("867051314767696", types.BotServer)}},
				{Tag: "broadcast", Attrs: wa.Attrs{"jid": types.StatusBroadcastJID}},
			}},
		"success": {Tag: "success", Attrs: wa.Attrs{"t": "1733650000", "props": "123", "abprops": "456", "location": "frc",
			"lid": types.NewJID("123456789012345", types.HiddenUserServer), "creation": "1700000000", "companion_enc_static": "AbC+/=="}},
		"pair-device": {Tag: "iq", Attrs: wa.Attrs{"from": types.ServerJID, "id": "1234", "type": "set", "xmlns": "md"},
			Content: []wa.Node{{Tag: "pair-device", Content: []wa.Node{
				{Tag: "ref", Content: []byte("2@Xy1abcdEFGH+/ijklMNOP==")},
				{Tag: "ref", Content: []byte("2@Qq9zzzzYYYY+/xxxxWWWW==")},
			}}}},
		"stream-error": {Tag: "stream:error", Attrs: wa.Attrs{"code": "515"}, Content: []wa.Node{{Tag: "conflict", Attrs: wa.Attrs{"type": "replaced"}}}},
		"list16":       {Tag: "list", Content: kids},
		"big":          {Tag: "media", Attrs: wa.Attrs{"type": "image"}, Content: pattern(1<<20 + 5)},
		"binary20":     {Tag: "media", Content: pattern(70000)},
		"packed": {Tag: "call", Attrs: wa.Attrs{"nibble": "123-45.6", "nibble-even": "1234", "hex": "0A1B2C3D", "hex-odd": "ABC", "empty": ""},
			Content: "12345"},
		"tokens":      {Tag: "read-self", Attrs: wa.Attrs{"reaction": "heartbeat", "deviceid": "retry"}, Content: "protocol"},
		"text":        {Tag: "body", Attrs: wa.Attrs{"odd": "a\"b\\c\n\x01é\xff\x00", "mail": "a@b@c", "at": "x@", "dots": "a.b.c@s.whatsapp.net"}, Content: "hello world"},
		"jid-content": {Tag: "participant", Content: user},
		"empty-list":  {Tag: "list", Attrs: wa.Attrs{"type": "x"}, Content: []wa.Node{}},
		"bare":        {Tag: "ping"},
	}
}

func marshal(t *testing.T, n wa.Node) []byte {
	t.Helper()
	b, err := wa.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func unmarshal(t *testing.T, frame []byte) *wa.Node {
	t.Helper()
	if frame[0] != 0 {
		t.Fatalf("flags %d", frame[0])
	}
	n, err := wa.Unmarshal(frame[1:])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func compress(frame []byte) []byte {
	var b bytes.Buffer
	b.WriteByte(2)
	z := zlib.NewWriter(&b)
	z.Write(frame[1:])
	z.Close()
	return b.Bytes()
}

// Every stanza goes through the three paths (the transcoder both ways; Node from and to the binary form; Node through
// its JSON) and whatsmeow reads back what it reads from its own bytes. The compressed frame gives the same JSON.
func TestTheCodecAgreesWithWhatsmeow(t *testing.T) {
	tr := NewTranscoder(4 << 20)
	out, back := make([]byte, 4<<20), make([]byte, 4<<20)
	for name, st := range stanzas() {
		frame := marshal(t, st)
		want := unmarshal(t, frame)
		n, err := tr.BinaryToJSON(frame, out)
		if err != nil {
			t.Errorf("%s: to JSON: %v", name, err)
			continue
		}
		doc := append([]byte(nil), out[:n]...)
		m, err := tr.JSONToBinary(doc, back)
		if err != nil {
			t.Errorf("%s: from JSON: %v\n%.300s", name, err, doc)
			continue
		}
		if got := unmarshal(t, back[:m]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: through JSON:\n got %.400v\nwant %.400v\njson %.400s", name, got, want, doc)
		}
		z := compress(frame)
		if k, err := tr.BinaryToJSON(z, out); err != nil || !bytes.Equal(out[:k], doc) {
			t.Errorf("%s: compressed: %v", name, err)
		}
		nd, err := DecodeBinary(frame)
		if err != nil {
			t.Errorf("%s: DecodeBinary: %v", name, err)
			continue
		}
		enc, err := EncodeBinary(nd)
		if err != nil {
			t.Errorf("%s: EncodeBinary: %v", name, err)
			continue
		}
		if got := unmarshal(t, enc); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: through Node: got %.300v", name, got)
		}
		j, err := nd.MarshalJSON()
		if err != nil || !bytes.Equal(j, doc) {
			t.Errorf("%s: Node's JSON differs from the transcoder's: %v\n%.300s\n%.300s", name, err, j, doc)
		}
		var again Node
		if err := again.UnmarshalJSON(j); err != nil || !reflect.DeepEqual(again, nd) {
			t.Errorf("%s: Node's JSON read back: %v", name, err)
		}
	}
}

// Examples of the JSON form, as a module sees it.
func TestTheJSONForm(t *testing.T) {
	tr := NewTranscoder(1 << 20)
	out := make([]byte, 1<<16)
	for _, c := range []struct {
		n    wa.Node
		want string
	}{
		{wa.Node{Tag: "iq", Attrs: wa.Attrs{"to": types.ServerJID}}, `{"tag":"iq","attrs":{"to":"@s.whatsapp.net"}}`},
		{wa.Node{Tag: "to", Attrs: wa.Attrs{"jid": types.NewADJID("4917", 0, 3)}}, `{"tag":"to","attrs":{"jid":"4917:3@s.whatsapp.net"}}`},
		{wa.Node{Tag: "to", Attrs: wa.Attrs{"jid": types.NewADJID("1234", types.LIDDomain, 2)}}, `{"tag":"to","attrs":{"jid":"1234:2@lid"}}`},
		{wa.Node{Tag: "i", Attrs: wa.Attrs{"jid": types.JID{User: "55", Device: 2, Integrator: 7, Server: types.InteropServer}}}, `{"tag":"i","attrs":{"jid":"55.7:2@interop"}}`},
		{wa.Node{Tag: "enc", Content: []byte{1, 2, 3}}, `{"tag":"enc","content":{"b64":"AQID"}}`},
		{wa.Node{Tag: "x", Content: []wa.Node{{Tag: "y"}}}, `{"tag":"x","content":[{"tag":"y"}]}`},
		{wa.Node{Tag: "x", Content: "12-3"}, `{"tag":"x","content":"12-3"}`},
	} {
		n, err := tr.BinaryToJSON(marshal(t, c.n), out)
		if err != nil || string(out[:n]) != c.want {
			t.Errorf("%v: %s %v, want %s", c.n, out[:n], err, c.want)
		}
	}
}

// The captured vectors (testdata/vectors.txt, made by whatsmeow's encoder) are written again with
// NODE_VECTORS=write; they pin the codec without whatsmeow (vectors_test.go).
func TestWriteVectors(t *testing.T) {
	if os.Getenv("NODE_VECTORS") != "write" {
		t.Skip("NODE_VECTORS=write writes testdata/vectors.txt")
	}
	tr := NewTranscoder(1 << 20)
	out := make([]byte, 1<<20)
	var b strings.Builder
	st := stanzas()
	for _, name := range []string{"usync", "message", "receipt", "notification", "success", "pair-device", "stream-error", "packed", "tokens", "text"} {
		frame := marshal(t, st[name])
		n, err := tr.BinaryToJSON(frame, out)
		if err != nil {
			t.Fatal(name, err)
		}
		fmt.Fprintf(&b, "%s %s %s\n", name, hex.EncodeToString(frame), out[:n])
	}
	if err := os.WriteFile("testdata/vectors.txt", []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Converting a frame either way allocates nothing once the transcoder's buffers have grown (a socket's frames, the
// contract's rule), compressed frames included.
func TestTranscodingAllocatesNothing(t *testing.T) {
	tr := NewTranscoder(1 << 20)
	out, back := make([]byte, 1<<18), make([]byte, 1<<18)
	st := stanzas()
	var frames [][]byte
	for _, name := range []string{"message", "notification", "usync", "text", "list16"} {
		f := marshal(t, st[name])
		frames = append(frames, f, compress(f))
	}
	run := func() {
		for _, f := range frames {
			n, err := tr.BinaryToJSON(f, out)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tr.JSONToBinary(out[:n], back); err != nil {
				t.Fatal(err)
			}
		}
	}
	run()
	if a := testing.AllocsPerRun(50, run); a != 0 {
		t.Errorf("%v allocations a run of %d frames", a, len(frames))
	}
}

// A buffer too small is refused with the size needed, both ways; nothing is cut.
func TestAShortBufferIsRefusedWithItsNeed(t *testing.T) {
	tr := NewTranscoder(1 << 20)
	frame := marshal(t, stanzas()["message"])
	big := make([]byte, 1<<16)
	n, err := tr.BinaryToJSON(frame, big)
	if err != nil {
		t.Fatal(err)
	}
	var se *ShortError
	if _, err := tr.BinaryToJSON(frame, make([]byte, n-1)); !errors.As(err, &se) || se.Need != n {
		t.Errorf("to JSON: %v", err)
	}
	doc := append([]byte(nil), big[:n]...)
	if _, err := tr.JSONToBinary(doc, make([]byte, len(frame)-1)); !errors.As(err, &se) || se.Need != len(frame) {
		t.Errorf("from JSON: %v (frame %d)", err, len(frame))
	}
}

// Crafted input: nesting past the limit, a list size past the frame, an unknown token, a JID whose server is not
// its form's, a corrupted zlib checksum, and JSON that is not a node, are refused.
func TestCraftedInputIsRefused(t *testing.T) {
	tr := NewTranscoder(1 << 20)
	out := make([]byte, 1<<16)
	deep := wa.Node{Tag: "x"}
	for i := 0; i < 70; i++ {
		deep = wa.Node{Tag: "x", Content: []wa.Node{deep}}
	}
	z := compress(marshal(t, wa.Node{Tag: "ping"}))
	z[len(z)-1] ^= 1
	for name, frame := range map[string][]byte{
		"deep":     marshal(t, deep),
		"short":    {0, tList8, 5, 4},
		"token":    {0, tList8, 1, 242},
		"checksum": z,
		"fb":       {0, tList8, 2, 19, tFBJID, tBinary8, 1, 'u', 0, 1, 3},
		"leftover": append(marshal(t, wa.Node{Tag: "ping"}), 0),
	} {
		if _, err := tr.BinaryToJSON(frame, out); err == nil {
			t.Errorf("CONTROL: %s was read", name)
		}
	}
	deepJSON := strings.Repeat(`{"tag":"x","content":[`, 70) + `{"tag":"y"}` + strings.Repeat(`]}`, 70)
	for _, doc := range []string{deepJSON, `{"attrs":{}}`, `{"tag":1}`, `{"tag":"x","content":{"b64":"!!"}}`, `{"tag":"x"} x`, `{"tag":"x","attrs":{"a":[1]}}`} {
		if _, err := tr.JSONToBinary([]byte(doc), out); err == nil {
			t.Errorf("CONTROL: %s was written", doc)
		}
	}
}
