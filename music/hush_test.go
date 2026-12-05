package music

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// mpdState is a fake MPD that keeps its state (play, pause, stop) and its one song, as MPD does for her radio.
type mpdState struct {
	mu    sync.Mutex
	state string
	file  string
	got   []string // the commands that change it (pause, stop, play), in order
}

func (m *mpdState) set(state, file string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state, m.file = state, file
}

func (m *mpdState) now() (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, m.file
}

func (m *mpdState) commands() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.got, "|")
}

func fakeMPDState(t *testing.T, state, file string) (*MPD, *mpdState) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	m := &mpdState{state: state, file: file}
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
				var out strings.Builder
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					m.mu.Lock()
					switch {
					case line == "status":
						out.WriteString("volume: 42\nstate: " + m.state + "\n")
						if m.state == "play" {
							out.WriteString("bitrate: 128\n")
						}
					case line == "currentsong":
						if m.file != "" {
							out.WriteString("file: " + m.file + "\n")
						}
					case line == "pause 1":
						if m.state == "play" {
							m.state = "pause"
						}
						m.got = append(m.got, line)
					case line == "pause 0":
						if m.state == "pause" {
							m.state = "play"
						}
						m.got = append(m.got, line)
					case line == "stop":
						m.state = "stop"
						m.got = append(m.got, line)
					case strings.HasPrefix(line, "add "):
						m.file = strings.Trim(strings.TrimPrefix(line, "add "), `"`)
					case line == "play 0":
						m.state = "play"
						m.got = append(m.got, "play "+m.file)
					}
					m.mu.Unlock()
					if line == "command_list_end" {
						out.WriteString("OK\n")
						c.Write([]byte(out.String()))
						out.Reset()
					}
				}
			}(c)
		}
	}()
	return &MPD{Addr: l.Addr().String(), Settle: 50 * time.Millisecond}, m
}

// playing: the host with a station of hers on (as a tune leaves it), the player's state given.
func playing(b Backend, url string) *Host {
	h := New(nil)
	h.Backend = b
	h.cur = &current{genre: "jazz", station: Station{Name: "Jazz FM", URL: url}, at: time.Now()}
	return h
}

// Her name heard: MPD paused (the stream held where it was); she sleeps: the same stream goes on. Idempotent: a
// second Hush pauses nothing more, a second Continue plays nothing more.
func TestHushPausesMPDAndContinueResumesIt(t *testing.T) {
	m, st := fakeMPDState(t, "play", "http://radio/jazz")
	h := playing(m, "http://radio/jazz")
	h.Hush()
	h.Hush()
	if s, _ := st.now(); s != "pause" || !h.Holding() {
		t.Fatalf("hushed: MPD %s, holding %v", s, h.Holding())
	}
	h.Continue()
	h.Continue()
	if s, f := st.now(); s != "play" || f != "http://radio/jazz" {
		t.Fatalf("continued: MPD %s %s", s, f)
	}
	if c := st.commands(); c != "pause 1|pause 0" {
		t.Fatalf("MPD got %q, want one pause and one resume", c)
	}
	if h.Holding() {
		t.Fatal("still holding after Continue")
	}
}

// CONTROL: the person stopped the radio while she listened ("stop the radio": her rules' off), or stopped the player
// outside her, or chose another station: Continue resumes nothing.
func TestContinueLeavesWhatThePersonStopped(t *testing.T) {
	// her rules' off
	m, st := fakeMPDState(t, "play", "http://radio/jazz")
	h := playing(m, "http://radio/jazz")
	h.Hush()
	h.OnEvent("off", nil, nil)
	waitState(t, st, "stop")
	h.Continue()
	time.Sleep(100 * time.Millisecond)
	if s, _ := st.now(); s != "stop" || strings.Contains(st.commands(), "pause 0") {
		t.Fatalf("stopped by the person, then: MPD %s (%q)", s, st.commands())
	}

	// the player stopped outside her (its own stop button, mpc): MPD says so
	m, st = fakeMPDState(t, "play", "http://radio/jazz")
	h = playing(m, "http://radio/jazz")
	h.Hush()
	st.set("stop", "http://radio/jazz")
	h.Continue()
	if s, _ := st.now(); s != "stop" || strings.Contains(st.commands(), "pause 0") {
		t.Fatalf("stopped outside her, then: MPD %s (%q)", s, st.commands())
	}

	// another song on the player, paused: not hers to resume
	m, st = fakeMPDState(t, "play", "http://radio/jazz")
	h = playing(m, "http://radio/jazz")
	h.Hush()
	st.set("pause", "http://radio/other")
	h.Continue()
	if strings.Contains(st.commands(), "pause 0") {
		t.Fatalf("another song resumed: %q", st.commands())
	}

	// a station chosen meanwhile (the person's latest choice plays at once; Continue leaves it)
	m, st = fakeMPDState(t, "play", "http://radio/jazz")
	h = playing(m, "http://radio/jazz")
	h.Search = func(context.Context, string, string) ([]Station, error) {
		return []Station{{Name: "Rock FM", URL: "http://radio/rock"}}, nil
	}
	h.Hush()
	h.tune("rock", "", Station{})
	h.Continue()
	if c := st.commands(); c != "pause 1|play http://radio/rock" {
		t.Fatalf("a station chosen while hushed: %q", c)
	}
}

