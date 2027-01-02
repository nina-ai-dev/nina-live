package nina

import (
	"errors"
	"io"
	"os"

	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// Streams is the app's streams as Java opens them (Accessory.java: a USB accessory whose model is the name, the
// chair's cable, s-6c148504): Open gives the stream's file descriptor, detached and now Go's to close, or -1 when
// none of that name is attached (or its permission is not given yet).
type Streams interface {
	Open(name string) int
}

// SetStreams is the app's opener (Nina.setStreams at her start): a plugin's service://NAME, placed at app://NAME for
// every service its plugin.yaml names (wasmplug appstream.go), opens the stream there. nil: none.
func SetStreams(s Streams) {
	if s == nil {
		wasmplug.SetStreams(nil)
		return
	}
	wasmplug.SetStreams(javaStreams{s})
}

type javaStreams struct{ s Streams }

func (j javaStreams) OpenStream(name string) (io.ReadWriteCloser, error) {
	fd := j.s.Open(name)
	if fd < 0 {
		return nil, errors.New("not attached")
	}
	return os.NewFile(uintptr(fd), name), nil
}
