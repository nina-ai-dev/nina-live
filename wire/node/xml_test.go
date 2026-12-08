package node

import (
	"reflect"
	"testing"
)

// XMPP's own form: a stanza read and written again is the same node (prefixes kept as names, attributes in order,
// escapes, text content, nested elements); raw bytes become their base64 text. CONTROLS: mixed text and elements,
// two root elements, and a mismatched end are refused.
func TestXMLRoundTrips(t *testing.T) {
	for _, doc := range []string{
		`<iq id="1" type="get" xmlns="jabber:iq:roster"><query xmlns="jabber:iq:roster"><item jid="a@b.c" name="A &amp; B &lt;3"/></query></iq>`,
		`<stream:features xmlns:stream="http://etherx.jabber.org/streams"><starttls xmlns="urn:ietf:params:xml:ns:xmpp-tls"><required/></starttls></stream:features>`,
		`<message to="ana@example.org" type="chat"><body>hello &quot;there&quot; &amp; 😀</body></message>`,
	} {
		n, err := DecodeXML([]byte(doc))
		if err != nil {
			t.Fatalf("%s: %v", doc, err)
		}
		b, err := EncodeXML(n)
		if err != nil {
			t.Fatal(err)
		}
		again, err := DecodeXML(b)
		if err != nil || !reflect.DeepEqual(again, n) {
			t.Errorf("%s:\n%s\n%v %v", doc, b, again, err)
		}
	}
	n, _ := DecodeXML([]byte(`<stream:features xmlns:stream="x"><a/></stream:features>`))
	if n.Tag != "stream:features" || n.Attrs[0].Key != "xmlns:stream" || n.Children()[0].Tag != "a" {
		t.Errorf("names: %+v", n)
	}
	b, _ := EncodeXML(Node{Tag: "data", Content: []byte{1, 2, 3}})
	if string(b) != `<data>AQID</data>` {
		t.Errorf("bytes: %s", b)
	}
	for _, bad := range []string{`<a>text<b/></a>`, `<a/><b/>`, `<a></b>`, `text`} {
		if _, err := DecodeXML([]byte(bad)); err == nil {
			t.Errorf("CONTROL: %s was read", bad)
		}
	}
}
