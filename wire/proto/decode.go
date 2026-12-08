package proto

// The wire form to JSON: a message's fields in number order, each read where it is in the bytes (a repeated field's
// elements wherever they are, packed or not; a singular field's last value; a oneof's last member), written as
// protojson writes them. No tree: the bytes are scanned once per field present.

import (
	"encoding/base64"
	"math"
	"strconv"
	"unicode/utf8"
)

// wireType is the wire type a field's values have unpacked.
func wireType(typ int) int {
	switch typ {
	case tDouble, tFixed64, tSfixed64:
		return 1
	case tFloat, tFixed32, tSfixed32:
		return 5
	case tString, tBytes, tMessage:
		return 2
	case tGroup:
		return 3
	}
	return 0
}

func packable(typ int) bool { return wireType(typ) != 2 && typ != tGroup }

// fits: w is one of f's values (unpacked, or a packed run).
// (Every enum is open, as Go's protobuf takes them: a number it does not name is written as a number.)
func fits(f *field, w wfield) bool {
	wt := wireType(f.typ)
	return w.wt == wt || f.repeated && w.wt == 2 && packable(f.typ)
}

func bit(num int32) uint64 { return 1 << (uint32(num) & 63) }

// byNum is m's field numbered num (nil: none).
func (m *message) byNum(num int32) *field {
	lo, hi := 0, len(m.fields)
	for lo < hi {
		h := (lo + hi) / 2
		switch f := m.fields[h]; {
		case f.num == num:
			return f
		case f.num < num:
			lo = h + 1
		default:
			hi = h
		}
	}
	return nil
}

func (t *transcoder) message(m *message, b []byte, depth int) error {
	if depth > maxDepth {
		return errDeep
	}
	var present uint64
	for i := 0; i < len(b); {
		w, next, err := nextField(b, i)
		if err != nil {
			return err
		}
		present |= bit(w.num)
		i = next
	}
	t.putB('{')
	first := true
	for _, f := range m.fields {
		if present&bit(f.num) == 0 {
			continue
		}
		var last wfield
		found, oneofLast := false, int32(0)
		for i := 0; i < len(b); {
			w, next, _ := nextField(b, i)
			i = next
			if w.num == f.num && fits(f, w) {
				last, found = w, true
			}
			if f.oneof >= 0 && w.num != f.num {
				if g := m.byNum(w.num); g != nil && g.oneof == f.oneof && fits(g, w) {
					oneofLast = w.num
				}
			} else if f.oneof >= 0 && w.num == f.num && fits(f, w) {
				oneofLast = w.num
			}
		}
		if !found || f.oneof >= 0 && oneofLast != f.num {
			continue
		}
		if f.repeated && wireType(f.typ) != 2 && !someElement(f, b) {
			continue // only empty packed runs
		}
		if !f.repeated && f.implicit && zero(f, last) {
			continue
		}
		if !first {
			t.putB(',')
		}
		first = false
		t.putB('"')
		t.putS(f.json)
		t.putS(`":`)
		var err error
		switch {
		case f.repeated && f.typ == tMessage && f.msg != nil && f.msg.isMap:
			err = t.mapField(f, b, depth)
		case f.repeated:
			err = t.repeated(f, b, depth)
		default:
			err = t.value(f, last, depth)
		}
		if err != nil {
			return err
		}
	}
	t.putB('}')
	return nil
}

// someElement: a repeated scalar field has a value in b (not only empty packed runs).
func someElement(f *field, b []byte) bool {
	for i := 0; i < len(b); {
		w, next, _ := nextField(b, i)
		i = next
		if w.num == f.num && fits(f, w) && (w.wt != 2 || len(w.p) > 0) {
			return true
		}
	}
	return false
}

// zero: a proto3 implicit field's value that is its default (not there, for protojson).
func zero(f *field, w wfield) bool {
	if w.wt == 2 {
		return len(w.p) == 0
	}
	return w.v == 0
}

