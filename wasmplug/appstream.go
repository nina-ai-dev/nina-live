package wasmplug

// The app's streams: a service placed at app://NAME is a stream the application she runs in opens (Nina Pocket: a USB
// accessory whose model is NAME, the chair's cable, s-6c148504), not an address. Generic: any plugin whose plugin.yaml
// names the service (system.services) may open it as service://NAME, lines or len24 (and Noise), as any service.
// One opener for the process, set by the application (nina-live mobile SetStreams); none: not reached.

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

// StreamOpener opens the app's stream NAME: a connection, or why not (none attached: an error).
type StreamOpener interface {
	OpenStream(name string) (io.ReadWriteCloser, error)
}

var appStreams struct {
	mu sync.Mutex
	o  StreamOpener
}

// SetStreams sets the app's opener (nil: none; every app:// service then not reached).
func SetStreams(o StreamOpener) {
	appStreams.mu.Lock()
	appStreams.o = o
	appStreams.mu.Unlock()
}

// dialService connects to where a service is: tcp, unix, or the app's stream.
func dialService(ctx context.Context, network, addr string) (net.Conn, error) {
	if network != "app" {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	appStreams.mu.Lock()
	o := appStreams.o
	appStreams.mu.Unlock()
	if o == nil {
		return nil, errors.New("the app opens no streams")
	}
	rw, err := o.OpenStream(addr)
	if err != nil {
		return nil, err
	}
	return streamConn{rw}, nil
}

// streamConn is an app's stream as a net.Conn: no addresses; deadlines only where the stream has them (a file).
type streamConn struct{ io.ReadWriteCloser }

type appAddr struct{}

func (appAddr) Network() string { return "app" }
func (appAddr) String() string  { return "app" }

func (streamConn) LocalAddr() net.Addr  { return appAddr{} }
func (streamConn) RemoteAddr() net.Addr { return appAddr{} }
func (c streamConn) SetDeadline(t time.Time) error {
	if f, ok := c.ReadWriteCloser.(*os.File); ok {
		f.SetDeadline(t) // a device without a poller has none: its reads end when the device does
	}
	return nil
}
func (c streamConn) SetReadDeadline(t time.Time) error  { return c.SetDeadline(t) }
func (c streamConn) SetWriteDeadline(t time.Time) error { return c.SetDeadline(t) }

// AppServices is the table of a plugin's services on the app's streams: each name it names at app://NAME.
func AppServices(names []string) map[string]string {
	m := make(map[string]string, len(names))
	for _, n := range names {
		m[n] = "app://" + n
	}
	return m
}
