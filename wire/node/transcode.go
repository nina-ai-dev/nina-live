// Copyright (c) 2021 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.
//
// Derived from whatsmeow's binary/decoder.go, binary/encoder.go and binary/unpack.go (go.mau.fi/whatsmeow
// v0.0.0-20261125185702-10b99a98616e): the same format, read and written straight between its bytes and the node's
// JSON form, without a tree and without allocating. In nina-live (GPL-3.0) under the MPL-2.0, as NOTICE says.

package node

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strconv"
	"unicode/utf8"
	"unsafe"

	"github.com/nina-ai-dev/nina-live/wire/crypt"
)

// The binary-XMPP format: a node is a list (its size, then its tag, its attributes as key and value, then its
// content if the size is even); a string is a token (one byte, or a dictionary byte and an index), packed digits or
// hex (two a byte), a JID in one of its forms, or raw bytes with their length. A frame starts with a flags byte: 2
// means the rest is zlib-compressed.
//
// The node's JSON form, across a module's boundary:
//
//	{"tag": "iq", "attrs": {"id": "1", "to": "@s.whatsapp.net"}, "content": [nodes] | {"b64": "…"} | "text"}
//
// attrs and content left out when there are none. Raw bytes as content are {"b64": …}; a token, packed string or
// JID as content is "text". Attribute values are always strings (a JID as its text, jid.go); written back, a string
// that is a JID's text is written as that JID, as WhatsApp Web's own encoder does. A string's bytes that are not
// UTF-8 are kept as they are (escaping would change them), so the JSON is the format's, byte for byte.

// maxDepth: nodes nested deeper are refused (crafted input).
const maxDepth = 64

// ShortError: the output buffer is too small; Need is the size the answer needs. Never cut.
type ShortError struct{ Need int }

func (e *ShortError) Error() string { return "needs " + strconv.Itoa(e.Need) + " bytes" }

var (
	errEmpty     = errors.New("node: an empty frame")
	errInflated  = crypt.ErrInflated
	errEOF       = errors.New("node: the frame ends early")
	errLeftover  = errors.New("node: bytes left after the node")
	errDeep      = errors.New("node: nested too deep")
	errInvalid   = errors.New("node: not a node (an empty list, or a tag that is not a string)")
	errToken     = errors.New("node: an unknown token")
	errKey       = errors.New("node: an attribute's key is not a string")
	errAttrList  = errors.New("node: an attribute's value is a list")
	errJIDPart   = errors.New("node: a JID's part is not a string")
	errJIDServer = errors.New("node: a JID's server is not its form's")
	errPacked    = errors.New("node: a packed string's digit is not one")
	errJSON      = errors.New("node: not the node's JSON form")
	errB64       = errors.New("node: content {\"b64\"} is not base64")
	errLong      = errors.New("node: too long for the format")
)

// Transcoder converts frames to the JSON form and back. Made once (a socket's); its buffers are kept, so a call
// allocates nothing once they have grown to the frames it sees. Not for concurrent use.
type Transcoder struct {
	max    int            // the most a compressed frame may inflate to
	inf    crypt.Inflater // its inflater, its output kept
	d      []byte         // what is read: a frame's node, or a JSON document
	i      int
	o      []byte // the output
	n      int    // its length (past len(o): what it needs)
	depth  int
	s1, s2 [256]byte // packed strings unpacked (a JID's user and server)
	j1     [600]byte // a JID's text
	str    []byte    // a JSON string unescaped
}

// NewTranscoder: maxInflated is the most a compressed frame may inflate to.
func NewTranscoder(maxInflated int) *Transcoder { return &Transcoder{max: maxInflated} }

// view is a string's bytes, read only (a token's).
func view(s string) []byte { return unsafe.Slice(unsafe.StringData(s), len(s)) }

func (t *Transcoder) put(b []byte) {
	if t.n+len(b) <= len(t.o) {
		copy(t.o[t.n:], b)
	}
	t.n += len(b)
}

func (t *Transcoder) putS(s string) { t.put(view(s)) }

func (t *Transcoder) putB(c byte) {
	if t.n < len(t.o) {
		t.o[t.n] = c
	}
	t.n++
}