func (t *transcoder) repeated(f *field, b []byte, depth int) error {
	t.putB('[')
	first := true
	for i := 0; i < len(b); {
		w, next, _ := nextField(b, i)
		i = next
		if w.num != f.num || !fits(f, w) {
			continue
		}
		if w.wt == wireType(f.typ) {
			if !first {
				t.putB(',')
			}
			first = false
			if err := t.value(f, w, depth); err != nil {
				return err
			}
			continue
		}
		for p := w.p; len(p) > 0; { // packed
			var e wfield
			switch e.wt = wireType(f.typ); e.wt {
			case 0:
				v, n := uvarint(p)
				if n <= 0 {
					return errWire
				}
				e.v, p = v, p[n:]
			case 1:
				if len(p) < 8 {
					return errWire
				}
				e.v, p = le64(p), p[8:]
			case 5:
				if len(p) < 4 {
					return errWire
				}
				e.v, p = uint64(le32(p)), p[4:]
			}
			if !first {
				t.putB(',')
			}
			first = false
			if err := t.value(f, e, depth); err != nil {
				return err
			}
		}
	}
	t.putB(']')
	return nil
}

// entry is a map entry's key and value (found: there).
func entry(e []byte, kf, vf *field) (k, v wfield, hasK, hasV bool, err error) {
	for i := 0; i < len(e); {
		w, next, err := nextField(e, i)
		if err != nil {
			return k, v, false, false, err
		}
		i = next
		switch {
		case w.num == 1 && kf != nil && fits(kf, w):
			k, hasK = w, true
		case w.num == 2 && vf != nil && fits(vf, w):
			v, hasV = w, true
		}
	}
	return
}

func sameKey(a, b wfield) bool {
	if a.wt == 2 {
		return string(a.p) == string(b.p)
	}
	return a.v == b.v
}

// mapField writes a map's entries as an object (a key given twice: its last entry).
func (t *transcoder) mapField(f *field, b []byte, depth int) error {
	kf, vf := f.msg.byNum(1), f.msg.byNum(2)
	if kf == nil || vf == nil {
		return errDescriptor
	}
	t.putB('{')
	first := true
	for i := 0; i < len(b); {
		w, next, _ := nextField(b, i)
		i = next
		if w.num != f.num || w.wt != 2 {
			continue
		}
		k, v, _, hasV, err := entry(w.p, kf, vf)
		if err != nil {
			return err
		}
		later := false
		for j := i; j < len(b) && !later; {
			x, nx, _ := nextField(b, j)
			j = nx
			if x.num == f.num && x.wt == 2 {
				if k2, _, _, _, err := entry(x.p, kf, vf); err == nil && sameKey(k, k2) {
					later = true
				}
			}
		}
		if later {
			continue
		}
		if !first {
			t.putB(',')
		}
		first = false
		if kf.typ == tString {
			if err := t.quote(k.p); err != nil {
				return err
			}
		} else {
			t.putB('"')
			t.scalar(kf, k, false)
			t.putB('"')
		}
		t.putB(':')
		if !hasV {
			v = wfield{wt: wireType(vf.typ)}
			if vf.typ == tMessage {
				v.p = nil
			}
		}
		if err := t.value(vf, v, depth); err != nil {
			return err
		}
	}
	t.putB('}')
	return nil
}

// value writes one value of f.
func (t *transcoder) value(f *field, w wfield, depth int) error {
	switch f.typ {
	case tMessage:
		if f.msg == nil {
			return typeMissing(f)
		}
		return t.message(f.msg, w.p, depth+1)
	case tString:
		return t.quote(w.p)
	case tBytes:
		t.putB('"')
		n := base64.StdEncoding.EncodedLen(len(w.p))
		if !t.over && t.n+n <= len(t.o) {
			base64.StdEncoding.Encode(t.o[t.n:], w.p)
		} else {
			t.over = true
		}
		t.n += n
		t.putB('"')
	case tEnum:
		if f.enum == nil {
			return typeMissing(f)
		}
		if name, ok := f.enum.names[int32(w.v)]; ok {
			t.putB('"')
			t.putS(name)
			t.putB('"')
		} else {
			t.put(strconv.AppendInt(t.num[:0], int64(int32(w.v)), 10))
		}
	case tGroup:
		return errGroup
	default:
		t.scalar(f, w, true)
	}
	return nil
}

