package proto

import (
	"bytes"
	"encoding/json"
	"math"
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
	"google.golang.org/protobuf/types/dynamicpb"
)

// fdset is the FileDescriptorSet of files and their imports (what a module carries for its schemas), dependencies
// last (reverse: dependencies first), so Load must take them in any order.
func fdset(t *testing.T, reverse bool, files ...protoreflect.FileDescriptor) []byte {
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
	if reverse {
		for i, j := 0, len(set.File)-1; i < j; i, j = i+1, j-1 {
			set.File[i], set.File[j] = set.File[j], set.File[i]
		}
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
		&waE2E.Message{Conversation: proto.String("quotes \" backslash \\ tab \t newline \n bell \x07 nul \x00 ünï €")},
		&waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("@Nina what time is it?"),
			ContextInfo: &waE2E.ContextInfo{MentionedJID: []string{"4915100000000@s.whatsapp.net", "4915100000002@s.whatsapp.net"}, StanzaID: proto.String("3EB0ABCDEF"),
				Participant: proto.String("4915100000001@s.whatsapp.net"), ExperienceIDs: []uint32{1, 300, 70000},
				QuotedMessage: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("earlier"),
					ContextInfo: &waE2E.ContextInfo{QuotedMessage: &waE2E.Message{Conversation: proto.String("much earlier")}}}}}}},
		&waE2E.Message{ImageMessage: &waE2E.ImageMessage{URL: proto.String("https://mmg.example/x"), Mimetype: proto.String("image/jpeg"),
			FileSHA256: bytes.Repeat([]byte{1}, 32), FileLength: proto.Uint64(1 << 40), MediaKey: bytes.Repeat([]byte{2}, 32),
			Height: proto.Uint32(480), JPEGThumbnail: []byte{0xff, 0xd8, 0xff}, ScanLengths: []uint32{10, 20, 30}}},
		&waE2E.Message{LocationMessage: &waE2E.LocationMessage{DegreesLatitude: proto.Float64(52.52), DegreesLongitude: proto.Float64(-1e-9)}},
		&waE2E.Message{LocationMessage: &waE2E.LocationMessage{DegreesLatitude: proto.Float64(math.NaN()), DegreesLongitude: proto.Float64(math.Inf(-1))}},
		&waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("👍"), SenderTimestampMS: proto.Int64(-1765000000000)}},
		&waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum()}},
		&waE2E.Message{SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{GroupID: proto.String("1203630@g.us"),
			AxolotlSenderKeyDistributionMessage: []byte{0x33, 0x0a, 0x10}},
			MessageContextInfo: &waE2E.MessageContextInfo{DeviceListMetadata: &waE2E.DeviceListMetadata{SenderKeyIndexes: []uint32{0, 5, 9}}}},
		&waE2E.InteractiveMessage_Header{Title: proto.String("t"), HasMediaAttachment: proto.Bool(true),
			Media: &waE2E.InteractiveMessage_Header_DocumentMessage{DocumentMessage: &waE2E.DocumentMessage{Title: proto.String("d")}}},
		&waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{Ephemeral: make([]byte, 32), Static: make([]byte, 48), Payload: []byte{9}}},
		&waWa6.ClientPayload{Username: proto.Uint64(4915100000000), Passive: proto.Bool(true), Device: proto.Uint32(7),
			UserAgent: &waWa6.ClientPayload_UserAgent{Platform: waWa6.ClientPayload_UserAgent_WEB.Enum(),
				AppVersion: &waWa6.ClientPayload_UserAgent_AppVersion{Primary: proto.Uint32(2), Secondary: proto.Uint32(3000)}}},
	}
}

func loaded(t *testing.T) *Schemas {
	s := New()
	n, err := s.Load(fdset(t, true, waE2E.File_waE2E_WAWebProtobufsE2E_proto, waWa6.File_waWa6_WAWebProtobufsWa6_proto))
	if err != nil || n < 2 {
		t.Fatalf("load: %d %v", n, err)
	}
	return s
}

