package proto

// JSON to the wire form: a message's fields in number order, a oneof's after the others (as Go's Marshal writes them), each found
// among the object's members where it is. A nested message's or a string's length goes before it: 5 bytes are kept
// for it, then the bytes moved back once its length is known (its varint's own size).

import (
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"
	"unsafe"
)

// member is one of a JSON object's: its key's span (without quotes) and its value's.
type member struct{ k0, k1, v0, v1 int }

func (t *transcoder) note() {
	if t.n > t.peak {
		t.peak = t.n
	}
}

func (t *transcoder) varint(v uint64) {
	b := t.num[:0]
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	t.put(append(b, byte(v)))
}

func (t *transcoder) tag(num int32, wt int) { t.varint(uint64(num)<<3 | uint64(wt)) }

// begin keeps room for a length: where it is.
func (t *transcoder) begin() int {
	at := t.n
	if t.over || t.n+5 > len(t.o) {
		t.over = true
	}
	t.n += 5
	t.note()
	return at
}

// end writes the length of what follows at (kept by begin) and moves it back.
func (t *transcoder) end(at int) {
	t.note()
	l := t.n - at - 5
	k := 1
	for v := l; v >= 0x80; v >>= 7 {
		k++
	}
	if !t.over {
		o := t.o[at:]
		v := uint64(l)
		for i := 0; i < k; i++ {
			o[i] = byte(v) | 0x80
			v >>= 7
		}
		o[k-1] &^= 0x80
		copy(o[k:], o[5:5+l])
	}
	t.n -= 5 - k
}

func (t *transcoder) bad(m *message, d []byte, mb member, why string) error {
	return fmt.Errorf("proto: %s.%s: %s", m.full, d[mb.k0:mb.k1], why)
}

func isNull(d []byte, mb member) bool { return mb.v1-mb.v0 == 4 && string(d[mb.v0:mb.v1]) == "null" }

