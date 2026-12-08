package sock

import (
	"bufio"
	"bytes"
	"testing"
)

// frame is a server's unmasked frame: fin, its opcode, its payload (under 126 bytes).
func frame(fin bool, op byte, p string) []byte {
	b0 := op
	if fin {
		b0 |= 0x80
	}
	return append([]byte{b0, byte(len(p))}, p...)
}

// A message whose last frame is an empty continuation with FIN (gorilla's server sends a large write so) ends there:
// message gives it whole, and the next message after it. CONTROL: an empty message of its own is skipped, as before.
func TestAMessageEndingInAnEmptyFrame(t *testing.T) {
	var s []byte
	s = append(s, frame(false, 1, "hello, ")...)
	s = append(s, frame(false, 0, "world")...)
	s = append(s, frame(true, 0, "")...)
	s = append(s, frame(true, 1, "")...) // an empty message
	s = append(s, frame(true, 1, "next")...)
	w := &ws{br: bufio.NewReader(bytes.NewReader(s)), ended: true}
	var buf []byte
	for _, want := range []string{"hello, world", "next"} {
		got, _, err := w.message(&buf, 1<<10)
		if err != nil || string(got) != want {
			t.Fatalf("message: %q, %v; want %q", got, err, want)
		}
	}
}