func (t *Transcoder) result() (int, error) {
	if t.n > len(t.o) {
		return 0, &ShortError{t.n}
	}
	return t.n, nil
}

// ---- the binary form to JSON ----

// BinaryToJSON writes a frame's node (its flags byte first) in the JSON form into out: its length.
func (t *Transcoder) BinaryToJSON(frame, out []byte) (int, error) {
	data, err := t.unpack(frame)
	if err != nil {
		return 0, err
	}
	t.d, t.i, t.o, t.n, t.depth = data, 0, out, 0, 0
	if err := t.node(); err != nil {
		return 0, err
	}
	if t.i != len(t.d) {
		return 0, errLeftover
	}
	return t.result()
}

// unpack is the frame's node: as it is, or inflated (flags 2: zlib, its checksum checked).
func (t *Transcoder) unpack(frame []byte) ([]byte, error) {
	if len(frame) == 0 {
		return nil, errEmpty
	}
	if frame[0]&2 == 0 {
		return frame[1:], nil
	}
	return t.inf.Zlib(frame[1:], t.max)
}

func (t *Transcoder) byte() (byte, error) {
	if t.i >= len(t.d) {
		return 0, errEOF
	}
	t.i++
	return t.d[t.i-1], nil
}

func (t *Transcoder) intN(n int) (int, error) {
	if t.i+n > len(t.d) {
		return 0, errEOF
	}
	v := 0
	for _, c := range t.d[t.i : t.i+n] {
		v = v<<8 | int(c)
	}
	t.i += n
	return v, nil
}

func (t *Transcoder) raw(n int) ([]byte, error) {
	if n < 0 || t.i+n > len(t.d) {
		return nil, errEOF
	}
	t.i += n
	return t.d[t.i-n : t.i], nil
}

func (t *Transcoder) listSize(tag byte) (int, error) {
	switch tag {
	case tListEmpty:
		return 0, nil
	case tList8:
		return t.intN(1)
	case tList16:
		return t.intN(2)
	}
	return 0, errInvalid
}

func (t *Transcoder) node() error {
	if t.depth++; t.depth > maxDepth {
		return errDeep
	}
	defer func() { t.depth-- }()
	b, err := t.byte()
	if err != nil {
		return err
	}
	size, err := t.listSize(b)
	if err != nil {
		return err
	}
	if size == 0 {
		return errInvalid
	}
	t.putS(`{"tag":`)
	if err := t.value(asTag); err != nil {
		return err
	}
	if attrs := (size - 1) >> 1; attrs > 0 {
		t.putS(`,"attrs":{`)
		for k := 0; k < attrs; k++ {
			if k > 0 {
				t.putB(',')
			}
			if err := t.value(asKey); err != nil {
				return err
			}
			t.putB(':')
			if err := t.value(asAttr); err != nil {
				return err
			}
		}
		t.putB('}')
	}
	if size%2 == 0 {
		if t.i < len(t.d) && t.d[t.i] == tListEmpty {
			t.i++ // no content
		} else {
			t.putS(`,"content":`)
			if err := t.value(asContent); err != nil {
				return err
			}
		}
	}
	t.putB('}')
	return nil
}

// What a value is read as.
const (
	asTag = iota
	asKey
	asAttr
	asContent
)

// value writes the next value as JSON: a string (quoted), a JID's text, a list of nodes or raw bytes ({"b64"}, as
// content only).
func (t *Transcoder) value(as int) error {
	tag, err := t.byte()
	if err != nil {
		return err
	}
	switch tag {
	case tListEmpty:
		switch as {
		case asAttr:
			t.putS(`""`)
			return nil
		case asContent:
			t.putS(`null`)
			return nil
		case asKey:
			return errKey
		}
		return errInvalid
	case tList8, tList16:
		if as != asContent {
			if as == asAttr {
				return errAttrList
			}
			return errInvalid
		}
		n, err := t.listSize(tag)
		if err != nil {
			return err
		}
		t.putB('[')
		for k := 0; k < n; k++ {
			if k > 0 {
				t.putB(',')
			}
			if err := t.node(); err != nil {
				return err
			}
		}
		t.putB(']')
		return nil
	case tBinary8, tBinary20, tBinary32:
		b, err := t.binary(tag)
		if err != nil {
			return err
		}
		if as == asContent {
			t.putS(`{"b64":"`)
			n := base64.StdEncoding.EncodedLen(len(b))
			if t.n+n <= len(t.o) {
				base64.StdEncoding.Encode(t.o[t.n:t.n+n], b)
			}
			t.n += n
			t.putS(`"}`)
			return nil
		}
		t.quote(b)
		return nil
	case tJIDPair, tADJID, tFBJID, tInteropJID:
		if as == asTag {
			return errInvalid
		}
		if as == asKey {
			return errKey
		}
		j, err := t.jid(tag)
		if err != nil {
			return err
		}
		t.quote(appendJID(t.j1[:0], j))
		return nil
	}
	s, err := t.token(tag, &t.s1)
	if err != nil {
		return err
	}
	t.quote(s)
	return nil
}

