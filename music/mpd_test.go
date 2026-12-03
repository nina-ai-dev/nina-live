package music

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
)

// fakeMPD answers as MPD does and keeps the commands it got; refuse: an ACK for "add".
func fakeMPD(t *testing.T, refuse bool) (string, func() []string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var got []string
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				c.Write([]byte("OK MPD 0.23.5\n"))
				r := bufio.NewReader(c)
				ack := false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					mu.Lock()
					got = append(got, line)
					mu.Unlock()
					if refuse && strings.HasPrefix(line, "add ") {
						ack = true
					}
					if line == "command_list_end" {
						if ack {
							c.Write([]byte("ACK [50@1] {add} No such directory\n"))
						} else {
							c.Write([]byte("OK\n"))
						}
					}
				}
			}(c)
		}
	}()
	return l.Addr().String(), func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

// Her music through MPD itself: a station's stream queued alone and played, its volume set, stopped. CONTROLS: MPD's
// refusal is an error; nothing listening is an error, not silence taken for music.
func TestTheRadioPlaysOnMPD(t *testing.T) {
	addr, got := fakeMPD(t, false)
	m := &MPD{Addr: addr}
	ctx := context.Background()
	if err := m.Play(ctx, `http://radio.example/jazz "live".mp3`); err != nil {
		t.Fatal(err)
	}
	if err := m.Volume(ctx, 0.42); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	want := `command_list_begin|clear|add "http://radio.example/jazz \"live\".mp3"|play 0|command_list_end|` +
		`command_list_begin|setvol 42|command_list_end|command_list_begin|stop|command_list_end`
	if g := strings.Join(got(), "|"); g != want {
		t.Errorf("MPD got\n%s\nwant\n%s", g, want)
	}
	raddr, _ := fakeMPD(t, true)
	if err := (&MPD{Addr: raddr}).Play(ctx, "http://nowhere"); err == nil || !strings.Contains(err.Error(), "ACK") {
		t.Errorf("CONTROL: a refusal: %v", err)
	}
	if err := (&MPD{Addr: "127.0.0.1:1"}).Stop(ctx); err == nil {
		t.Error("CONTROL: nothing listening was taken as done")
	}
	if err := m.Play(ctx, "http://x\nkill"); err == nil {
		t.Error("CONTROL: a URL with a newline was sent")
	}
}
