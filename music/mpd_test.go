package music

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMPD answers as MPD does and keeps the commands it got; how: "" a station that plays,
// "refuse" an ACK for "add", "dead" a station MPD takes and then fails to open (HTTP 404).
func fakeMPD(t *testing.T, how string) (string, func() []string) {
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
				ack, status := false, false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					mu.Lock()
					got = append(got, line)
					mu.Unlock()
					if line == "status" {
						status = true
					}
					if how == "refuse" && strings.HasPrefix(line, "add ") {
						ack = true
					}
					if line == "command_list_end" {
						switch {
						case ack:
							c.Write([]byte("ACK [50@1] {add} No such directory\n"))
						case status && how == "silent":
							c.Write([]byte("volume: 42\nstate: play\nelapsed: 0.000\nOK\n"))
						case status && how == "stall":
							c.Write([]byte("volume: 42\nstate: play\nbitrate: 128\nelapsed: 12.500\nOK\n"))
						case status && how == "dead":
							c.Write([]byte("volume: -1\nstate: stop\nerror: Failed to decode \"http://dead\"; got HTTP status 404\nOK\n"))
						case status:
							c.Write([]byte("volume: 42\nstate: play\nbitrate: 128\nOK\n"))
						default:
							c.Write([]byte("OK\n"))
						}
						status = false
					}
				}
			}(c)
		}
	}()
	return l.Addr().String(), func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

// Her music through MPD itself: a station's stream queued alone and played (heard: MPD's status says so), its volume
// set, stopped. CONTROLS: MPD's refusal is an error; a station MPD takes and then cannot open is an error, not silence
// taken for music; nothing listening is an error.
func TestTheRadioPlaysOnMPD(t *testing.T) {
	addr, got := fakeMPD(t, "")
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
	want := `command_list_begin|clearerror|clear|add "http://radio.example/jazz \"live\".mp3"|play 0|command_list_end|` +
		`command_list_begin|setvol 42|command_list_end|command_list_begin|stop|command_list_end`
	if g := strings.ReplaceAll(strings.Join(got(), "|"), "command_list_begin|status|command_list_end|", ""); g != want { // Play's watching aside
		t.Errorf("MPD got\n%s\nwant\n%s", g, want)
	}
	raddr, _ := fakeMPD(t, "refuse")
	if err := (&MPD{Addr: raddr}).Play(ctx, "http://nowhere"); err == nil || !strings.Contains(err.Error(), "ACK") {
		t.Errorf("CONTROL: a refusal: %v", err)
	}
	daddr, _ := fakeMPD(t, "dead")
	if err := (&MPD{Addr: daddr}).Play(ctx, "http://dead"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("CONTROL: a dead station was taken as playing: %v", err)
	}
	if err := (&MPD{Addr: "127.0.0.1:1"}).Stop(ctx); err == nil {
		t.Error("CONTROL: nothing listening was taken as done")
	}
	if err := m.Play(ctx, "http://x\nkill"); err == nil {
		t.Error("CONTROL: a URL with a newline was sent")
	}
}

// A station that takes the stream and gives nothing is no music (the user, 2026-12-06): Play says so as a StationError
// after its settle; a stream whose elapsed time stands still is not heard (Sounding). CONTROLS: a station playing with a
// bitrate is heard; the player not reachable is an error of the player's, not a StationError.
func TestMPDHearsSilence(t *testing.T) {
	ctx := context.Background()
	saddr, _ := fakeMPD(t, "silent")
	err := (&MPD{Addr: saddr, Settle: 300 * time.Millisecond}).Play(ctx, "http://silent")
	var se *StationError
	if !errors.As(err, &se) || !strings.Contains(err.Error(), "no sound") {
		t.Fatalf("a silent station: %v", err)
	}
	taddr, _ := fakeMPD(t, "stall")
	m := &MPD{Addr: taddr}
	if ok, why, err := m.Sounding(ctx); !ok || err != nil {
		t.Fatalf("first reading: %v %q %v", ok, why, err)
	}
	if ok, why, _ := m.Sounding(ctx); ok || !strings.Contains(why, "stalled") {
		t.Fatalf("elapsed standing still: %v %q", ok, why)
	}
	paddr, _ := fakeMPD(t, "")
	if ok, _, err := (&MPD{Addr: paddr}).Sounding(ctx); !ok || err != nil {
		t.Fatalf("CONTROL: playing: %v %v", ok, err)
	}
	err = (&MPD{Addr: "127.0.0.1:1"}).Play(ctx, "http://x")
	if err == nil || errors.As(err, &se) {
		t.Fatalf("CONTROL: the player down: %v", err)
	}
}
