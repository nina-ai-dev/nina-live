// Package proto is the messaging layer's protobuf (docs/design/messaging-layer.md): messages of schemas a module
// gives (a FileDescriptorSet, as protoc --descriptor_set_out --include_imports writes it), between their wire form
// and their JSON form (protojson's: lowerCamelCase names, 64-bit integers as strings, bytes as base64, enums by name).
// No service's schema is here: WhatsApp's waE2E, Messenger's own, anyone's are the module's.
//
// It works through protobuf's dynamic messages (dynamicpb), so a call allocates (as protobuf's reflection does);
// a module's messages are few a minute.
package proto

import (
	"errors"
	"fmt"
	"sync"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

// MaxSchema bounds a FileDescriptorSet a module gives.
const MaxSchema = 4 << 20

// Schemas are one module's (each its own: modules' schemas never meet).
type Schemas struct {
	mu    sync.Mutex
	files *protoregistry.Files
	types map[string]protoreflect.MessageType
}

// New: no schema yet.
func New() *Schemas {
	return &Schemas{files: new(protoregistry.Files), types: map[string]protoreflect.MessageType{}}
}

// Load adds a FileDescriptorSet's files (a file already there is kept): how many it added.
func (s *Schemas) Load(fdset []byte) (int, error) {
	if len(fdset) > MaxSchema {
		return 0, fmt.Errorf("proto: a schema of %d bytes (at most %d)", len(fdset), MaxSchema)
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(fdset, &set); err != nil {
		return 0, fmt.Errorf("proto: not a FileDescriptorSet: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	added := 0
	pending := set.File
	for len(pending) > 0 { // in an order their imports allow
		var later []*descriptorpb.FileDescriptorProto
		var last error
		for _, f := range pending {
			if _, err := s.files.FindFileByPath(f.GetName()); err == nil {
				continue
			}
			fd, err := protodesc.NewFile(f, s.files)
			if err != nil {
				later, last = append(later, f), err
				continue
			}
			if err := s.files.RegisterFile(fd); err != nil {
				return added, fmt.Errorf("proto: %s: %w", f.GetName(), err)
			}
			added++
		}
		if len(later) == len(pending) {
			return added, fmt.Errorf("proto: %s: %w", later[0].GetName(), last)
		}
		pending = later
	}
	return added, nil
}

var ErrType = errors.New("proto: no such message type in its schemas")

func (s *Schemas) typ(name string) (protoreflect.MessageType, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.types[name]; t != nil {
		return t, nil
	}
	d, err := s.files.FindDescriptorByName(protoreflect.FullName(name))
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrType, name)
	}
	md, ok := d.(protoreflect.MessageDescriptor)
	if !ok {
		return nil, fmt.Errorf("%w: %s is not a message", ErrType, name)
	}
	t := dynamicpb.NewMessageType(md)
	s.types[name] = t
	return t, nil
}

// ShortError: an output too small (its size), never cut.
type ShortError struct{ Need int }

func (e *ShortError) Error() string { return fmt.Sprintf("needs %d bytes", e.Need) }

// Decode writes message type name's wire bytes b as JSON into out: its length.
func (s *Schemas) Decode(name string, b, out []byte) (int, error) {
	t, err := s.typ(name)
	if err != nil {
		return 0, err
	}
	m := t.New().Interface()
	if err := (proto.UnmarshalOptions{Resolver: s.resolver()}).Unmarshal(b, m); err != nil {
		return 0, fmt.Errorf("proto: %s: %w", name, err)
	}
	j, err := protojson.MarshalOptions{Resolver: s.resolver()}.Marshal(m)
	if err != nil {
		return 0, err
	}
	if len(j) > len(out) {
		return 0, &ShortError{len(j)}
	}
	return copy(out, j), nil
}

// Encode writes message type name's JSON doc in its wire form into out: its length. Unknown fields are refused.
func (s *Schemas) Encode(name string, doc, out []byte) (int, error) {
	t, err := s.typ(name)
	if err != nil {
		return 0, err
	}
	m := t.New().Interface()
	if err := (protojson.UnmarshalOptions{Resolver: s.resolver()}).Unmarshal(doc, m); err != nil {
		return 0, fmt.Errorf("proto: %s: %w", name, err)
	}
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	if err != nil {
		return 0, err
	}
	if len(b) > len(out) {
		return 0, &ShortError{len(b)}
	}
	return copy(out, b), nil
}

// resolver finds its schemas' types (Any and extensions inside a message): its own files only.
func (s *Schemas) resolver() *resolver { return &resolver{s} }

type resolver struct{ s *Schemas }

func (r *resolver) FindMessageByName(n protoreflect.FullName) (protoreflect.MessageType, error) {
	return r.s.typ(string(n))
}

func (r *resolver) FindMessageByURL(url string) (protoreflect.MessageType, error) {
	for i := len(url) - 1; i >= 0; i-- {
		if url[i] == '/' {
			url = url[i+1:]
			break
		}
	}
	return r.s.typ(url)
}

func (r *resolver) FindExtensionByName(protoreflect.FullName) (protoreflect.ExtensionType, error) {
	return nil, protoregistry.NotFound
}

func (r *resolver) FindExtensionByNumber(protoreflect.FullName, protoreflect.FieldNumber) (protoreflect.ExtensionType, error) {
	return nil, protoregistry.NotFound
}
