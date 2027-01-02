package wasmplug

import (
	"bufio"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

// fakeMPD answers as mpd does (its greeting, then each command with lines and OK, an unknown one with ACK), on a
// unix socket or TCP, and records what it heard.
func fakeMPD(t *testing.T, network, addr string) (string, *[]string) {
	t.Helper()
	l, err := net.Listen(network, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	heard := &[]string{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				c.Write([]byte("OK MPD 0.23.5\n"))
				r := bufio.NewScanner(c)
				for r.Scan() {
					*heard = append(*heard, r.Text())
					switch r.Text() {
					case "status":
						c.Write([]byte("volume: 100\nstate: play\nOK\n"))
					case "close":
						return
					default:
						c.Write([]byte("ACK [5@0] {} unknown command \"" + r.Text() + "\"\n"))
					}
				}
			}(c)
		}
	}()
	return l.Addr().String(), heard
}

// A module reaches a service its plugin.yaml names by its name alone (service://mpd), on a unix socket and on TCP as
// the deployment places it; its frames are lines, a send is one line. It learns no address.
func TestAModuleReachesItsServiceByNameInLines(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "mpd.sock")
	fakeMPD(t, "unix", sockPath)
	tcpAddr, heard := fakeMPD(t, "tcp", "127.0.0.1:0")
	spec := "service://mpd\n\nFrame: line\nPull: yes\n"
	want := "1 \n2 OK MPD 0.23.5\n2 volume: 100\n2 state: play\n2 OK\nafter close: fail sock_recv: no pulled socket 1"
	for _, where := range []string{"unix://" + sockPath, "tcp://" + tcpAddr} {
		p := loadedWith(t, Config{Services: map[string]string{"mpd": where}})
		got := tool(t, p, "pull", `{"spec": `+jsonString(spec)+`, "send": "status", "n": "5"}`)
		if got != want {
			t.Fatalf("%s:\n got %q\nwant %q", where, got, want)
		}
	}
	if len(*heard) != 1 || (*heard)[0] != "status" {
		t.Fatalf("mpd heard %q, want one line: status", *heard)
	}
}

// A service's stream may be framed len24 (bytes, a 3-byte length before each frame) instead of lines: the
// websocket's socket on a plain stream (wire/sock Config.Stream), so Noise may seal it (wire/sock stream_test.go).
func TestAServiceStreamInLen24Frames(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	heard := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var h [3]byte
		if _, err := io.ReadFull(c, h[:]); err != nil {
			return
		}
		b := make([]byte, int(h[0])<<16|int(h[1])<<8|int(h[2]))
		io.ReadFull(c, b)
		heard <- string(b)
		c.Write([]byte{0, 0, 7, 'S', ' ', '1', ' ', '+', ' ', 'a'})
	}()
	p := loadedWith(t, Config{Services: map[string]string{"chair": "tcp://" + l.Addr().String()}})
	got := tool(t, p, "pull", `{"spec": `+jsonString("service://chair\n\nFrame: len24\nPull: yes\n")+`, "send": "X 1", "n": "2"}`)
	if want := "1 \n2 S 1 + a\n"; !strings.HasPrefix(got, want) {
		t.Fatalf("got %q, want it to begin %q", got, want)
	}
	if h := <-heard; h != "X 1" {
		t.Fatalf("the service heard %q", h)
	}
}