// roundTrip: m's wire bytes read as protojson writes m, and that JSON written back as Go's deterministic Marshal
// writes m (the same bytes).
func roundTrip(t *testing.T, s *Schemas, m proto.Message) { roundTripAs(t, s, m, true) }

// roundTripAs: exact, the same bytes; else the same message.
func roundTripAs(t *testing.T, s *Schemas, m proto.Message, exact bool) {
	t.Helper()
	name := []byte(m.ProtoReflect().Descriptor().FullName())
	wire, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	out := make([]byte, 1<<16)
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
		t.Fatalf("%s encode: %v\n%s", name, err, doc)
	}
	back := m.ProtoReflect().New().Interface()
	perr := proto.Unmarshal(out[:k], back)
	if exact && !bytes.Equal(out[:k], wire) || !exact && (k != len(wire) || perr != nil || !proto.Equal(back, m)) {
		t.Errorf("%s: written back %x\nwanted %x\n(%v %v)", name, out[:k], wire, perr, back)
	}
}

// Messages of the generated types (whatsmeow's waE2E and waWa6, test-only) read through a module's schema as the
// generated types' own JSON (protojson's), and its JSON back to the same bytes; its schema loaded dependencies first
// or last alike.
func TestMessagesRoundTripAgainstTheGeneratedTypes(t *testing.T) {
	s := loaded(t)
	if again, err := s.Load(fdset(t, false, waE2E.File_waE2E_WAWebProtobufsE2E_proto)); err != nil || again != 0 {
		t.Errorf("loaded again: %d %v", again, err)
	}
	for _, m := range samples() {
		roundTrip(t, s, m)
	}
	s2 := New()
	if _, err := s2.Load(fdset(t, false, waE2E.File_waE2E_WAWebProtobufsE2E_proto)); err != nil {
		t.Fatal(err)
	}
	roundTrip(t, s2, samples()[2])

	out := make([]byte, 1<<16)
	msg := []byte("WAWebProtobufsE2E.Message")
	if _, err := s.Decode([]byte("WAWebProtobufsE2E.NoSuch"), nil, out); err == nil {
		t.Error("CONTROL: an unknown type")
	}
	if _, err := s.Encode(msg, []byte(`{"noSuchField":1}`), out); err == nil || !strings.Contains(err.Error(), "noSuchField") {
		t.Errorf("CONTROL: an unknown field: %v", err)
	}
	wire, _ := proto.Marshal(samples()[2])
	if _, err := s.Decode(msg, wire, out[:10]); err == nil || !strings.HasPrefix(err.Error(), "needs ") {
		t.Errorf("CONTROL: a short buffer: %v", err)
	}
	if _, err := New().Decode(msg, wire, out); err == nil {
		t.Error("CONTROL: another module's schemas")
	}
}

