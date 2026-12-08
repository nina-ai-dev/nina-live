package proto

// Reading a FileDescriptorSet (descriptor.proto's messages, by hand: the few fields a transcoder needs) into the
// schemas' types. Allocates (once, at Load).

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// a field's type (FieldDescriptorProto.Type)
const (
	tDouble   = 1
	tFloat    = 2
	tInt64    = 3
	tUint64   = 4
	tInt32    = 5
	tFixed64  = 6
	tFixed32  = 7
	tBool     = 8
	tString   = 9
	tGroup    = 10
	tMessage  = 11
	tBytes    = 12
	tUint32   = 13
	tEnum     = 14
	tSfixed32 = 15
	tSfixed64 = 16
	tSint32   = 17
	tSint64   = 18
)

type message struct {
	full    string
	fields  []*field // by number
	order   []*field // as Go's Marshal writes them: by number, a oneof's fields after the others
	byName  map[string]*field
	isMap   bool
	proto3  bool
	nOneofs int
}

type field struct {
	name, json string
	num        int32
	typ        int
	repeated   bool
	packed     bool // encoded packed (decoding takes both)
	implicit   bool // proto3 without presence: a zero value is not there
	oneof      int  // -1: none (a proto3 optional's synthetic oneof counts as none)
	typeName   string
	msg        *message
	enum       *enum
}

type enum struct {
	full  string
	names map[int32]string
	nums  map[string]int32
}

var errDescriptor = errors.New("proto: not a FileDescriptorSet")

// each calls f with each field of a message's wire bytes: its number, wire type, varint (types 0, 1, 5) or bytes
// (type 2). Groups are skipped.
func each(b []byte, f func(num int32, wt int, v uint64, p []byte) error) error {
	for i := 0; i < len(b); {
		w, next, err := nextField(b, i)
		if err != nil {
			return err
		}
		i = next
		if w.wt == 3 {
			continue
		}
		if err := f(w.num, w.wt, w.v, w.p); err != nil {
			return err
		}
	}
	return nil
}

// fileDesc is one file's parts kept until its types are made.
type fileDesc struct {
	name, pkg string
	proto3    bool
}

// load reads one FileDescriptorProto's types into s (its maps): its name.
func (s *Schemas) loadFile(b []byte) (string, error) {
	var fd fileDesc
	var msgs, enums [][]byte
	syntax := ""
	err := each(b, func(num int32, wt int, v uint64, p []byte) error {
		switch num {
		case 1:
			fd.name = string(p)
		case 2:
			fd.pkg = string(p)
		case 4:
			msgs = append(msgs, p)
		case 5:
			enums = append(enums, p)
		case 12:
			syntax = string(p)
		case 14:
			if syntax == "" {
				syntax = "editions"
			}
		}
		return nil
	})
	if err != nil {
		return "", errDescriptor
	}
	switch syntax {
	case "", "proto2":
	case "proto3":
		fd.proto3 = true
	default:
		return fd.name, fmt.Errorf("proto: %s: syntax %q (proto2 and proto3 only)", fd.name, syntax)
	}
	if s.files[fd.name] {
		return "", nil
	}
	prefix := fd.pkg
	for _, m := range msgs {
		if err := s.loadMessage(m, prefix, fd.proto3); err != nil {
			return fd.name, err
		}
	}
	for _, e := range enums {
		if err := s.loadEnum(e, prefix); err != nil {
			return fd.name, err
		}
	}
	s.files[fd.name] = true
	return fd.name, nil
}

func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