// binary is raw bytes after their length.
func (t *Transcoder) binary(tag byte) ([]byte, error) {
	var n int
	var err error
	switch tag {
	case tBinary8:
		n, err = t.intN(1)
	case tBinary20:
		if t.i+3 > len(t.d) {
			return nil, errEOF
		}
		n = int(t.d[t.i]&15)<<16 | int(t.d[t.i+1])<<8 | int(t.d[t.i+2])
		t.i += 3
	default:
		n, err = t.intN(4)
	}
	if err != nil {
		return nil, err
	}
	return t.raw(n)
}

// token is a string that is a token or packed (into scratch).
func (t *Transcoder) token(tag byte, scratch *[256]byte) ([]byte, error) {
	switch {
	case tag >= tDictionary0 && tag <= tDictionary3:
		i, err := t.intN(1)
		if err != nil {
			return nil, err
		}
		d := doubleByteTokens[tag-tDictionary0]
		if i >= len(d) {
			return nil, errToken
		}
		return view(d[i]), nil
	case tag == tNibble8 || tag == tHex8:
		return t.packed(tag, scratch)
	case int(tag) < len(singleByteTokens) && tag < tDictionary0:
		return view(singleByteTokens[tag]), nil
	}
	return nil, errToken
}

func (t *Transcoder) packed(tag byte, scratch *[256]byte) ([]byte, error) {
	start, err := t.byte()
	if err != nil {
		return nil, err
	}
	n := int(start & 127)
	b, err := t.raw(n)
	if err != nil {
		return nil, err
	}
	out := scratch[:0]
	for _, c := range b {
		for _, v := range [2]byte{c >> 4, c & 15} {
			var ch byte
			switch {
			case v < 10:
				ch = '0' + v
			case tag == tHex8:
				ch = 'A' + v - 10
			case v == 10:
				ch = '-'
			case v == 11:
				ch = '.'
			case v == 15:
				ch = 0
			default:
				return nil, errPacked
			}
			out = append(out, ch)
		}
	}
	if start>>7 != 0 && len(out) > 0 {
		out = out[:len(out)-1]
	}
	return out, nil
}

// part is a JID's user or server: a string (nil: an empty list).
func (t *Transcoder) part(scratch *[256]byte) ([]byte, error) {
	tag, err := t.byte()
	if err != nil {
		return nil, err
	}
	switch tag {
	case tListEmpty:
		return nil, nil
	case tBinary8, tBinary20, tBinary32:
		return t.binary(tag)
	case tList8, tList16, tJIDPair, tADJID, tFBJID, tInteropJID:
		return nil, errJIDPart
	}
	return t.token(tag, scratch)
}

func (t *Transcoder) jid(tag byte) (jid, error) {
	switch tag {
	case tJIDPair:
		user, err := t.part(&t.s1)
		if err != nil {
			return jid{}, err
		}
		server, err := t.part(&t.s2)
		if err != nil {
			return jid{}, err
		}
		if server == nil {
			return jid{}, errJIDPart
		}
		return jid{user: user, server: server}, nil
	case tADJID:
		agent, err := t.byte()
		if err != nil {
			return jid{}, err
		}
		device, err := t.byte()
		if err != nil {
			return jid{}, err
		}
		user, err := t.part(&t.s1)
		if err != nil || user == nil {
			return jid{}, errJIDPart
		}
		return adJID(user, agent, device), nil
	}
	user, err := t.part(&t.s1)
	if err != nil || user == nil {
		return jid{}, errJIDPart
	}
	device, err := t.intN(2)
	if err != nil {
		return jid{}, err
	}
	j := jid{user: user, device: uint16(device)}
	if tag == tInteropJID {
		in, err := t.intN(2)
		if err != nil {
			return jid{}, err
		}
		j.integrator = uint16(in)
	}
	if j.server, err = t.part(&t.s2); err != nil {
		return jid{}, err
	}
	if tag == tInteropJID && string(j.server) != srvInterop || tag == tFBJID && string(j.server) != srvMessenger {
		return jid{}, errJIDServer
	}
	return j, nil
}

