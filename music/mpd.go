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
// PulseAudio stream's, so her duck is heard at once).
type MPD struct {
	Addr     string // host:port (127.0.0.1:6600)
	Password string
}

// command sends one exchange: the commands in a command list, OK or an ACK's error.
func (m *MPD) command(ctx context.Context, cmds ...string) error {
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "tcp", m.Addr)
	if err != nil {
		return fmt.Errorf("mpd %s: %w", m.Addr, err)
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
		return fmt.Errorf("mpd %s: not an MPD (%q, %v)", m.Addr, strings.TrimSpace(hello), err)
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
		return err
	}
	for i := 0; i < 2; i++ { // the password's answer, then the list's
		line, err := r.ReadString('\n')
		if err != nil {
			return fmt.Errorf("mpd %s: %w", m.Addr, err)
		}
		if strings.HasPrefix(line, "ACK") {
			return fmt.Errorf("mpd: %s", strings.TrimSpace(line))
		}
		if m.Password == "" {
			break
		}
	}
	return nil
}

// quote is an MPD argument: in double quotes, its quotes and backslashes escaped.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// Play: the station's stream, now (the queue holds it alone).
func (m *MPD) Play(ctx context.Context, url string) error {
	if strings.ContainsAny(url, "\n\r") {
		return fmt.Errorf("mpd: not a stream: %q", url)
	}
	return m.command(ctx, "clear", "add "+quote(url), "play 0")
}

// Stop: nothing plays.
func (m *MPD) Stop(ctx context.Context) error { return m.command(ctx, "stop") }

// Volume: the player's own, 0..1.
func (m *MPD) Volume(ctx context.Context, v float64) error {
	return m.command(ctx, fmt.Sprintf("setvol %d", int(math.Round(math.Max(0, math.Min(1, v))*100))))
}