// What protojson's wire reading does beyond one message's bytes: messages concatenated (a repeated field's elements
// apart, packed and not; a singular scalar's last value), a oneof's last member, a closed enum's unnamed number
// dropped; names of either form, numbers quoted or not, null, URL-safe base64 on writing.
func TestItReadsAndWritesAsProtojsonDoes(t *testing.T) {
	s := loaded(t)
	out := make([]byte, 1<<16)
	check := func(typ string, wire []byte, m proto.Message) {
		t.Helper()
		if err := proto.Unmarshal(wire, m); err != nil {
			t.Fatal(err)
		}
		k, err := s.Decode([]byte(typ), wire, out)
		if err != nil {
			t.Fatalf("%v", err)
		}
		want, _ := protojson.Marshal(m)
		if !jsonEqual(out[:k], want) {
			t.Errorf("%s:\n%s\nwanted\n%s", typ, out[:k], want)
		}
	}
	a, _ := proto.Marshal(&waE2E.ImageMessage{ScanLengths: []uint32{1, 2}, Height: proto.Uint32(1), Caption: proto.String("first")})
	b, _ := proto.Marshal(&waE2E.ImageMessage{Width: proto.Uint32(9), ScanLengths: []uint32{3}, Height: proto.Uint32(2)})
	c, _ := proto.Marshal(&waE2E.ContextInfo{ExperienceIDs: []uint32{7, 8}})
	d, _ := proto.Marshal(&waE2E.ContextInfo{StanzaID: proto.String("x"), ExperienceIDs: []uint32{9}})
	check("WAWebProtobufsE2E.ImageMessage", append(a, b...), &waE2E.ImageMessage{})
	check("WAWebProtobufsE2E.ContextInfo", append(c, d...), &waE2E.ContextInfo{})
	// an enum's number it does not name (Go's protobuf keeps it, proto2's closed enums too): a number
	check("WAWebProtobufsE2E.ProtocolMessage", []byte{0x10, 0x8f, 0x4e}, &waE2E.ProtocolMessage{})
	// a oneof's last member: InteractiveMessage's header media
	h1, _ := proto.Marshal(&waE2E.InteractiveMessage_Header{Media: &waE2E.InteractiveMessage_Header_DocumentMessage{DocumentMessage: &waE2E.DocumentMessage{Title: proto.String("doc")}}})
	h2, _ := proto.Marshal(&waE2E.InteractiveMessage_Header{Media: &waE2E.InteractiveMessage_Header_JPEGThumbnail{JPEGThumbnail: []byte{1, 2}}})
	check("WAWebProtobufsE2E.InteractiveMessage.Header", append(h1, h2...), &waE2E.InteractiveMessage_Header{})
	check("WAWebProtobufsE2E.InteractiveMessage.Header", append(h2, h1...), &waE2E.InteractiveMessage_Header{})

	k, err := s.Encode([]byte("WAWebProtobufsE2E.ImageMessage"),
		[]byte(` { "fileLength" : 12, "height": "480", "scanLengths": [1, "2"], "caption": null, "mediaKey": "-_8", "mimetype":"a\u00e9\/b\ud83d\ude00" } `), out)
	if err != nil {
		t.Fatal(err)
	}
	var im waE2E.ImageMessage
	if err := proto.Unmarshal(out[:k], &im); err != nil || im.GetFileLength() != 12 || im.GetHeight() != 480 || len(im.ScanLengths) != 2 ||
		im.Caption != nil || !bytes.Equal(im.MediaKey, []byte{0xfb, 0xff}) || im.GetMimetype() != "aé/b😀" {
		t.Errorf("written: %v %v", err, &im)
	}
	for _, bad := range []string{`{"height":-1}`, `{"height":4294967296}`, `{"height":1.5}`, `{"height":true}`, `{"caption":3}`,
		`{"height":1,"height":2}`, `{"mediaKey":"!!"}`, `{"scanLengths":3}`, `{"contextInfo":[]}`, `{"height":1`, `{"height":1} x`} {
		if _, err := s.Encode([]byte("WAWebProtobufsE2E.ImageMessage"), []byte(bad), out); err == nil {
			t.Errorf("CONTROL: %s written", bad)
		}
	}
	if _, err := s.Encode([]byte("WAWebProtobufsE2E.Message"), []byte(`{"conversation":"a","imageMessage":{},"locationMessage":{}}`), out); err != nil {
		t.Errorf("fields of the same message (not a oneof): %v", err)
	}
	if _, err := s.Encode([]byte("WAWebProtobufsE2E.InteractiveMessage.Header"), []byte(`{"documentMessage":{},"JPEGThumbnail":"AQI="}`), out); err == nil {
		t.Error("CONTROL: two members of a oneof")
	}
}

