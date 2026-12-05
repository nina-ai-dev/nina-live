package music

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"net"
	"strings"
	"time"
)

// MPD plays the stations on a Music Player Daemon directly (its text protocol on Addr), with no Home Assistant between:
// the persona alone in Docker on a Pi plays the radio through the host's MPD (the user, 2026-12-04: "we lost music in
// the Docker image; it played from the local music daemon"). Its volume is the player's (MPD's mixer: on pero a
// PulseAudio stream's, so a volume change is heard at once). It pauses and resumes (Pauser) for the dialogue's Hush.
type MPD struct {
	Addr     string // host:port (127.0.0.1:6600)
	Password string
	Settle   time.Duration // Play watches the station start this long (default 6 s)
}

// command sends one exchange: the commands in a command list, OK or an ACK's error.
func (m *MPD) command(ctx context.Context, cmds ...string) error {
	_, err := m.exchange(ctx, cmds...)
	return err
}

// exchange is command's, with the lines MPD answered before its OK (status's "state: play", …).
func (m *MPD) exchange(ctx context.Context, cmds ...string) ([]string, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "tcp", m.Addr)
	if err != nil {
		return nil, fmt.Errorf("mpd %s: %w", m.Addr, err)
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		c.SetDeadline(dl)
	} else {
		c.SetDeadline(time.Now().Add(15 * time.Second))
	}
	r := bufio.NewReader(c)
	hello, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(hello, "OK MPD") {
		return nil, fmt.Errorf("mpd %s: not an MPD (%q, %v)", m.Addr, strings.TrimSpace(hello), err)
	}
	var b strings.Builder
	if m.Password != "" {
		fmt.Fprintf(&b, "password %s\n", quote(m.Password))
	}
	b.WriteString("command_list_begin\n")
	for _, c := range cmds {
		b.WriteString(c + "\n")
	}
	b.WriteString("command_list_end\n")
	if _, err := c.Write([]byte(b.String())); err != nil {
		return nil, err
	}
	var got []string
	for oks := 0; ; { // the password's OK, then the list's; its answers' lines before
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("mpd %s: %w", m.Addr, err)
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "ACK") {
			return nil, fmt.Errorf("mpd: %s", line)
		}
		if line != "OK" {
			got = append(got, line)
			continue
		}
		if oks++; m.Password == "" || oks == 2 {
			return got, nil
		}
		got = nil
	}
}

// quote is an MPD argument: in double quotes, its quotes and backslashes escaped.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// Play: the station's stream, now (the queue holds it alone), and heard: MPD takes any URL at once and finds a dead
// station only as it opens it (pero, 2026-12-04: a 404 left her saying "I put on ambient" over silence), so its status
// is watched for Settle: its error is Play's (her music host then tries another station); playing with a bitrate, or
// still opening at the end, is done.
func (m *MPD) Play(ctx context.Context, url string) error {
	if strings.ContainsAny(url, "\n\r") {
		return fmt.Errorf("mpd: not a stream: %q", url)
	}
	if err := m.command(ctx, "clearerror", "clear", "add "+quote(url), "play 0"); err != nil {
		return err
	}
	settle := m.Settle
	if settle == 0 {
		settle = 6 * time.Second
	}
	end := time.Now().Add(settle)
	for {
		st, err := m.exchange(ctx, "status")
		if err != nil {
			return err
		}
		var state, bitrate, failed string
		for _, l := range st {
			k, v, _ := strings.Cut(l, ": ")
			switch k {
			case "state":
				state = v
			case "bitrate":
				bitrate = v
			case "error":
				failed = v
			}
		}
		switch {
		case failed != "":
			return fmt.Errorf("mpd: the station did not play: %s", failed)
		case state == "play" && bitrate != "" && bitrate != "0":
			return nil
		case state == "stop":
			return fmt.Errorf("mpd: the station stopped at once")
		case time.Now().After(end):
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Stop: nothing plays.
func (m *MPD) Stop(ctx context.Context) error { return m.command(ctx, "stop") }

// Volume: the player's own, 0..1.
func (m *MPD) Volume(ctx context.Context, v float64) error {
	return m.command(ctx, fmt.Sprintf("setvol %d", int(math.Round(math.Max(0, math.Min(1, v))*100))))
}

// state is MPD's status and current song: its state (play, pause, stop) and the song's file (the stream's URL).
func (m *MPD) state(ctx context.Context) (state, file string, err error) {
	lines, err := m.exchange(ctx, "status", "currentsong")
	if err != nil {
		return "", "", err
	}
	for _, l := range lines {
		k, v, _ := strings.Cut(l, ": ")
		switch k {
		case "state":
			state = v
		case "file":
			file = v
		}
	}
	return state, file, nil
}

// Pause (Pauser): paused if it plays, whatever plays (hers or not); what is its file. Nothing playing: "".
func (m *MPD) Pause(ctx context.Context) (string, error) {
	state, file, err := m.state(ctx)
	if err != nil || state != "play" {
		return "", err
	}
	if err := m.command(ctx, "pause 1"); err != nil {
		return "", err
	}
	if file == "" {
		file = "?" // something played: resumed only if still paused
	}
	return file, nil
}

// Resume (Pauser): played again only if still paused on what (stopped, or another song: the person's, left be).
func (m *MPD) Resume(ctx context.Context, what string) (bool, error) {
	state, file, err := m.state(ctx)
	if err != nil || state != "pause" || (what != "?" && file != what) {
		return false, err
	}
	return true, m.command(ctx, "pause 0")
}