// CONTROL: a name its deployment does not place is refused, and so is any address from the module (tcp://, unix://,
// a websocket to a local port is the old door and stays a websocket's): a module names a service, never an address.
// A service's socket says Frame: line; no other option, no header.
func TestAServiceIsOnlyANameTheDeploymentPlaces(t *testing.T) {
	tcpAddr, heard := fakeMPD(t, "tcp", "127.0.0.1:0")
	p := loadedWith(t, Config{Services: map[string]string{"mpd": "tcp://" + tcpAddr}})
	for spec, why := range map[string]string{
		"service://broker\n\nFrame: line\nPull: yes\n":                                                "no service broker here",
		"tcp://" + tcpAddr + "\n\nFrame: line\nPull: yes\n":                                           "ws:// or wss://",
		"unix:///run/mpd/socket\n\nFrame: line\nPull: yes\n":                                          "ws:// or wss://",
		"service://mpd\n\nPull: yes\n":                                                                "says `Frame: line`",
		"service://mpd\n\nFrame: message\nPull: yes\n":                                                "Frame is line or len24",
		"service://mpd\n\nFrame: line\nNoise: XX_25519_AESGCM_SHA256\nNoise-Key: k\nPull: yes\n":      "len24's",
		"service://mpd\n\nFrame: len24\nNoise: XX_25519_AESGCM_SHA256\nPull: yes\n":                   "needs Noise-Key",
		"service://mpd\n\nFrame: len24\nNoise: XX_25519_AESGCM_SHA256\nNoise-Key: nokey\nPull: yes\n": "its Noise-Key nokey",
		"service://mpd\nOrigin: x\n\nFrame: line\nPull: yes\n":                                        "no headers",
		"service://mpd/a\n\nFrame: line\nPull: yes\n":                                                 "service://NAME",
		"service://mpd\n\nFrame: line\nCodec: xml\nPull: yes\n":                                       "no option",
	} {
		got := tool(t, p, "pull", `{"spec": `+jsonString(spec)+`, "n": "1"}`)
		if !strings.Contains(got, why) {
			t.Fatalf("%q: got %q, want a refusal with %q", spec, got, why)
		}
	}
	if len(*heard) != 0 {
		t.Fatalf("a refused spec reached the service: %q", *heard)
	}
}

// A service that is not there is closed with "not reached", never its address; a line past MaxLine ends the socket.
func TestAServiceNotThereSaysNotReachedWithoutItsAddress(t *testing.T) {
	dead := filepath.Join(t.TempDir(), "gone.sock")
	p := loadedWith(t, Config{Services: map[string]string{"mpd": "unix://" + dead}})
	got := tool(t, p, "pull", `{"spec": `+jsonString("service://mpd\n\nFrame: line\nPull: yes\n")+`, "n": "1"}`)
	if !strings.Contains(got, "3 not reached") || strings.Contains(got, dead) {
		t.Fatalf("got %q, want closed: not reached, and no path", got)
	}
}

func TestALineServiceSendsOneLineEach(t *testing.T) {
	s := &lineSock{wake: make(chan struct{}, 1)}
	if err := s.Send([]byte("status\nplay")); err == nil {
		t.Fatal("a payload with its own newline was queued")
	}
	if err := s.Send([]byte(strings.Repeat("x", MaxLine+1))); err == nil {
		t.Fatal("a line past MaxLine was queued")
	}
	if err := s.Send([]byte("status")); err != nil || string(s.queue) != "status\n" {
		t.Fatalf("queued %q, %v", s.queue, err)
	}
}

type pipeOpener struct{ c net.Conn }

func (o pipeOpener) OpenStream(name string) (io.ReadWriteCloser, error) {
	if name != "chair" {
		return nil, io.EOF
	}
	return o.c, nil
}

// A service at app://NAME is the app's stream (appstream.go: Nina Pocket's USB accessory): the module opens it by
// its name as any service; with no opener set, it is not reached.
func TestAServiceOnTheAppsStream(t *testing.T) {
	p := loadedWith(t, Config{Services: AppServices([]string{"chair"})})
	spec := jsonString("service://chair\n\nFrame: line\nPull: yes\n")
	if got := tool(t, p, "pull", `{"spec": `+spec+`, "n": "1"}`); !strings.Contains(got, "3 not reached") {
		t.Fatalf("no opener: got %q", got)
	}
	cli, srv := net.Pipe()
	defer srv.Close()
	SetStreams(pipeOpener{cli})
	defer SetStreams(nil)
	go func() {
		r := bufio.NewScanner(srv)
		if r.Scan() && r.Text() == "X 1" {
			srv.Write([]byte("R 1 confirmed\n"))
		}
	}()
	if got := tool(t, p, "pull", `{"spec": `+spec+`, "send": "X 1", "n": "2"}`); !strings.HasPrefix(got, "1 \n2 R 1 confirmed") {
		t.Fatalf("got %q", got)
	}
}