// encode writes the message whose object is at i: the index after it.
func (t *transcoder) encode(m *message, i, depth int) (int, error) {
	if depth > maxDepth {
		return 0, errDeep
	}
	d := t.d
	var present, oneofs uint64
	end, err := members(d, i, depth, func(mb member) error {
		f := m.byName[string(d[mb.k0:mb.k1])]
		if f == nil {
			return t.bad(m, d, mb, "no such field")
		}
		if isNull(d, mb) {
			return nil
		}
		if f.oneof >= 0 && f.oneof < 64 {
			if oneofs&(1<<f.oneof) != 0 {
				return t.bad(m, d, mb, "a second field of its oneof")
			}
			oneofs |= 1 << f.oneof
		}
		present |= bit(f.num)
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, f := range m.order {
		if present&bit(f.num) == 0 {
			continue
		}
		var at member
		n := 0
		members(d, i, depth, func(mb member) error {
			if m.byName[string(d[mb.k0:mb.k1])] == f && !isNull(d, mb) {
				at = mb
				n++
			}
			return nil
		})
		if n > 1 {
			return 0, t.bad(m, d, at, "given twice")
		}
		if n == 0 {
			continue
		}
		if err := t.field(m, f, at, depth); err != nil {
			return 0, err
		}
	}
	return end, nil
}

func (t *transcoder) field(m *message, f *field, mb member, depth int) error {
	d := t.d
	if !f.repeated {
		return t.single(m, f, mb, depth)
	}
	if f.typ == tMessage && f.msg != nil && f.msg.isMap {
		return t.encodeMap(m, f, mb, depth)
	}
	if d[mb.v0] != '[' {
		return t.bad(m, d, mb, "not an array")
	}
	count := 0
	elements(d, mb.v0, depth, func(v0, v1 int) error { count++; return nil })
	if count == 0 {
		return nil
	}
	var at int
	if f.packed {
		t.tag(f.num, 2)
		at = t.begin()
	}
	_, err := elements(d, mb.v0, depth, func(v0, v1 int) error {
		if !f.packed {
			t.tag(f.num, wireType(f.typ))
		}
		return t.encodeValue(m, f, member{mb.k0, mb.k1, v0, v1}, depth, false)
	})
	if f.packed {
		t.end(at)
	}
	return err
}

// single writes a singular field (a proto3 implicit field's default: nothing, as Go's Marshal).
func (t *transcoder) single(m *message, f *field, mb member, depth int) error {
	mark, over := t.n, t.over
	t.tag(f.num, wireType(f.typ))
	start := t.n
	if err := t.encodeValue(m, f, mb, depth, false); err != nil {
		return err
	}
	if f.implicit && t.isDefault(f, start) {
		t.note()
		t.n, t.over = mark, over
	}
	return nil
}

// isDefault: the value written from start is its field's default (zero bytes, or an empty length).
func (t *transcoder) isDefault(f *field, start int) bool {
	if t.over {
		return false // counted only: its default is rare, the need a little more
	}
	v := t.o[start:t.n]
	switch wireType(f.typ) {
	case 2:
		return len(v) == 1 && v[0] == 0
	case 0:
		return len(v) == 1 && v[0] == 0
	}
	for _, c := range v {
		if c != 0 {
			return false
		}
	}
	return true
}

// encodeValue writes one value of f (no tag; a length first where it has one). key: a map key's text (quoted).
func (t *transcoder) encodeValue(m *message, f *field, mb member, depth int, key bool) error {
	d := t.d
	v := d[mb.v0:mb.v1]
	if key && f.typ != tString { // a map key's number or bool, its quotes off
		v = d[mb.k0:mb.k1]
	}
	switch f.typ {
	case tMessage:
		if f.msg == nil {
			return typeMissing(f)
		}
		if len(v) == 0 || v[0] != '{' {
			return t.bad(m, d, mb, "not an object")
		}
		at := t.begin()
		if _, err := t.encode(f.msg, mb.v0, depth+1); err != nil {
			return err
		}
		t.end(at)
	case tString:
		s := v
		if key {
			s = d[mb.k0-1 : mb.k1+1]
		}
		if len(s) < 2 || s[0] != '"' {
			return t.bad(m, d, mb, "not a string")
		}
		at := t.begin()
		if err := t.unescape(s[1 : len(s)-1]); err != nil {
			return t.bad(m, d, mb, err.Error())
		}
		t.end(at)
	case tBytes:
		if len(v) < 2 || v[0] != '"' {
			return t.bad(m, d, mb, "not base64 text")
		}
		s := v[1 : len(v)-1]
		for len(s) > 0 && s[len(s)-1] == '=' {
			s = s[:len(s)-1]
		}
		enc := base64.RawStdEncoding
		for _, c := range s {
			switch c {
			case '-', '_':
				enc = base64.RawURLEncoding
			case '\\':
				return t.bad(m, d, mb, "base64 with escapes")
			}
		}
		n := len(s) * 6 / 8
		t.varint(uint64(n))
		if !t.over && t.n+n <= len(t.o) {
			if k, err := enc.Decode(t.o[t.n:], s); err != nil || k != n {
				return t.bad(m, d, mb, "not base64")
			}
		} else {
			t.over = true
		}
		t.n += n
		t.note()
	case tEnum:
		if f.enum == nil {
			return typeMissing(f)
		}
		if len(v) > 0 && v[0] == '"' {
			num, ok := f.enum.nums[string(v[1:len(v)-1])]
			if !ok {
				return t.bad(m, d, mb, "no such value of "+f.enum.full)
			}
			t.varint(uint64(int64(num)))
			return nil
		}
		x, ok := parseInt(v)
		if !ok || x < math.MinInt32 || x > math.MaxInt32 {
			return t.bad(m, d, mb, "not an enum's value")
		}
		t.varint(uint64(x))
	case tGroup:
		return errGroup
	default:
		return t.encodeScalar(m, f, mb, v)
	}
	return nil
}

func (t *transcoder) encodeScalar(m *message, f *field, mb member, v []byte) error {
	d := t.d
	if f.typ == tBool {
		switch string(v) {
		case "true":
			t.varint(1)
		case "false":
			t.varint(0)
		default:
			return t.bad(m, d, mb, "not a bool")
		}
		return nil
	}
	if len(v) >= 2 && v[0] == '"' { // a number may be quoted
		v = v[1 : len(v)-1]
	}
	switch f.typ {
	case tFloat, tDouble:
		var x float64
		switch string(v) {
		case "NaN":
			x = math.NaN()
		case "Infinity":
			x = math.Inf(1)
		case "-Infinity":
			x = math.Inf(-1)
		default:
			var err error
			if x, err = strconv.ParseFloat(view(v), 64); err != nil {
				return t.bad(m, d, mb, "not a number")
			}
		}
		if f.typ == tFloat {
			if !math.IsInf(x, 0) && !math.IsNaN(x) && math.Abs(x) > math.MaxFloat32 {
				return t.bad(m, d, mb, "out of a float's range")
			}
			t.fixed32(math.Float32bits(float32(x)))
		} else {
			t.fixed64(math.Float64bits(x))
		}
		return nil
	case tUint32, tFixed32, tUint64, tFixed64:
		x, ok := parseUint(v)
		if !ok || (f.typ == tUint32 || f.typ == tFixed32) && x > math.MaxUint32 {
			return t.bad(m, d, mb, "not an unsigned integer in range")
		}
		switch f.typ {
		case tFixed32:
			t.fixed32(uint32(x))
		case tFixed64:
			t.fixed64(x)
		default:
			t.varint(x)
		}
		return nil
	}
	x, ok := parseInt(v)
	if !ok || (f.typ == tInt32 || f.typ == tSint32 || f.typ == tSfixed32) && (x < math.MinInt32 || x > math.MaxInt32) {
		return t.bad(m, d, mb, "not an integer in range")
	}
	switch f.typ {
	case tInt32, tInt64:
		t.varint(uint64(x))
	case tSint32:
		t.varint(uint64(uint32(int32(x)<<1 ^ int32(x)>>31)))
	case tSint64:
		t.varint(uint64(x<<1 ^ x>>63))
	case tSfixed32:
		t.fixed32(uint32(int32(x)))
	case tSfixed64:
		t.fixed64(uint64(x))
	}
	return nil
}

func (t *transcoder) fixed32(v uint32) {
	t.put(append(t.num[:0], byte(v), byte(v>>8), byte(v>>16), byte(v>>24)))
}

func (t *transcoder) fixed64(v uint64) {
	t.fixed32(uint32(v))
	t.fixed32(uint32(v >> 32))
}

// view is b as a string, without a copy (for strconv; an error's text is made before b changes).
func view(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) }

// parseInt reads an integer: digits, or a number with an exponent that is whole.
func parseInt(b []byte) (int64, bool) {
	if len(b) > 0 && b[0] == '-' {
		if u, ok := parseUint(b[1:]); ok && u <= 1<<63 {
			return -int64(u), true
		}
	} else if u, ok := parseUint(b); ok && u <= math.MaxInt64 {
		return int64(u), true
	}
	if x, err := strconv.ParseFloat(view(b), 64); err == nil && x == math.Trunc(x) && x >= math.MinInt64 && x < math.MaxInt64 {
		return int64(x), true
	}
	return 0, false
}

func parseUint(b []byte) (uint64, bool) {
	if len(b) == 0 || len(b) > 20 {
		goto float
	}
	{
		var x uint64
		for _, c := range b {
			if c < '0' || c > '9' {
				goto float
			}
			d := uint64(c - '0')
			if x > (math.MaxUint64-d)/10 {
				return 0, false
			}
			x = x*10 + d
		}
		return x, true
	}
float:
	if x, err := strconv.ParseFloat(view(b), 64); err == nil && x == math.Trunc(x) && x >= 0 && x < math.MaxUint64 {
		return uint64(x), true
	}
	return 0, false
}

// encodeMap writes a map's entries in its keys' order (Go's deterministic order): each round the next key.
func (t *transcoder) encodeMap(m *message, f *field, mb member, depth int) error {
	d := t.d
	if d[mb.v0] != '{' {
		return t.bad(m, d, mb, "not an object")
	}
	kf, vf := f.msg.byNum(1), f.msg.byNum(2)
	if kf == nil || vf == nil {
		return errDescriptor
	}
	var last member
	have := false
	for {
		var next member
		found := false
		_, err := members(d, mb.v0, depth, func(e member) error {
			if (!have || t.keyLess(kf, last, e)) && (!found || t.keyLess(kf, e, next)) {
				next, found = e, true
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !found {
			return nil
		}
		last, have = next, true
		t.tag(f.num, 2)
		at := t.begin()
		t.tag(1, wireType(kf.typ))
		if err := t.encodeValue(f.msg, kf, next, depth, true); err != nil {
			return err
		}
		if isNull(d, next) {
			return t.bad(m, d, next, "a map's value is null")
		}
		t.tag(2, wireType(vf.typ))
		if err := t.encodeValue(f.msg, vf, next, depth+1, false); err != nil {
			return err
		}
		t.end(at)
	}
}

// keyLess: map key a is before key b (strings bytewise, numbers by value, false before true).
func (t *transcoder) keyLess(kf *field, a, b member) bool {
	d := t.d
	ka, kb := d[a.k0:a.k1], d[b.k0:b.k1]
	switch kf.typ {
	case tString:
		return string(ka) < string(kb)
	case tBool:
		return string(ka) == "false" && string(kb) == "true"
	case tUint32, tUint64, tFixed32, tFixed64:
		x, _ := parseUint(ka)
		y, _ := parseUint(kb)
		return x < y
	}
	x, _ := parseInt(ka)
	y, _ := parseInt(kb)
	return x < y
}

// unescape writes a JSON string's inside, unescaped (it must be UTF-8).
func (t *transcoder) unescape(s []byte) error {
	if !utf8.Valid(s) {
		return errUTF8
	}
	from := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		t.put(s[from:i])
		if i++; i >= len(s) {
			return errJSON
		}
		switch s[i] {
		case '"', '\\', '/':
			t.putB(s[i])
		case 'b':
			t.putB('\b')
		case 'f':
			t.putB('\f')
		case 'n':
			t.putB('\n')
		case 'r':
			t.putB('\r')
		case 't':
			t.putB('\t')
		case 'u':
			r, ok := hex4(s, i+1)
			if !ok {
				return errJSON
			}
			i += 4
			if r >= 0xd800 && r < 0xdc00 && i+6 < len(s) && s[i+1] == '\\' && s[i+2] == 'u' {
				if r2, ok := hex4(s, i+3); ok && r2 >= 0xdc00 && r2 < 0xe000 {
					r = (r-0xd800)<<10 | (r2 - 0xdc00) + 0x10000
					i += 6
				}
			}
			t.put(utf8.AppendRune(t.num[:0], r))
		default:
			return errJSON
		}
		from = i + 1
	}
	t.put(s[from:])
	return nil
}

func hex4(s []byte, i int) (rune, bool) {
	if i+4 > len(s) {
		return 0, false
	}
	var r rune
	for _, c := range s[i : i+4] {
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			r = r<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	return r, true
}

// ---- JSON scanned in place (as wire/node's) ----

func skipWS(d []byte, i int) int {
	for i < len(d) && (d[i] == ' ' || d[i] == '\t' || d[i] == '\n' || d[i] == '\r') {
		i++
	}
	return i
}

func skipValue(d []byte, i, depth int) (int, error) {
	if i >= len(d) {
		return 0, errJSON
	}
	switch c := d[i]; {
	case c == '"':
		for j := i + 1; j < len(d); j++ {
			switch d[j] {
			case '\\':
				j++
			case '"':
				return j + 1, nil
			}
		}
		return 0, errJSON
	case c == '{':
		return members(d, i, depth+1, nil)
	case c == '[':
		return elements(d, i, depth+1, nil)
	case c == 't' || c == 'f' || c == 'n' || c == '-' || c >= '0' && c <= '9':
		j := i
		for j < len(d) && (d[j] >= 'a' && d[j] <= 'z' || d[j] >= '0' && d[j] <= '9' || d[j] == '-' || d[j] == '+' || d[j] == '.' || d[j] == 'E') {
			j++
		}
		switch w := string(d[i:j]); {
		case w == "true" || w == "false" || w == "null":
		case c == '-' || c >= '0' && c <= '9':
		default:
			return 0, errJSON
		}
		return j, nil
	}
	return 0, errJSON
}

// members calls f with each member of the object at i; the index after it.
func members(d []byte, i, depth int, f func(member) error) (int, error) {
	if depth > maxDepth {
		return 0, errDeep
	}
	i = skipWS(d, i+1)
	if i < len(d) && d[i] == '}' {
		return i + 1, nil
	}
	for {
		if i >= len(d) || d[i] != '"' {
			return 0, errJSON
		}
		ke, err := skipValue(d, i, depth)
		if err != nil {
			return 0, err
		}
		m := member{k0: i + 1, k1: ke - 1}
		i = skipWS(d, ke)
		if i >= len(d) || d[i] != ':' {
			return 0, errJSON
		}
		m.v0 = skipWS(d, i+1)
		if m.v1, err = skipValue(d, m.v0, depth); err != nil {
			return 0, err
		}
		if f != nil {
			if err := f(m); err != nil {
				return 0, err
			}
		}
		i = skipWS(d, m.v1)
		if i >= len(d) {
			return 0, errJSON
		}
		if d[i] == '}' {
			return i + 1, nil
		}
		if d[i] != ',' {
			return 0, errJSON
		}
		i = skipWS(d, i+1)
	}
}

// elements calls f with each element of the array at i; the index after it.
func elements(d []byte, i, depth int, f func(v0, v1 int) error) (int, error) {
	if depth > maxDepth {
		return 0, errDeep
	}
	i = skipWS(d, i+1)
	if i < len(d) && d[i] == ']' {
		return i + 1, nil
	}
	for {
		v0 := i
		v1, err := skipValue(d, v0, depth)
		if err != nil {
			return 0, err
		}
		if f != nil {
			if err := f(v0, v1); err != nil {
				return 0, err
			}
		}
		i = skipWS(d, v1)
		if i >= len(d) {
			return 0, errJSON
		}
		if d[i] == ']' {
			return i + 1, nil
		}
		if d[i] != ',' {
			return 0, errJSON
		}
		i = skipWS(d, i+1)
	}
}