func typeMissing(f *field) error {
	return &missingError{f.name, f.typeName}
}

type missingError struct{ field, typ string }

func (e *missingError) Error() string {
	return "proto: " + e.field + "'s type " + e.typ + " is not in its schemas"
}

// scalar writes a number or bool (quoted64: 64-bit integers as strings, as protojson does).
func (t *transcoder) scalar(f *field, w wfield, quoted64 bool) {
	b := t.num[:0]
	q := false
	switch f.typ {
	case tBool:
		if w.v != 0 {
			b = append(b, "true"...)
		} else {
			b = append(b, "false"...)
		}
	case tInt32, tEnum:
		b = strconv.AppendInt(b, int64(int32(w.v)), 10)
	case tSint32:
		b = strconv.AppendInt(b, int64(int32(uint32(w.v)>>1)^-int32(w.v&1)), 10)
	case tSfixed32:
		b = strconv.AppendInt(b, int64(int32(uint32(w.v))), 10)
	case tUint32, tFixed32:
		b = strconv.AppendUint(b, uint64(uint32(w.v)), 10)
	case tInt64, tSfixed64:
		b, q = strconv.AppendInt(b, int64(w.v), 10), true
	case tSint64:
		b, q = strconv.AppendInt(b, int64(w.v>>1)^-int64(w.v&1), 10), true
	case tUint64, tFixed64:
		b, q = strconv.AppendUint(b, w.v, 10), true
	case tFloat:
		b = appendFloat(b, float64(math.Float32frombits(uint32(w.v))), 32)
	case tDouble:
		b = appendFloat(b, math.Float64frombits(w.v), 64)
	}
	if q && quoted64 {
		t.putB('"')
		t.put(b)
		t.putB('"')
		return
	}
	t.put(b)
}

// appendFloat is protojson's: NaN and the infinities as strings, exponents only for very large and small values.
func appendFloat(out []byte, n float64, bits int) []byte {
	switch {
	case math.IsNaN(n):
		return append(out, `"NaN"`...)
	case math.IsInf(n, 1):
		return append(out, `"Infinity"`...)
	case math.IsInf(n, -1):
		return append(out, `"-Infinity"`...)
	}
	f := byte('f')
	if a := math.Abs(n); a != 0 {
		if bits == 64 && (a < 1e-6 || a >= 1e21) || bits == 32 && (float32(a) < 1e-6 || float32(a) >= 1e21) {
			f = 'e'
		}
	}
	out = strconv.AppendFloat(out, n, f, -1, bits)
	if f == 'e' {
		if k := len(out); k >= 4 && out[k-4] == 'e' && out[k-3] == '-' && out[k-2] == '0' {
			out[k-2] = out[k-1]
			out = out[:k-1]
		}
	}
	return out
}

const hexDigits = "0123456789abcdef"

// quote writes s as a JSON string (s must be UTF-8).
func (t *transcoder) quote(s []byte) error {
	if !utf8.Valid(s) {
		return errUTF8
	}
	t.putB('"')
	from := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		t.put(s[from:i])
		from = i + 1
		switch c {
		case '"', '\\':
			t.putB('\\')
			t.putB(c)
		case '\n':
			t.putS(`\n`)
		case '\r':
			t.putS(`\r`)
		case '\t':
			t.putS(`\t`)
		case '\b':
			t.putS(`\b`)
		case '\f':
			t.putS(`\f`)
		default:
			t.putS(`\u00`)
			t.putB(hexDigits[c>>4])
			t.putB(hexDigits[c&15])
		}
	}
	t.put(s[from:])
	t.putB('"')
	return nil
}