const hexDigits = "0123456789abcdef"

// quote writes b as a JSON string: '"', '\\' and control bytes escaped, everything else as it is.
func (t *Transcoder) quote(b []byte) {
	t.putB('"')
	start := 0
	for i, c := range b {
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		t.put(b[start:i])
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
		default:
			t.putS(`\u00`)
			t.putB(hexDigits[c>>4])
			t.putB(hexDigits[c&15])
		}
		start = i + 1
	}
	t.put(b[start:])
	t.putB('"')
}

// ---- JSON to the binary form ----

// JSONToBinary writes a node in the JSON form as a frame (flags byte 0, uncompressed) into out: its length.
func (t *Transcoder) JSONToBinary(doc, out []byte) (int, error) {
	t.d, t.o, t.n, t.depth = doc, out, 0, 0
	if cap(t.str) < len(doc) {
		t.str = make([]byte, 0, len(doc))
	}
	t.putB(0)
	i, err := t.jnode(skipWS(doc, 0))
	if err != nil {
		return 0, err
	}
	if skipWS(doc, i) != len(doc) {
		return 0, errJSON
	}
	return t.result()
}

// member is one of a JSON object's: its key's span and its value's.
type member struct{ k0, k1, v0, v1 int }

// jnode writes the node whose object starts at i: the index after it.
func (t *Transcoder) jnode(i int) (int, error) {
	if t.depth++; t.depth > maxDepth {
		return 0, errDeep
	}
	defer func() { t.depth-- }()
	d := t.d
	if i >= len(d) || d[i] != '{' {
		return 0, errJSON
	}
	tag, attrs, content := member{v0: -1}, member{v0: -1}, member{v0: -1}
	end, err := members(d, i, t.depth, func(m member) error {
		switch string(d[m.k0:m.k1]) {
		case "tag":
			tag = m
		case "attrs":
			attrs = m
		case "content":
			content = m
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if tag.v0 < 0 || d[tag.v0] != '"' {
		return 0, errJSON
	}
	tagS, err := t.unquote(tag.v0, tag.v1)
	if err != nil {
		return 0, err
	}
	if string(tagS) == "0" { // whatsmeow's: an empty list, nothing more
		t.putB(tList8)
		t.putB(tListEmpty)
		return end, nil
	}
	nattrs := 0
	if attrs.v0 >= 0 && d[attrs.v0] != 'n' {
		if d[attrs.v0] != '{' {
			return 0, errJSON
		}
		if _, err := members(d, attrs.v0, t.depth, func(m member) error {
			if !emptyValue(d, m) {
				nattrs++
			}
			return nil
		}); err != nil {
			return 0, err
		}
	}
	hasContent := 0
	if content.v0 >= 0 && d[content.v0] != 'n' {
		hasContent = 1
	}
	if err := t.listStart(1 + 2*nattrs + hasContent); err != nil {
		return 0, err
	}
	if tagS, err = t.unquote(tag.v0, tag.v1); err != nil {
		return 0, err
	}
	t.writeString(tagS, false)
	if nattrs > 0 {
		if _, err := members(d, attrs.v0, t.depth, func(m member) error {
			if emptyValue(d, m) {
				return nil
			}
			if d[m.v0] == '{' || d[m.v0] == '[' {
				return errJSON
			}
			k, err := t.unquote(m.k0-1, m.k1+1)
			if err != nil {
				return err
			}
			t.writeString(k, false)
			v := d[m.v0:m.v1]
			if d[m.v0] == '"' {
				if v, err = t.unquote(m.v0, m.v1); err != nil {
					return err
				}
			}
			t.writeString(v, true)
			return nil
		}); err != nil {
			return 0, err
		}
	}
	if hasContent == 1 {
		if err := t.jcontent(content.v0, content.v1); err != nil {
			return 0, err
		}
	}
	return end, nil
}

// emptyValue: an attribute that is not written ("" or null, as whatsmeow skips them).
func emptyValue(d []byte, m member) bool {
	return d[m.v0] == 'n' || m.v1-m.v0 == 2 && d[m.v0] == '"'
}

func (t *Transcoder) jcontent(v0, v1 int) error {
	d := t.d
	switch d[v0] {
	case '[':
		n := 0
		if _, err := elements(d, v0, t.depth, func(int, int) error { n++; return nil }); err != nil {
			return err
		}
		if err := t.listStart(n); err != nil {
			return err
		}
		_, err := elements(d, v0, t.depth, func(e0, _ int) error {
			_, err := t.jnode(e0)
			return err
		})
		return err
	case '"':
		s, err := t.unquote(v0, v1)
		if err != nil {
			return err
		}
		t.writeString(s, true)
		return nil
	case '{':
		var b64 member
		b64.v0 = -1
		if _, err := members(d, v0, t.depth, func(m member) error {
			if string(d[m.k0:m.k1]) == "b64" {
				b64 = m
			}
			return nil
		}); err != nil {
			return err
		}
		if b64.v0 < 0 || d[b64.v0] != '"' {
			return errJSON
		}
		s, err := t.unquote(b64.v0, b64.v1)
		if err != nil {
			return err
		}
		return t.writeB64(s)
	}
	t.writeString(d[v0:v1], true) // a number or true/false, as its text
	return nil
}

func (t *Transcoder) writeB64(s []byte) error {
	enc := base64.StdEncoding
	if len(s)%4 != 0 {
		enc = base64.RawStdEncoding
	}
	n := enc.DecodedLen(len(s))
	if enc == base64.StdEncoding && len(s) > 0 {
		for k := len(s) - 1; k >= len(s)-2 && s[k] == '='; k-- {
			n--
		}
	}
	if err := t.byteLength(n); err != nil {
		return err
	}
	if t.n+n <= len(t.o) {
		if k, err := enc.Decode(t.o[t.n:t.n+n], s); err != nil || k != n {
			return errB64
		}
	}
	t.n += n
	return nil
}

func (t *Transcoder) listStart(n int) error {
	switch {
	case n == 0:
		t.putB(tListEmpty)
	case n < 256:
		t.putB(tList8)
		t.putB(byte(n))
	case n < 1<<16:
		t.putB(tList16)
		t.putB(byte(n >> 8))
		t.putB(byte(n))
	default:
		return errLong
	}
	return nil
}

func (t *Transcoder) byteLength(n int) error {
	switch {
	case n < 256:
		t.putB(tBinary8)
		t.putB(byte(n))
	case n < 1<<20:
		t.putB(tBinary20)
		t.putB(byte(n>>16) & 0x0f)
		t.putB(byte(n >> 8))
		t.putB(byte(n))
	case n < 1<<31-1:
		t.putB(tBinary32)
		t.putB(byte(n >> 24))
		t.putB(byte(n >> 16))
		t.putB(byte(n >> 8))
		t.putB(byte(n))
	default:
		return errLong
	}
	return nil
}

// writeString writes s as whatsmeow's writeString does (a token, packed digits or hex, raw bytes), and, where a JID
// may be (jidOK: an attribute's value, text content), a JID's text as that JID.
func (t *Transcoder) writeString(s []byte, jidOK bool) {
	if k, ok := singleIndex[string(s)]; ok {
		t.putB(k)
		return
	}
	if v, ok := doubleIndex[string(s)]; ok {
		t.putB(tDictionary0 + byte(v>>8))
		t.putB(byte(v))
		return
	}
	if packable(s, false) {
		t.writePacked(s, tNibble8)
		return
	}
	if packable(s, true) {
		t.writePacked(s, tHex8)
		return
	}
	if jidOK && bytes.IndexByte(s, '@') >= 0 && t.writeJID(s) {
		return
	}
	t.byteLength(len(s)) // s is a JSON string or a frame's part: never past the format's limit
	t.put(s)
}

func packable(s []byte, hex bool) bool {
	if len(s) > packedMax {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || !hex && (c == '-' || c == '.') || hex && c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func (t *Transcoder) writePacked(s []byte, tag byte) {
	t.putB(tag)
	n := byte((len(s) + 1) / 2)
	if len(s)%2 != 0 {
		n |= 128
	}
	t.putB(n)
	pack := func(c byte) byte {
		switch {
		case c >= '0' && c <= '9':
			return c - '0'
		case c >= 'A' && c <= 'F':
			return 10 + c - 'A'
		case c == '-':
			return 10
		case c == '.':
			return 11
		}
		return 15 // the odd length's filler
	}
	for i := 0; i+1 < len(s); i += 2 {
		t.putB(pack(s[i])<<4 | pack(s[i+1]))
	}
	if len(s)%2 != 0 {
		t.putB(pack(s[len(s)-1])<<4 | 15)
	}
}

// writeJID writes s as its JID, when s reads back as the same text from that JID's form (else false: s is written
// as raw bytes, so nothing changes on the way).
func (t *Transcoder) writeJID(s []byte) bool {
	j, ok := parseJID(s)
	if !ok {
		return false
	}
	f, back := form(j)
	if !bytes.Equal(appendJID(t.j1[:0], back), s) {
		return false
	}
	switch f {
	case formAD:
		t.putB(tADJID)
		t.putB(actualAgent(j))
		t.putB(byte(j.device))
		t.writeString(j.user, false)
	case formFB:
		t.putB(tFBJID)
		t.writeString(j.user, false)
		t.putB(byte(j.device >> 8))
		t.putB(byte(j.device))
		t.writeString(j.server, false)
	case formInterop:
		t.putB(tInteropJID)
		t.writeString(j.user, false)
		t.putB(byte(j.device >> 8))
		t.putB(byte(j.device))
		t.putB(byte(j.integrator >> 8))
		t.putB(byte(j.integrator))
		t.writeString(j.server, false)
	default:
		t.putB(tJIDPair)
		if len(j.user) == 0 {
			t.putB(tListEmpty)
		} else {
			t.writeString(j.user, false)
		}
		t.writeString(j.server, false)
	}
	return true
}

// unquote is the JSON string at d[v0:v1] (quotes included), unescaped into t.str (valid until the next unquote).
func (t *Transcoder) unquote(v0, v1 int) ([]byte, error) {
	s := t.d[v0+1 : v1-1]
	if bytes.IndexByte(s, '\\') < 0 {
		return s, nil
	}
	return unescape(t.str[:0], s)
}

// ---- JSON scanning (no allocation) ----

func skipWS(d []byte, i int) int {
	for i < len(d) && (d[i] == ' ' || d[i] == '\t' || d[i] == '\n' || d[i] == '\r') {
		i++
	}
	return i
}

// skipValue: the index after the value at i.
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

// members calls f with each member of the object at i (a key's span without its quotes); the index after it.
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

// unescape appends s (a JSON string's inside) unescaped to dst.
func unescape(dst, s []byte) ([]byte, error) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			dst = append(dst, c)
			continue
		}
		if i++; i >= len(s) {
			return nil, errJSON
		}
		switch s[i] {
		case '"', '\\', '/':
			dst = append(dst, s[i])
		case 'b':
			dst = append(dst, '\b')
		case 'f':
			dst = append(dst, '\f')
		case 'n':
			dst = append(dst, '\n')
		case 'r':
			dst = append(dst, '\r')
		case 't':
			dst = append(dst, '\t')
		case 'u':
			r, ok := hex4(s, i+1)
			if !ok {
				return nil, errJSON
			}
			i += 4
			if r < 0x80 {
				dst = append(dst, byte(r))
				continue
			}
			if r >= 0xd800 && r < 0xdc00 && i+6 < len(s) && s[i+1] == '\\' && s[i+2] == 'u' {
				if r2, ok := hex4(s, i+3); ok && r2 >= 0xdc00 && r2 < 0xe000 {
					r = (r-0xd800)<<10 | (r2 - 0xdc00) + 0x10000
					i += 6
				}
			}
			dst = utf8.AppendRune(dst, r)
		default:
			return nil, errJSON
		}
	}
	return dst, nil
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
