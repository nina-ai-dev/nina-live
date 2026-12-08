package node

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// XMPP's own form: one element, its attributes in order, its content child elements or text. Names are kept as
// written (a prefix stays part of the name: "stream:features", "xmlns:stream"), so a stanza comes back as it went.
// Raw bytes as content are written as their base64 text (XML has no bytes); read back, text is text.

var (
	errXMLMixed = errors.New("node: an XML element with both text and elements")
	errXMLOne   = errors.New("node: not one XML element")
)

// DecodeXML reads one element.
func DecodeXML(b []byte) (Node, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = true
	var stack []*Node
	var texts [][]byte
	var root *Node
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Node{}, err
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if root != nil && len(stack) == 0 {
				return Node{}, errXMLOne
			}
			if len(stack) >= maxDepth {
				return Node{}, errDeep
			}
			n := &Node{Tag: xmlName(e.Name)}
			for _, a := range e.Attr {
				n.Attrs = append(n.Attrs, Attr{xmlName(a.Name), a.Value})
			}
			stack = append(stack, n)
			texts = append(texts, nil)
		case xml.EndElement:
			if len(stack) == 0 || xmlName(e.Name) != stack[len(stack)-1].Tag {
				return Node{}, errXMLOne
			}
			n, text := stack[len(stack)-1], string(texts[len(texts)-1])
			stack, texts = stack[:len(stack)-1], texts[:len(texts)-1]
			if _, kids := n.Content.([]Node); kids && strings.TrimSpace(text) != "" {
				return Node{}, errXMLMixed
			} else if !kids && text != "" {
				n.Content = text
			}
			if len(stack) == 0 {
				root = n
				continue
			}
			p := stack[len(stack)-1]
			if strings.TrimSpace(string(texts[len(texts)-1])) != "" {
				return Node{}, errXMLMixed
			}
			kids, _ := p.Content.([]Node)
			p.Content = append(kids, *n)
		case xml.CharData:
			if len(stack) == 0 {
				if len(bytes.TrimSpace(e)) > 0 {
					return Node{}, errXMLOne
				}
				continue
			}
			texts[len(texts)-1] = append(texts[len(texts)-1], e...)
		}
	}
	if root == nil || len(stack) > 0 {
		return Node{}, errXMLOne
	}
	return *root, nil
}

func xmlName(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

// EncodeXML writes the node as one element.
func EncodeXML(n Node) ([]byte, error) {
	var b bytes.Buffer
	if err := writeXML(&b, n, 0); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeXML(b *bytes.Buffer, n Node, depth int) error {
	if depth > maxDepth {
		return errDeep
	}
	b.WriteByte('<')
	b.WriteString(n.Tag)
	for _, a := range n.Attrs {
		b.WriteByte(' ')
		b.WriteString(a.Key)
		b.WriteString(`="`)
		xml.EscapeText(b, []byte(a.Value))
		b.WriteByte('"')
	}
	switch c := n.Content.(type) {
	case nil:
		b.WriteString("/>")
		return nil
	case []Node:
		b.WriteByte('>')
		for _, k := range c {
			if err := writeXML(b, k, depth+1); err != nil {
				return err
			}
		}
	case []byte:
		b.WriteByte('>')
		b.WriteString(base64.StdEncoding.EncodeToString(c))
	case string:
		b.WriteByte('>')
		xml.EscapeText(b, []byte(c))
	default:
		return errContent
	}
	b.WriteString("</")
	b.WriteString(n.Tag)
	b.WriteByte('>')
	return nil
}
