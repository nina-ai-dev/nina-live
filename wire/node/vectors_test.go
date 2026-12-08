package node

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// Captured vectors (testdata/vectors.txt: a name, a frame as whatsmeow's encoder wrote it, its JSON form) pin the codec
// without whatsmeow: each frame reads as its JSON, and its JSON written and read again is the same JSON.
func TestCapturedVectors(t *testing.T) {
	f, err := os.Open("testdata/vectors.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := NewTranscoder(1 << 20)
	out, back := make([]byte, 1<<16), make([]byte, 1<<16)
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	count := 0
	for sc.Scan() {
		name, rest, _ := strings.Cut(sc.Text(), " ")
		hx, doc, _ := strings.Cut(rest, " ")
		frame, err := hex.DecodeString(hx)
		if err != nil {
			t.Fatal(name, err)
		}
		n, err := tr.BinaryToJSON(frame, out)
		if err != nil || string(out[:n]) != doc {
			t.Errorf("%s: %s %v\nwant %s", name, out[:n], err, doc)
			continue
		}
		m, err := tr.JSONToBinary([]byte(doc), back)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		k, err := tr.BinaryToJSON(back[:m], out)
		if err != nil || string(out[:k]) != doc {
			t.Errorf("%s: written and read again: %s %v", name, out[:k], err)
		}
		if !bytes.Equal(back[:m], frame) { // the JSON keeps the frame's order: the same bytes come back
			t.Errorf("%s: written as\n%x\nthe capture is\n%x", name, back[:m], frame)
		}
		count++
	}
	if count < 10 {
		t.Errorf("%d vectors", count)
	}
}

// A compressed frame inflating past the transcoder's limit is refused (crypt.ErrInflated), not read.
func TestAFramePastItsInflateLimit(t *testing.T) {
	text := bytes.Repeat([]byte("the quick brown fox "), 5000)
	var z bytes.Buffer
	z.WriteByte(2)
	zw := zlib.NewWriter(&z)
	zw.Write(text)
	zw.Close()
	tr := NewTranscoder(len(text) - 1)
	if _, err := tr.BinaryToJSON(z.Bytes(), make([]byte, 16)); err != errInflated {
		t.Errorf("past the transcoder's limit: %v", err)
	}
}