// A proto3 schema (built here: map fields, implicit presence, packed by default, an open enum, a oneof, proto3
// optional) against dynamicpb and protojson as test-only peers.
func TestAProto3SchemaWithMaps(t *testing.T) {
	str, i32, i64, sub, enum := descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(),
		descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum()
	opt, rep := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	f := func(name string, num int32, typ *descriptorpb.FieldDescriptorProto_Type, label *descriptorpb.FieldDescriptorProto_Label, tn string) *descriptorpb.FieldDescriptorProto {
		fd := &descriptorpb.FieldDescriptorProto{Name: proto.String(name), Number: proto.Int32(num), Type: typ, Label: label}
		if tn != "" {
			fd.TypeName = proto.String(tn)
		}
		return fd
	}
	entry := func(name string, v *descriptorpb.FieldDescriptorProto) *descriptorpb.DescriptorProto {
		return &descriptorpb.DescriptorProto{Name: proto.String(name), Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
			Field: []*descriptorpb.FieldDescriptorProto{f("key", 1, str, opt, ""), v}}
	}
	ik := entry("ByNumEntry", f("value", 2, sub, opt, ".t.Sub"))
	ik.Field[0] = f("key", 1, i32, opt, "")
	choiceA, choiceB, optional := f("a", 9, str, opt, ""), f("b", 10, sub, opt, ".t.Sub"), f("maybe", 11, i32, opt, "")
	choiceA.OneofIndex, choiceB.OneofIndex, optional.OneofIndex, optional.Proto3Optional = proto.Int32(0), proto.Int32(0), proto.Int32(1), proto.Bool(true)
	file := &descriptorpb.FileDescriptorProto{Name: proto.String("t.proto"), Package: proto.String("t"), Syntax: proto.String("proto3"),
		EnumType: []*descriptorpb.EnumDescriptorProto{{Name: proto.String("E"), Value: []*descriptorpb.EnumValueDescriptorProto{
			{Name: proto.String("E_ZERO"), Number: proto.Int32(0)}, {Name: proto.String("E_ONE"), Number: proto.Int32(1)}}}},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: proto.String("Sub"), Field: []*descriptorpb.FieldDescriptorProto{f("name", 1, str, opt, "")}},
			{Name: proto.String("M"), NestedType: []*descriptorpb.DescriptorProto{entry("CountsEntry", f("value", 2, i64, opt, "")), ik},
				OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("choice")}, {Name: proto.String("_maybe")}},
				Field: []*descriptorpb.FieldDescriptorProto{
					f("counts", 1, sub, rep, ".t.M.CountsEntry"), f("by_num", 2, sub, rep, ".t.M.ByNumEntry"), f("zero", 3, i32, opt, ""),
					f("many", 4, descriptorpb.FieldDescriptorProto_TYPE_SINT32.Enum(), rep, ""), f("d", 6, descriptorpb.FieldDescriptorProto_TYPE_DOUBLE.Enum(), opt, ""),
					f("raw", 7, descriptorpb.FieldDescriptorProto_TYPE_BYTES.Enum(), opt, ""), f("e", 8, enum, opt, ".t.E"), f("es", 12, enum, rep, ".t.E"),
					choiceA, choiceB, optional}}}}
	fd, err := protodesc.NewFile(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	set, _ := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{file}})
	s := New()
	if _, err := s.Load(set); err != nil {
		t.Fatal(err)
	}
	md := fd.Messages().ByName("M")
	mk := func(js string) proto.Message {
		m := dynamicpb.NewMessage(md)
		if err := protojson.Unmarshal([]byte(js), m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for _, js := range []string{
		`{"counts":{"b":"2","a":"-1","":"0"},"byNum":{"10":{"name":"ten"},"-3":{},"2":{"name":""}},"zero":0,"many":[-1,0,1,-70000],"d":0,"raw":"","e":"E_ZERO","es":["E_ONE","E_ZERO"],"a":""}`,
		`{"zero":5,"d":-0.5,"raw":"AAE=","e":"E_ONE","b":{"name":"x"},"maybe":0}`,
		`{"e":7,"es":[7,1]}`,
		`{}`,
	} {
		roundTripAs(t, s, mk(js), true)
	}
	// proto names as well as JSON names
	out0 := make([]byte, 256)
	if k, err := s.Encode([]byte("t.M"), []byte(`{"by_num":{"1":{"name":"a"}},"byNum":null}`), out0); err != nil || k == 0 {
		t.Errorf("a proto name: %d %v", k, err)
	}
	// a key given twice on the wire: its last entry
	e1, _ := proto.Marshal(mk(`{"counts":{"k":"1"}}`))
	e2, _ := proto.Marshal(mk(`{"counts":{"k":"2","j":"3"}}`))
	out := make([]byte, 4096)
	k, err := s.Decode([]byte("t.M"), append(e1, e2...), out)
	m := dynamicpb.NewMessage(md)
	proto.Unmarshal(append(e1, e2...), m)
	want, _ := protojson.Marshal(m)
	if err != nil || !jsonEqual(out[:k], want) {
		t.Errorf("a key twice: %v %s, wanted %s", err, out[:k], want)
	}
}

// Malformed wire bytes, a message nested past its depth, and invalid UTF-8 are refused, not read.
func TestWhatItRefuses(t *testing.T) {
	s := loaded(t)
	out := make([]byte, 1<<16)
	msg := []byte("WAWebProtobufsE2E.Message")
	for _, bad := range [][]byte{{0x0a}, {0x0a, 0x05, 'a'}, {0x80}, {0x0b}, {0x0a, 0x02, 0xff, 0xfe}, {0x07}} {
		if _, err := s.Decode(msg, bad, out); err == nil {
			t.Errorf("CONTROL: %x read", bad)
		}
	}
	deep := &waE2E.Message{Conversation: proto.String("bottom")}
	for i := 0; i < 60; i++ {
		deep = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{ContextInfo: &waE2E.ContextInfo{QuotedMessage: deep}}}
	}
	wire, _ := proto.Marshal(deep)
	if _, err := s.Decode(msg, wire, out); err == nil || !strings.Contains(err.Error(), "deep") {
		t.Errorf("CONTROL: 180 levels read: %v", err)
	}
	if _, err := s.Encode(msg, []byte(strings.Repeat(`{"extendedTextMessage":`, 120)+"{}"+strings.Repeat("}", 120)), out); err == nil {
		t.Error("CONTROL: 120 levels written")
	}
	if _, err := s.Encode(msg, []byte("{\"conversation\":\"\xff\"}"), out); err == nil {
		t.Error("CONTROL: invalid UTF-8 written")
	}
	if _, err := s.Load([]byte{0x0a, 0x09}); err == nil {
		t.Error("CONTROL: a broken set loaded")
	}
}

