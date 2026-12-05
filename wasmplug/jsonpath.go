package wasmplug

import (
	"errors"
	"strconv"
	"unicode/utf8"
)

// Lookup finds the value at path in a JSON document and writes it into out: a string unquoted, anything else as its
// JSON. Path is member names and array indexes joined by dots ("result.list.3.code"; "" the whole document); a path
// ending in "#" is the count of an array's elements or an object's members. It allocates nothing (a scan in place).
func Lookup(doc, path, out []byte) (int, error) {
	count := len(path) > 0 && path[len(path)-1] == '#'
	if count {
		path = path[:len(path)-1]
		if len(path) > 0 && path[len(path)-1] == '.' {
			path = path[:len(path)-1]
		}
	}
	i := ws(doc, 0)
	for len(path) > 0 {
		seg := path
		for k := range path {
			if path[k] == '.' {
				seg = path[:k]
				break
			}
		}
		path = path[len(seg):]
		if len(path) > 0 {
			path = path[1:]
		}
		var ok bool
		if i, ok = member(doc, i, seg); !ok {
			return 0, errMissing
		}
	}
	if i >= len(doc) {
		return 0, errMissing
	}
	if count {
		n, ok := members(doc, i)
		if !ok {
			return 0, errors.New("json: not an array or object")
		}
		var nb [20]byte
		return copyOut(out, strconv.AppendInt(nb[:0], int64(n), 10))
	}
	end := skip(doc, i)
	if end < 0 {
		return 0, errBad
	}
	if doc[i] == '"' {
		return unquote(out, doc[i+1:end-1])
	}
	return copyOut(out, doc[i:end])
}

var (
	errMissing = errors.New("json: no such value")
	errBad     = errors.New("json: not JSON")
	errSmall   = errors.New("json: its buffer is too small")
)

func copyOut(out, v []byte) (int, error) {
	if len(v) > len(out) {
		return 0, errSmall
	}
	return copy(out, v), nil
}

func ws(d []byte, i int) int {
	for i < len(d) && (d[i] == ' ' || d[i] == '\n' || d[i] == '\r' || d[i] == '\t') {
		i++
	}
	return i
}

// skip: the index after the value at i (-1: not JSON).
func skip(d []byte, i int) int {
	if i >= len(d) {
		return -1
	}
	switch d[i] {
	case '"':
		for i++; i < len(d); i++ {
			switch d[i] {
			case '\\':
				i++
			case '"':
				return i + 1
			}
		}
		return -1
	case '{', '[':
		depth := 0
		for i < len(d) {
			switch d[i] {
			case '"':
				j := skip(d, i)
				if j < 0 {
					return -1
				}
				i = j
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
			i++
		}
		return -1
	}
	for i < len(d) {
		switch d[i] {
		case ',', '}', ']', ' ', '\n', '\r', '\t':
			return i
		}
		i++
	}
	return i
}

// member: the start of seg's value in the object or array at i.
func member(d []byte, i int, seg []byte) (int, bool) {
	if i >= len(d) {
		return 0, false
	}
	switch d[i] {
	case '{':
		i = ws(d, i+1)
		for i < len(d) && d[i] == '"' {
			kend := skip(d, i)
			if kend < 0 {
				return 0, false
			}
			key := d[i+1 : kend-1]
			i = ws(d, kend)
			if i >= len(d) || d[i] != ':' {
				return 0, false
			}
			i = ws(d, i+1)
			if string(key) == string(seg) { // no allocation: a comparison
				return i, true
			}
			if i = skip(d, i); i < 0 {
				return 0, false
			}
			if i = ws(d, i); i < len(d) && d[i] == ',' {
				i = ws(d, i+1)
				continue
			}
			return 0, false
		}
	case '[':
		want, err := strconv.Atoi(string(seg))
		if err != nil || want < 0 {
			return 0, false
		}
		i = ws(d, i+1)
		for k := 0; i < len(d) && d[i] != ']'; k++ {
			if k == want {
				return i, true
			}
			if i = skip(d, i); i < 0 {
				return 0, false
			}
			if i = ws(d, i); i < len(d) && d[i] == ',' {
				i = ws(d, i+1)
			}
		}
	}
	return 0, false
}

// members: how many elements or members the array or object at i has.
func members(d []byte, i int) (int, bool) {
	if i >= len(d) || (d[i] != '{' && d[i] != '[') {
		return 0, false
	}
	obj := d[i] == '{'
	i = ws(d, i+1)
	n := 0
	for i < len(d) && d[i] != '}' && d[i] != ']' {
		if obj { // its name and colon
			if i = skip(d, i); i < 0 {
				return 0, false
			}
			if i = ws(d, i); i >= len(d) || d[i] != ':' {
				return 0, false
			}
			i = ws(d, i+1)
		}
		if i = skip(d, i); i < 0 {
			return 0, false
		}
		n++
		if i = ws(d, i); i < len(d) && d[i] == ',' {
			i = ws(d, i+1)
		}
	}
	return n, true
}

// unquote writes a JSON string's content (without its quotes) into out, its escapes read.
func unquote(out, s []byte) (int, error) {
	n := 0
	put := func(b ...byte) bool {
		if n+len(b) > len(out) {
			return false
		}
		n += copy(out[n:], b)
		return true
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			if n >= len(out) {
				return 0, errSmall
			}
			out[n] = c
			n++
			continue
		}
		if i++; i >= len(s) {
			return 0, errBad
		}
		var r rune
		switch s[i] {
		case 'n':
			r = '\n'
		case 't':
			r = '\t'
		case 'r':
			r = '\r'
		case 'b':
			r = '\b'
		case 'f':
			r = '\f'
		case 'u':
			if i+4 >= len(s) {
				return 0, errBad
			}
			v, err := strconv.ParseUint(string(s[i+1:i+5]), 16, 32)
			if err != nil {
				return 0, errBad
			}
			r, i = rune(v), i+4
			if r >= 0xd800 && r < 0xdc00 && i+6 < len(s) && s[i+1] == '\\' && s[i+2] == 'u' { // a surrogate pair
				if w, err := strconv.ParseUint(string(s[i+3:i+7]), 16, 32); err == nil && w >= 0xdc00 && w < 0xe000 {
					r, i = (r-0xd800)<<10+(rune(w)-0xdc00)+0x10000, i+6
				}
			}
		default: // \" \\ \/
			r = rune(s[i])
		}
		var buf [utf8.UTFMax]byte
		if !put(buf[:utf8.EncodeRune(buf[:], r)]...) {
			return 0, errSmall
		}
	}
	return n, nil
}