func (s *Schemas) loadMessage(b []byte, prefix string, proto3 bool) error {
	m := &message{byName: map[string]*field{}, proto3: proto3}
	var name string
	var fields, nested, enums [][]byte
	err := each(b, func(num int32, wt int, v uint64, p []byte) error {
		switch num {
		case 1:
			name = string(p)
		case 2:
			fields = append(fields, p)
		case 3:
			nested = append(nested, p)
		case 4:
			enums = append(enums, p)
		case 7: // MessageOptions: map_entry 7
			return each(p, func(n int32, _ int, v uint64, _ []byte) error {
				if n == 7 {
					m.isMap = v != 0
				}
				return nil
			})
		case 8:
			m.nOneofs++
		}
		return nil
	})
	if err != nil || name == "" {
		return errDescriptor
	}
	m.full = join(prefix, name)
	for _, f := range fields {
		fl, err := readField(f, proto3)
		if err != nil {
			return fmt.Errorf("proto: %s: %w", m.full, err)
		}
		m.fields = append(m.fields, fl)
		m.byName[fl.name] = fl
		m.byName[fl.json] = fl
	}
	sort.Slice(m.fields, func(i, j int) bool { return m.fields[i].num < m.fields[j].num })
	for _, in := range []bool{false, true} {
		for _, f := range m.fields {
			if (f.oneof >= 0) == in {
				m.order = append(m.order, f)
			}
		}
	}
	for _, n := range nested {
		if err := s.loadMessage(n, m.full, proto3); err != nil {
			return err
		}
	}
	for _, e := range enums {
		if err := s.loadEnum(e, m.full); err != nil {
			return err
		}
	}
	s.msgs[m.full] = m
	return nil
}

func readField(b []byte, proto3 bool) (*field, error) {
	f := &field{oneof: -1}
	label, packed, synthetic := 1, -1, false
	err := each(b, func(num int32, wt int, v uint64, p []byte) error {
		switch num {
		case 1:
			f.name = string(p)
		case 3:
			f.num = int32(v)
		case 4:
			label = int(v)
		case 5:
			f.typ = int(v)
		case 6:
			f.typeName = strings.TrimPrefix(string(p), ".")
		case 9:
			f.oneof = int(v)
		case 10:
			f.json = string(p)
		case 17:
			synthetic = v != 0
		case 8: // FieldOptions: packed 2
			return each(p, func(n int32, _ int, v uint64, _ []byte) error {
				if n == 2 {
					packed = int(v)
				}
				return nil
			})
		}
		return nil
	})
	if err != nil || f.name == "" || f.num <= 0 || f.typ < tDouble || f.typ > tSint64 {
		return nil, errDescriptor
	}
	if f.json == "" {
		f.json = camel(f.name)
	}
	if synthetic {
		f.oneof = -1
	}
	f.repeated = label == 3
	scalar := f.typ != tString && f.typ != tBytes && f.typ != tMessage && f.typ != tGroup
	f.packed = f.repeated && scalar && (packed == 1 || packed == -1 && proto3)
	f.implicit = proto3 && !f.repeated && !synthetic && f.oneof < 0 && f.typ != tMessage && f.typ != tGroup
	return f, nil
}

// camel is protobuf's JSON name of a field without one: underscores dropped, the letter after each upper-cased.
func camel(s string) string {
	var b strings.Builder
	up := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_':
			up = true
		case up && 'a' <= c && c <= 'z':
			b.WriteByte(c - 32)
			up = false
		default:
			b.WriteByte(c)
			up = false
		}
	}
	return b.String()
}

func (s *Schemas) loadEnum(b []byte, prefix string) error {
	e := &enum{names: map[int32]string{}, nums: map[string]int32{}}
	var name string
	err := each(b, func(num int32, wt int, v uint64, p []byte) error {
		switch num {
		case 1:
			name = string(p)
		case 2:
			var vn string
			var vv int32
			if err := each(p, func(n int32, _ int, v uint64, q []byte) error {
				switch n {
				case 1:
					vn = string(q)
				case 2:
					vv = int32(v)
				}
				return nil
			}); err != nil {
				return err
			}
			if _, ok := e.names[vv]; !ok { // an alias: the first name is its JSON name
				e.names[vv] = vn
			}
			e.nums[vn] = vv
		}
		return nil
	})
	if err != nil || name == "" {
		return errDescriptor
	}
	e.full = join(prefix, name)
	s.enums[e.full] = e
	return nil
}

// resolve links fields to their types where they are loaded (a type not yet loaded: at a later Load).
func (s *Schemas) resolve() {
	for _, m := range s.msgs {
		for _, f := range m.fields {
			switch {
			case f.typ == tMessage && f.msg == nil:
				f.msg = s.msgs[f.typeName]
			case f.typ == tEnum && f.enum == nil:
				f.enum = s.enums[f.typeName]
			}
		}
	}
}
