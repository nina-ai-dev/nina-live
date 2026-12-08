package proto

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// fdset is the FileDescriptorSet of files and their imports (what a module carries for its schemas), dependencies
// last, so Load must order them.
func fdset(t *testing.T, files ...protoreflect.FileDescriptor) []byte {
	var set descriptorpb.FileDescriptorSet
	seen := map[string]bool{}
	var add func(protoreflect.FileDescriptor)
	add = func(f protoreflect.FileDescriptor) {
		if seen[f.Path()] {
			return
		}
		seen[f.Path()] = true
		set.File = append(set.File, protodesc.ToFileDescriptorProto(f))
		for i := 0; i < f.Imports().Len(); i++ {
			add(f.Imports().Get(i).FileDescriptor)
		}
	}
	for _, f := range files {
		add(f)
	}
	b, err := proto.Marshal(&set)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func samples() []proto.Message {
	return []proto.Message{
		&waE2E.Message{Conversation: proto.String("Nina: the laundry is done 🧺")},
		&waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("@Nina what time is it?"),
			ContextInfo: &waE2E.ContextInfo{MentionedJID: []string{"4915100000000@s.whatsapp.net"}, StanzaID: proto.String("3EB0ABCDEF"),
				Participant: proto.String("4915100000001@s.whatsapp.net"), QuotedMessage: &waE2E.Message{Conversation: proto.String("earlier")}}}},
		&waE2E.Message{ImageMessage: &waE2E.ImageMessage{URL: proto.String("https://mmg.example/x"), Mimetype: proto.String("image/jpeg"),
			FileSHA256: bytes.Repeat([]byte{1}, 32), FileLength: proto.Uint64(1 << 40), MediaKey: bytes.Repeat([]byte{2}, 32),
			Height: proto.Uint32(480), JPEGThumbnail: []byte{0xff, 0xd8, 0xff}}},
		&waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("👍"), SenderTimestampMS: proto.Int64(1765000000000)}},
		&waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum()}},
		&waE2E.Message{SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: proto.String("1203630@g.us"),
			AxolotlSenderKeyDistributionMessage: []byte{0x33, 0x0a, 0x10}}},
		&waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{Ephemeral: make([]byte, 32), Static: make([]byte, 48), Payload: []byte{9}}},
		&waWa6.ClientPayload{Username: proto.Uint64(4915100000000), Passive: proto.Bool(true), Device: proto.Uint32(7),
			UserAgent: &waWa6.ClientPayload_UserAgent{Platform: waWa6.ClientPayload_UserAgent_WEB.Enum(),
				AppVersion: &waWa6.ClientPayload_UserAgent_AppVersion{Primary: proto.Uint32(2), Secondary: proto.Uint32(3000)}}},
	}
}

// Messages of the generated types (whatsmeow's waE2E and waWa6, test-only) read through a module's schema as the
// generated types' own JSON, and its JSON back to the same message.
func TestMessagesRoundTripAgainstTheGeneratedTypes(t *testing.T) {
	s := New()
	n, err := s.Load(fdset(t, waE2E.File_waE2E_WAWebProtobufsE2E_proto, waWa6.File_waWa6_WAWebProtobufsWa6_proto))
	if err != nil || n < 2 {
		t.Fatalf("load: %d %v", n, err)
	}
	if again, err := s.Load(fdset(t, waE2E.File_waE2E_WAWebProtobufsE2E_proto)); err != nil || again != 0 {
		t.Errorf("loaded again: %d %v", again, err)
	}
	out := make([]byte, 1<<16)
	for _, m := range samples() {
		name := string(m.ProtoReflect().Descriptor().FullName())
		wire, _ := proto.Marshal(m)
		k, err := s.Decode(name, wire, out)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, _ := protojson.Marshal(m)
		if !jsonEqual(out[:k], want) {
			t.Errorf("%s:\n%s\nwanted\n%s", name, out[:k], want)
		}
		doc := append([]byte{}, out[:k]...)
		k, err = s.Encode(name, doc, out)
		if err != nil {
			t.Fatalf("%s encode: %v", name, err)
		}
		back := m.ProtoReflect().New().Interface()
		if err := proto.Unmarshal(out[:k], back); err != nil || !proto.Equal(back, m) {
			t.Errorf("%s: back %v %v", name, err, back)
		}
	}
	// refusals
	if _, err := s.Decode("WAWebProtobufsE2E.NoSuch", nil, out); err == nil {
		t.Error("CONTROL: an unknown type")
	}
	if _, err := s.Encode("WAWebProtobufsE2E.Message", []byte(`{"noSuchField":1}`), out); err == nil {
		t.Error("CONTROL: an unknown field")
	}
	wire, _ := proto.Marshal(samples()[1])
	if _, err := s.Decode("WAWebProtobufsE2E.Message", wire, out[:10]); err == nil || !strings.HasPrefix(err.Error(), "needs ") {
		t.Errorf("CONTROL: a short buffer: %v", err)
	}
	if _, err := New().Decode("WAWebProtobufsE2E.Message", wire, out); err == nil {
		t.Error("CONTROL: another module's schemas")
	}
}

// protojson's output varies its spacing on purpose; compare its values.
func jsonEqual(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