// A short output says the size it needs, and that size is enough (Encode keeps room for lengths as it goes).
func TestAShortOutputSaysItsNeed(t *testing.T) {
	s := loaded(t)
	m := samples()[2]
	wire, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	name := []byte("WAWebProtobufsE2E.Message")
	full := make([]byte, 1<<16)
	n, _ := s.Decode(name, wire, full)
	doc := append([]byte{}, full[:n]...)
	for _, size := range []int{0, 1, 7, n / 2, n - 1} {
		_, err := s.Decode(name, wire, make([]byte, size))
		short, ok := err.(*ShortError)
		if !ok || short.Need != n {
			t.Errorf("decode into %d: %v", size, err)
		}
	}
	for _, size := range []int{0, 3, len(wire) / 2, len(wire) - 1} {
		_, err := s.Encode(name, doc, make([]byte, size))
		short, ok := err.(*ShortError)
		if !ok || short.Need < len(wire) {
			t.Fatalf("encode into %d: %v", size, err)
		}
		k, err := s.Encode(name, doc, make([]byte, short.Need))
		if err != nil || k != len(wire) {
			t.Errorf("encode into its need %d: %d %v", short.Need, k, err)
		}
	}
}

// Once warm, a message read and written allocates nothing.
func TestItsCallsAllocateNothing(t *testing.T) {
	s := loaded(t)
	out := make([]byte, 1<<16)
	for _, m := range samples() {
		name := []byte(m.ProtoReflect().Descriptor().FullName())
		wire, _ := proto.Marshal(m)
		n, _ := s.Decode(name, wire, out)
		doc := append([]byte{}, out[:n]...)
		if a := testing.AllocsPerRun(50, func() { s.Decode(name, wire, out) }); a != 0 {
			t.Errorf("%s decode: %v allocations", name, a)
		}
		if a := testing.AllocsPerRun(50, func() { s.Encode(name, doc, out) }); a != 0 {
			t.Errorf("%s encode: %v allocations", name, a)
		}
	}
}

// protojson's output varies its spacing on purpose; compare its values.
func jsonEqual(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
