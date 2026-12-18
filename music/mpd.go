package music

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MPD plays the stations on a Music Player Daemon directly (its text protocol on Addr), with no Home Assistant between:
// the persona alone in Docker on a Pi plays the radio through the host's MPD (the user, 2026-12-04: "we lost music in
// the Docker image; it played from the local music daemon"). Its volume is the player's (MPD's mixer: on pero a
// PulseAudio stream's, so a volume change is heard at once). It pauses and resumes (Pauser) for the dialogue's Hush.
type MPD struct {
	Addr     string // host:port (127.0.0.1:6600)
	Password string
	Settle   time.Duration // Play watches the station start this long (default 8 s)

	mu      sync.Mutex
	elapsed float64 // Sounding's last reading of the stream's elapsed time (-1: none yet)
	probed  bool
}

// StationError is a station that would not give sound (dead, refused by the decoder, silent): the station's fault,
// not the player's. Any other error of the player's (not reachable, not an MPD) says nothing of the station: her host
// does not set the station aside for it (the user, 2026-12-06: every station tried while the player was away was
// hidden for a day).
type StationError struct{ Why string }

func (e *StationError) Error() string { return "the station " + e.Why }

// TypedStationErrors (StationErrors): a station's failure is a StationError.
func (m *MPD) TypedStationErrors() {}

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
// is watched for Settle: playing with a bitrate (or its audio format) is done; its error, a stop, or still no sound at
// the end is a StationError (the user, 2026-12-06: a station that gives nothing after a few seconds is told, not taken
// for music).
func (m *MPD) Play(ctx context.Context, url string) error {
	if strings.ContainsAny(url, "\n\r") {
		return fmt.Errorf("mpd: not a stream: %q", url)
	}
	if err := m.command(ctx, "clearerror", "clear", "add "+quote(url), "play 0"); err != nil {
		return err
	}
	m.mu.Lock()
	m.probed = false
	m.mu.Unlock()
	settle := m.Settle
	if settle == 0 {
		settle = 8 * time.Second
	}
	end := time.Now().Add(settle)
	for {
		st, err := m.status(ctx)
		if err != nil {
			return err
		}
		switch {
		case st.failed != "":
			return &StationError{Why: "did not play: " + st.failed}
		case st.sounding():
			return nil
		case st.state == "stop":
			return &StationError{Why: "stopped at once"}
		case time.Now().After(end):
			return &StationError{Why: fmt.Sprintf("gave no sound in %d s", int(settle.Seconds()))}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// mpdStatus is what Play and Sounding read of MPD's status.
type mpdStatus struct {
	state, bitrate, audio, failed string
	elapsed                       float64
	hasElapsed                    bool
}

// sounding: playing and decoding (a bitrate above 0, or the audio's format).
func (s mpdStatus) sounding() bool {
	return s.state == "play" && ((s.bitrate != "" && s.bitrate != "0") || s.audio != "")
}

func (m *MPD) status(ctx context.Context) (mpdStatus, error) {
	lines, err := m.exchange(ctx, "status")
	if err != nil {
		return mpdStatus{}, err
	}
	var st mpdStatus
	for _, l := range lines {
		k, v, _ := strings.Cut(l, ": ")
		switch k {
		case "state":
			st.state = v
		case "bitrate":
			st.bitrate = v
		case "audio":
			st.audio = v
		case "error":
			st.failed = v
		case "elapsed":
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				st.elapsed, st.hasElapsed = f, true
			}
		}
	}
	return st, nil
}

// Sounding: the station is still heard (her host's watch, every few seconds while it should play): MPD playing and
// decoding, its elapsed time moving since the last reading. Not: why (its error, stopped, the stream stalled). err: the
// player itself did not answer.
func (m *MPD) Sounding(ctx context.Context) (bool, string, error) {
	st, err := m.status(ctx)
	if err != nil {
		return false, "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	stalled := st.hasElapsed && m.probed && st.elapsed <= m.elapsed
	m.elapsed, m.probed = st.elapsed, st.hasElapsed
	switch {
	case st.failed != "":
		return false, st.failed, nil
	case st.state != "play":
		return false, "the player stopped", nil
	case !st.sounding():
		return false, "no sound from the stream", nil
	case stalled:
		return false, "the stream stalled", nil
	}
	return true, "", nil
}

// mpdPlay: MPD's state while it plays.
const mpdPlay = "play"

// Going: the player plays, whoever started it (MPD's state "play").
func (m *MPD) Going(ctx context.Context) (bool, error) {
	st, err := m.status(ctx)
	if err != nil {
		return false, err
	}
	return st.state == mpdPlay, nil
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
