package crypt

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"math/rand"
	"testing"
)

// The inflater reads what compress/flate writes at every level (stored, Huffman only, fixed and dynamic blocks),
// random and repetitive data, empty and large; a stream inflating past the limit is refused, and so is a cut one.
func TestTheInflaterReadsWhatFlateWrites(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	random := make([]byte, 200<<10)
	r.Read(random)
	text := bytes.Repeat([]byte("the quick brown fox jumps over the lazy dog 0123456789 "), 5000)
	mixed := append(append([]byte{}, text[:50000]...), random[:50000]...)
	var f Inflater
	for _, data := range [][]byte{nil, {'a'}, random, text, mixed, random[:300]} {
		for _, level := range []int{flate.NoCompression, flate.HuffmanOnly, flate.BestSpeed, flate.DefaultCompression, flate.BestCompression} {
			var b bytes.Buffer
			w, _ := flate.NewWriter(&b, level)
			w.Write(data)
			w.Close()
			b.Write([]byte{1, 2, 3, 4}) // what follows the stream
			f.max = 1 << 20
			out, rest, err := f.inflate(b.Bytes())
			if err != nil || !bytes.Equal(out, data) || !bytes.Equal(rest, []byte{1, 2, 3, 4}) {
				t.Errorf("%d bytes at level %d: %v, %d out, rest %v", len(data), level, err, len(out), rest)
			}
		}
	}
	var b bytes.Buffer
	w, _ := flate.NewWriter(&b, flate.DefaultCompression)
	w.Write(text)
	w.Close()
	f.max = len(text) - 1
	if _, _, err := f.inflate(b.Bytes()); err != ErrInflated {
		t.Errorf("CONTROL: past its limit: %v", err)
	}
	f.max = 1 << 20
	if _, _, err := f.inflate(b.Bytes()[:b.Len()/2]); err == nil {
		t.Error("CONTROL: a cut stream was read")
	}
	// zlib, into a caller's buffer: exact, too small (ErrShort, never cut)
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(text)
	zw.Close()
	out := make([]byte, len(text))
	if n, err := f.ZlibInto(z.Bytes(), out); err != nil || !bytes.Equal(out[:n], text) {
		t.Errorf("into its buffer: %d %v", n, err)
	}
	if _, err := f.ZlibInto(z.Bytes(), out[:len(text)-1]); err != ErrShort {
		t.Errorf("CONTROL: a buffer one byte short: %v", err)
	}
	if b, err := f.Zlib(z.Bytes(), len(text)); err != nil || !bytes.Equal(b, text) {
		t.Errorf("into its own: %v", err)
	}
	if _, err := f.Zlib(z.Bytes(), len(text)-1); err != ErrInflated {
		t.Errorf("CONTROL: its own past the limit: %v", err)
	}
}