// CONTROL: nothing playing at Hush: nothing paused, nothing resumed (not even what MPD holds stopped).
func TestNothingPlayingNothingResumed(t *testing.T) {
	m, st := fakeMPDState(t, "stop", "http://radio/jazz")
	h := playing(m, "http://radio/jazz")
	h.Hush()
	h.Continue()
	if c := st.commands(); c != "" {
		t.Fatalf("MPD got %q with nothing playing", c)
	}
	if s, _ := st.now(); s != "stop" {
		t.Fatalf("MPD %s", s)
	}
}

// A player that cannot pause (Home Assistant's, through the home plugin): her station stopped at Hush and played again
// live at Continue; with no station of hers on, nothing.
func TestHushStopsAPlayerThatCannotPause(t *testing.T) {
	b := &recorder{}
	h := playing(b, "http://radio/jazz")
	h.Hush()
	h.Hush()
	h.Continue()
	h.Continue()
	if g := b.ops(); g != "stop|play http://radio/jazz" {
		t.Fatalf("got %q", g)
	}
	b = &recorder{}
	h = New(nil)
	h.Backend = b
	h.Hush()
	h.Continue()
	if g := b.ops(); g != "" {
		t.Fatalf("CONTROL: no station on: %q", g)
	}
	b = &recorder{} // CONTROL: off while hushed
	h = playing(b, "http://radio/jazz")
	h.Hush()
	h.OnEvent("off", nil, nil)
	time.Sleep(50 * time.Millisecond)
	h.Continue()
	if g := b.ops(); strings.Contains(g, "play") {
		t.Fatalf("CONTROL: stopped by the person, played again: %q", g)
	}
}

// A video's end while the person and she talk: the radio again at Continue, not in the middle of the exchange (no
// timer of the host's own brings it back); a video that starts while hushed holds it until its own end.
func TestAVideosEndWaitsForContinue(t *testing.T) {
	b := &recorder{}
	h := playing(b, "http://radio/jazz")
	h.ResumeAfter = time.Millisecond
	h.OnEvent("yield", nil, nil) // a video with its sound: the radio stopped
	time.Sleep(30 * time.Millisecond)
	h.Hush()
	h.OnEvent("resume", nil, nil) // the video is over, she still awake
	time.Sleep(100 * time.Millisecond)
	if g := b.ops(); g != "stop" {
		t.Fatalf("the radio back during the exchange: %q", g)
	}
	h.Continue()
	if g := b.ops(); g != "stop|play http://radio/jazz" {
		t.Fatalf("after Continue: %q", g)
	}

	b = &recorder{} // CONTROL: the video starts while hushed: Continue leaves the radio to the video's end
	h = playing(b, "http://radio/jazz")
	h.Hush()
	h.OnEvent("yield", nil, nil)
	time.Sleep(30 * time.Millisecond)
	h.Continue()
	if g := b.ops(); strings.Contains(g, "play") {
		t.Fatalf("CONTROL: the radio over the video: %q", g)
	}
}

// The phone's app hushes its own radio (fsttm-live pkg/mobile): a player that neither pauses nor says HushByStop is
// left be.
func TestASelfHushingPlayerIsLeftBe(t *testing.T) {
	b := &selfHushing{}
	h := playing(b, "http://radio/jazz")
	h.Hush()
	h.Continue()
	if g := b.ops(); g != "" {
		t.Fatalf("got %q", g)
	}
}

type recorder struct {
	mu  sync.Mutex
	got []string
}

func (r *recorder) Play(_ context.Context, url string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, "play "+url)
	return nil
}
func (r *recorder) Stop(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, "stop")
	return nil
}
func (r *recorder) Volume(context.Context, float64) error { return nil }
func (r *recorder) HushByStop() bool                      { return true }
func (r *recorder) ops() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.got, "|")
}

// selfHushing: a player that neither pauses nor is stopped by the host (the phone's app)
type selfHushing struct{ r recorder }

func (s *selfHushing) Play(ctx context.Context, url string) error  { return s.r.Play(ctx, url) }
func (s *selfHushing) Stop(ctx context.Context) error              { return s.r.Stop(ctx) }
func (s *selfHushing) Volume(ctx context.Context, v float64) error { return nil }
func (s *selfHushing) ops() string                                 { return s.r.ops() }

func waitState(t *testing.T, st *mpdState, want string) {
	t.Helper()
	for i := 0; i < 50; i++ {
		if s, _ := st.now(); s == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	s, _ := st.now()
	t.Fatalf("MPD %s, want %s", s, want)
}
