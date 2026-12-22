package wasmplug

import (
	"bufio"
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

// CONTROL: a name its deployment does not place is refused, and so is any address from the module (tcp://, unix://,
// a websocket to a local port is the old door and stays a websocket's): a module names a service, never an address.
// A service's socket says Frame: line; no other option, no header.
func TestAServiceIsOnlyANameTheDeploymentPlaces(t *testing.T) {
	tcpAddr, heard := fakeMPD(t, "tcp", "127.0.0.1:0")
	p := loadedWith(t, Config{Services: map[string]string{"mpd": "tcp://" + tcpAddr}})
	for spec, why := range map[string]string{
		"service://broker\n\nFrame: line\nPull: yes\n":          "no service broker here",
		"tcp://" + tcpAddr + "\n\nFrame: line\nPull: yes\n":     "ws:// or wss://",
		"unix:///run/mpd/socket\n\nFrame: line\nPull: yes\n":    "ws:// or wss://",
		"service://mpd\n\nPull: yes\n":                          "says `Frame: line`",
		"service://mpd\n\nFrame: len24\nPull: yes\n":            "Frame is line",
		"service://mpd\nOrigin: x\n\nFrame: line\nPull: yes\n":  "no headers",
		"service://mpd/a\n\nFrame: line\nPull: yes\n":           "service://NAME",
		"service://mpd\n\nFrame: line\nCodec: xml\nPull: yes\n": "no option",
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
