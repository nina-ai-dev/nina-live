// Package node is Nina's node layer: the XMPP-style stanza (a tag, its attributes, its content) and its forms on the
// wire. The binary-XMPP form (a token dictionary, JIDs in their own forms, packed digits, an optional zlib flag) is
// the one WhatsApp and Messenger share; XML is XMPP's own; JSON is the form a module sees (wasmplug's node_* and a
// socket's frames). Nothing here is a service's: no URLs, no logins, no meanings of tags.
//
// A Transcoder converts between the binary form and JSON straight, without allocating (a socket's frames); Node is
// the same stanza as a Go value, for Go code (it allocates as Go values do).
package node

import (
	"encoding/base64"
	"errors"
)

// Attr is one of a node's attributes, in order.
type Attr struct{ Key, Value string }

// Node is a stanza. Content is nil, []Node, []byte (raw bytes) or string (text: a token, packed digits, a JID).
type Node struct {
	Tag     string
	Attrs   []Attr
	Content any
}

// Attr is the value of its attribute key ("" when it has none).
func (n Node) Attr(key string) string {
	for _, a := range n.Attrs {
		if a.Key == key {
			return a.Value
		}
	}
	return ""
}

// Children is its content when that is nodes.
func (n Node) Children() []Node {
	c, _ := n.Content.([]Node)
	return c
}

var errContent = errors.New("node: content is nil, []Node, []byte or string")

// MarshalJSON writes the node's JSON form.
func (n Node) MarshalJSON() ([]byte, error) { return n.appendJSON(nil, 0) }

func (n Node) appendJSON(b []byte, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, errDeep
	}
	b = append(b, `{"tag":`...)
	b = appendQuoted(b, n.Tag)
	if len(n.Attrs) > 0 {
		b = append(b, `,"attrs":{`...)
		for i, a := range n.Attrs {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendQuoted(b, a.Key)
			b = append(b, ':')
			b = appendQuoted(b, a.Value)
		}
		b = append(b, '}')
	}
	switch c := n.Content.(type) {
	case nil:
	case []Node:
		b = append(b, `,"content":[`...)
		for i, k := range c {
			if i > 0 {
				b = append(b, ',')
			}
			var err error
			if b, err = k.appendJSON(b, depth+1); err != nil {
				return nil, err
			}
		}
		b = append(b, ']')
	case []byte:
		b = append(b, `,"content":{"b64":"`...)
		b = base64.StdEncoding.AppendEncode(b, c)
		b = append(b, `"}`...)
	case string:
		b = append(b, `,"content":`...)
		b = appendQuoted(b, c)
	default:
		return nil, errContent
	}
	return append(b, '}'), nil
}

func appendQuoted(b []byte, s string) []byte {
	t := Transcoder{o: b[len(b):cap(b)]}
	t.quote(view(s))
	if t.n <= len(t.o) {
		return b[:len(b)+t.n]
	}
	t = Transcoder{o: make([]byte, t.n)}
	t.quote(view(s))
	return append(b, t.o...)
}

// UnmarshalJSON reads the node's JSON form.
func (n *Node) UnmarshalJSON(doc []byte) error {
	i := skipWS(doc, 0)
	end, err := skipValue(doc, i, 0)
	if err != nil {
		return err
	}
	if skipWS(doc, end) != len(doc) {
		return errJSON
	}
	*n, err = readNode(doc, i, 1)
	return err
}

func readNode(d []byte, i, depth int) (Node, error) {
	var n Node
	if depth > maxDepth {
		return n, errDeep
	}
	if i >= len(d) || d[i] != '{' {
		return n, errJSON
	}
	hasTag := false
	_, err := members(d, i, depth, func(m member) error {
		key, err := unescape(nil, d[m.k0:m.k1])
		if err != nil {
			return err
		}
		switch string(key) {
		case "tag":
			if d[m.v0] != '"' {
				return errJSON
			}
			s, err := unescape(nil, d[m.v0+1:m.v1-1])
			n.Tag, hasTag = string(s), true
			return err
		case "attrs":
			if d[m.v0] == 'n' {
				return nil
			}
			if d[m.v0] != '{' {
				return errJSON
			}
			_, err := members(d, m.v0, depth, func(a member) error {
				if d[a.v0] == 'n' {
					return nil
				}
				k, err := unescape(nil, d[a.k0:a.k1])
				if err != nil {
					return err
				}
				v := d[a.v0:a.v1]
				switch d[a.v0] {
				case '"':
					if v, err = unescape(nil, v[1:len(v)-1]); err != nil {
						return err
					}
				case '{', '[':
					return errJSON
				}
				n.Attrs = append(n.Attrs, Attr{string(k), string(v)})
				return nil
			})
			return err
		case "content":
			switch d[m.v0] {
			case 'n':
			case '[':
				kids := []Node{}
				_, err := elements(d, m.v0, depth, func(e0, _ int) error {
					k, err := readNode(d, e0, depth+1)
					kids = append(kids, k)
					return err
				})
				n.Content = kids
				return err
			case '"':
				s, err := unescape(nil, d[m.v0+1:m.v1-1])
				n.Content = string(s)
				return err
			case '{':
				var raw []byte
				found := false
				_, err := members(d, m.v0, depth, func(b member) error {
					if string(d[b.k0:b.k1]) != "b64" || d[b.v0] != '"' {
						return nil
					}
					s, err := unescape(nil, d[b.v0+1:b.v1-1])
					if err != nil {
						return err
					}
					enc := base64.StdEncoding
					if len(s)%4 != 0 {
						enc = base64.RawStdEncoding
					}
					raw, err = enc.DecodeString(string(s))
					if raw == nil {
						raw = []byte{}
					}
					found = true
					return err
				})
				if err == nil && !found {
					err = errB64
				}
				n.Content = raw
				return err
			default:
				n.Content = string(d[m.v0:m.v1])
			}
		}
		return nil
	})
	if err == nil && !hasTag {
		err = errJSON
	}
	return n, err
}

// DecodeBinary reads a frame (its flags byte first; 2: the rest zlib-compressed) as a node.
func DecodeBinary(frame []byte) (Node, error) {
	t := NewTranscoder(64 << 20)
	b, err := t.grow(func(out []byte) (int, error) { return t.BinaryToJSON(frame, out) }, 2*len(frame)+64)
	if err != nil {
		return Node{}, err
	}
	var n Node
	return n, n.UnmarshalJSON(b)
}

// EncodeBinary writes a node as a frame (flags byte 0: uncompressed), as whatsmeow's Marshal does.
func EncodeBinary(n Node) ([]byte, error) {
	doc, err := n.MarshalJSON()
	if err != nil {
		return nil, err
	}
	t := NewTranscoder(0)
	return t.grow(func(out []byte) (int, error) { return t.JSONToBinary(doc, out) }, len(doc)+16)
}

// grow calls f with a buffer of size, once more with the size it needs when that is too small.
func (t *Transcoder) grow(f func(out []byte) (int, error), size int) ([]byte, error) {
	out := make([]byte, size)
	n, err := f(out)
	if s, ok := err.(*ShortError); ok {
		out = make([]byte, s.Need)
		n, err = f(out)
	}
	if err != nil {
		return nil, err
	}
	return out[:n], nil
}
