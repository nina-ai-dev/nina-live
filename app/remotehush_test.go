package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/music"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// playerHome: a home's process whose player has a state (playing, paused, idle; its media) that its music tool's ops
// move as Home Assistant does, and a nina_home_hush; what it was asked kept.
func playerHome(t *testing.T, caps homeCaps) (*remoteHome, *playerState, func() string) {
	var mu sync.Mutex
	st := &playerState{State: "playing", Media: "http://jazz"}
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string         `json:"name"`
				Args map[string]any `json:"arguments"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		text := func(v any) map[string]any {
			b, _ := json.Marshal(v)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/call":
			mu.Lock()
			op, _ := q.Params.Args["op"].(string)
			if op != "state" {
				got = append(got, strings.TrimPrefix(q.Params.Name, "nina_home_")+" "+op)
			}
			switch {
			case q.Params.Name == "nina_home_wire":
				res = text(caps)
			case op == "state":
				res = text(*st)
			case op == "pause" && st.State == "playing":
				st.State = "paused"
			case op == "resume" && st.State == "paused":
				st.State = "playing"
			case op == "stop":
				st.State = "idle"
			case op == "play":
				st.State, st.Media = "playing", q.Params.Args["url"].(string)
			}
			if res == nil || q.Params.Name != "nina_home_wire" && op != "state" {
				res = text(map[string]any{})
			}
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)
	h := &remoteHome{name: "home-assistant", url: srv.URL}
	return h, st, func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(got, "|") }
}

func wired(t *testing.T, h *remoteHome) registry.HomeWiring {
	var caps homeCaps
	if err := h.call(context.Background(), "nina_home_wire", map[string]any{}, &caps); err != nil {
		t.Fatal(err)
	}
	var hw registry.HomeWiring
	h.wire(caps, &hw)
	return hw
}

// Her radio on Home Assistant's player (Pascal's MPD through the plugin) while the person and she talk: paused at
// Hush, resumed at Continue; the other players listed hushed by the plugin. CONTROLS: stopped outside her while she
// listened (the player idle): not resumed; another media on it: not resumed; an older plugin (no music_pause): her
// station stopped and played again, as before; none listed: no hush of other players.
func TestHerRadioOnTheHomesPlayerIsPausedNotStopped(t *testing.T) {
	h, st, got := playerHome(t, homeCaps{Music: true, MusicPause: true, Hush: true})
	hw := wired(t, h)
	if _, ok := hw.Music.(music.Pauser); !ok || len(hw.Hush) != 1 {
		t.Fatalf("wired: %T %d", hw.Music, len(hw.Hush))
	}
	radio := func(hw registry.HomeWiring) *music.Host {
		m := music.New(nil)
		m.Backend = hw.Music
		m.Search = func(context.Context, string, string) ([]music.Station, error) {
			return []music.Station{{Name: "Jazz FM", URL: "http://jazz"}}, nil
		}
		m.OnConcluded("play[O=jazz]", []string{"engage(jazz,asked)"}, map[string]any{})
		for i := 0; i < 100; i++ {
			if _, _, _, ok := m.Playing(); ok && strings.Contains(got(), "music play") {
				break
			}
			waitABit()
		}
		return m
	}
	m := radio(hw)
	before := got()
	m.Hush()
	hw.Hush[0].Hush()
	if st.State != "paused" {
		t.Fatalf("hushed: %s (%s)", st.State, got())
	}
	m.Continue()
	hw.Hush[0].Continue()
	if st.State != "playing" {
		t.Fatalf("continued: %s", st.State)
	}
	if g := strings.TrimPrefix(got(), before+"|"); !strings.HasPrefix(g, "music pause|hush hush|music resume|hush continue") {
		t.Fatalf("the plugin got %q", g)
	}

	m.Hush() // CONTROL: stopped outside her
	st.State = "idle"
	n := got()
	m.Continue()
	if got() != n {
		t.Fatalf("CONTROL: stopped outside her, resumed: %q", got())
	}
	st.State = "playing"
	m.Hush() // CONTROL: another media on the player
	st.Media = "http://other"
	n = got()
	m.Continue()
	if got() != n || st.State != "paused" {
		t.Fatalf("CONTROL: another media resumed: %q %s", got(), st.State)
	}

	old, ost, ogot := playerHome(t, homeCaps{Music: true}) // CONTROL: an older plugin
	ohw := wired(t, old)
	if _, ok := ohw.Music.(music.Pauser); ok || len(ohw.Hush) != 0 {
		t.Fatalf("CONTROL: an older plugin wired as pausing: %T %d", ohw.Music, len(ohw.Hush))
	}
	om := radio(ohw)
	om.Hush()
	om.Continue()
	if ost.State != "playing" || !strings.HasSuffix(ogot(), "music stop|music play") {
		t.Fatalf("CONTROL: an older plugin: %s %q", ost.State, ogot())
	}
}

func waitABit() { <-time.After(20 * time.Millisecond) }
