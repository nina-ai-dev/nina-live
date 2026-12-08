// Package proto is the messaging layer's protobuf (docs/design/messaging-layer.md): messages of schemas a module
// gives (a FileDescriptorSet, as protoc --descriptor_set_out --include_imports writes it), between their wire form
// and their JSON form (protojson's: JSON names, 64-bit integers as strings, bytes as base64, enums by name). No
// service's schema is here: WhatsApp's waE2E, Messenger's own, anyone's are the module's.
//
// Its own transcoder, as the node codec's: the descriptor set read by hand into small tables, then wire bytes and
// JSON converted into each other in place, through buffers made once, without a message tree. A call allocates
// nothing once warm, and Nina links no protobuf reflection for it (protodesc and dynamicpb were 1.3 MB).
package proto

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
)

// MaxSchema bounds a FileDescriptorSet a module gives.
const MaxSchema = 4 << 20

// maxDepth bounds messages nested in messages (and JSON nested in JSON).
const maxDepth = 100

var (
	ErrType  = errors.New("proto: no such message type in its schemas")
	errWire  = errors.New("proto: not a message's wire form")
	errJSON  = errors.New("proto: not a message's JSON form")
	errDeep  = errors.New("proto: nested too deep")
	errUTF8  = errors.New("proto: a string is not UTF-8")
	errGroup = errors.New("proto: groups are not supported")
)

// ShortError: an output too small (its size), never cut.
type ShortError struct{ Need int }

func (e *ShortError) Error() string { return "needs " + strconv.Itoa(e.Need) + " bytes" }

// Schemas are one module's (each its own: modules' schemas never meet). Its calls take turns.
type Schemas struct {
	mu    sync.Mutex
	files map[string]bool
	msgs  map[string]*message
	enums map[string]*enum
	t     transcoder
}

// New: no schema yet.
func New() *Schemas {
	return &Schemas{files: map[string]bool{}, msgs: map[string]*message{}, enums: map[string]*enum{}}
}

// Load adds a FileDescriptorSet's files (a file already there is kept), in any order: how many it added. A type a
// file refers to that is not loaded yet is found when it is (until then a message using it is refused).
func (s *Schemas) Load(fdset []byte) (int, error) {
	if len(fdset) > MaxSchema {
		return 0, fmt.Errorf("proto: a schema of %d bytes (at most %d)", len(fdset), MaxSchema)
	}
	var files [][]byte
	if err := each(fdset, func(num int32, wt int, v uint64, p []byte) error {
		if num == 1 && wt == 2 {
			files = append(files, p)
		}
		return nil
	}); err != nil {
		return 0, errDescriptor
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	added := 0
	for _, f := range files {
		name, err := s.loadFile(f)
		if err != nil {
			s.resolve()
			return added, err
		}
		if name != "" {
			added++
		}
	}
	s.resolve()
	return added, nil
}

func (s *Schemas) typ(name []byte) (*message, error) {
	m := s.msgs[string(name)]
	if m == nil {
		return nil, fmt.Errorf("%w: %s", ErrType, name)
	}
	return m, nil
}

// Decode writes message type name's wire bytes b as JSON into out: its length.
func (s *Schemas) Decode(name, b, out []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.typ(name)
	if err != nil {
		return 0, err
	}
	t := &s.t
	t.o, t.n, t.peak, t.over = out, 0, 0, false
	if err := t.message(m, b, 0); err != nil {
		return 0, err
	}
	return t.result()
}

// Encode writes message type name's JSON doc in its wire form into out: its length. Unknown fields are refused.
func (s *Schemas) Encode(name, doc, out []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.typ(name)
	if err != nil {
		return 0, err
	}
	t := &s.t
	t.o, t.n, t.peak, t.over, t.d = out, 0, 0, false, doc
	i := skipWS(doc, 0)
	if i >= len(doc) || doc[i] != '{' {
		return 0, errJSON
	}
	end, err := t.encode(m, i, 0)
	if err != nil {
		return 0, err
	}
	if skipWS(doc, end) != len(doc) {
		return 0, errJSON
	}
	return t.result()
}

// transcoder is a call's state: its output (written while it fits; past it, only counted).
type transcoder struct {
	o    []byte
	n    int
	peak int // the most it held (a length's room kept, before its bytes moved back)
	over bool
	d    []byte   // Encode's JSON
	num  [40]byte // a number formatted
}

func (t *transcoder) result() (int, error) {
	t.note()
	if t.over || t.peak > len(t.o) {
		return 0, &ShortError{t.peak}
	}
	return t.n, nil
}

func (t *transcoder) put(b []byte) {
	if !t.over && t.n+len(b) <= len(t.o) {
		copy(t.o[t.n:], b)
	} else {
		t.over = true
	}
	t.n += len(b)
}

func (t *transcoder) putS(s string) {
	if !t.over && t.n+len(s) <= len(t.o) {
		copy(t.o[t.n:], s)
	} else {
		t.over = true
	}
	t.n += len(s)
}

func (t *transcoder) putB(c byte) {
	if !t.over && t.n < len(t.o) {
		t.o[t.n] = c
	} else {
		t.over = true
	}
	t.n++
}

// ---- the wire form ----

type wfield struct {
	num int32
	wt  int
	v   uint64 // a varint, a fixed64 or a fixed32
	p   []byte // a length-delimited field's bytes
}

// nextField reads the field at i: it, and the index after it. A group (wire type 3) is skipped whole.
func nextField(b []byte, i int) (wfield, int, error) {
	var w wfield
	tag, n := uvarint(b[i:])
	if n <= 0 || tag>>3 == 0 || tag>>3 > 1<<29-1 {
		return w, 0, errWire
	}
	i += n
	w.num, w.wt = int32(tag>>3), int(tag&7)
	switch w.wt {
	case 0:
		if w.v, n = uvarint(b[i:]); n <= 0 {
			return w, 0, errWire
		}
		i += n
	case 1:
		if i+8 > len(b) {
			return w, 0, errWire
		}
		w.v = le64(b[i:])
		i += 8
	case 5:
		if i+4 > len(b) {
			return w, 0, errWire
		}
		w.v = uint64(le32(b[i:]))
		i += 4
	case 2:
		l, n := uvarint(b[i:])
		if n <= 0 || l > uint64(len(b)-i-n) {
			return w, 0, errWire
		}
		i += n
		w.p = b[i : i+int(l)]
		i += int(l)
	case 3:
		end, err := skipGroup(b, i, w.num, 0)
		if err != nil {
			return w, 0, err
		}
		i = end
	default:
		return w, 0, errWire
	}
	return w, i, nil
}

// skipGroup: the index after the end of group num, which starts at i.
func skipGroup(b []byte, i int, num int32, depth int) (int, error) {
	if depth > maxDepth {
		return 0, errDeep
	}
	for i < len(b) {
		tag, n := uvarint(b[i:])
		if n <= 0 {
			return 0, errWire
		}
		if tag&7 == 4 {
			if int32(tag>>3) != num {
				return 0, errWire
			}
			return i + n, nil
		}
		w, next, err := nextField(b, i)
		if err != nil {
			return 0, err
		}
		_ = w
		i = next
	}
	return 0, errWire
}

func uvarint(b []byte) (uint64, int) {
	var x uint64
	for i := 0; i < len(b) && i < 10; i++ {
		c := b[i]
		if i == 9 && c > 1 {
			return 0, -1
		}
		x |= uint64(c&0x7f) << (7 * i)
		if c < 0x80 {
			return x, i + 1
		}
	}
	return 0, -1
}

func le64(b []byte) uint64 {
	return uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
		uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56
}

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}
