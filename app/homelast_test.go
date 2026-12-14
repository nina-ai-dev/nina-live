package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// slowHome: a home's process whose discovery takes as long as the test lets it, and finds the lights it is given.
type slowHome struct {
	*httptest.Server
	asked atomic.Int32
	lamps atomic.Value // the bedroom light's entity
	wired atomic.Value // the last map it was wired with
	gate  chan bool    // each discovery waits for one; nil: none waits
}

func newSlowHome(t *testing.T) *slowHome {
	s := &slowHome{}
	s.lamps.Store("light.one")
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		var v any = map[string]any{}
		switch q.Params.Name {
		case "nina_home_discover":
			s.asked.Add(1)
			if s.gate != nil {
				<-s.gate
			}
			lamp := s.lamps.Load().(string)
			v = map[string]any{"map": map[string]any{"rooms": map[string]any{"bedroom": map[string]any{}}, "lights": map[string]any{"bedroom": map[string]any{"entity": lamp}}},
				"home": map[string]any{"rooms": []any{map[string]any{"id": "bedroom", "name": lamp}}}, "summary": "found " + lamp}
		case "nina_home_wire":
			m, _ := q.Params.Args["map"].(string)
			s.wired.Store(m)
			v = homeCaps{Device: true, Watch: true}
		}
		var res any = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		if q.Method == "tools/call" {
			b, _ := json.Marshal(v)
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(s.Close)
	return s
}

// Her second start does not wait for her home's discovery: it has the last one's map and homes, and the discovery runs
// once she runs; what it finds is told her world with no second discovery, the map she is wired over stays, and the
// new one is hers at the start after. CONTROLS: a first start, and one with a setting changed, discover before it.
func TestHerStartTakesTheLastHomeAndDiscoversBehindIt(t *testing.T) {
	defer func(d time.Duration) { behindAfter = d }(behindAfter)
	behindAfter = 0
	t.Setenv("METIS_HOME_MAP", "")
	srv, dir := newSlowHome(t), t.TempDir()
	var c Config
	c.Log, c.Home.Discover, c.Home.Root = filepath.Join(dir, "nina.log"), true, dir
	mapPath := filepath.Join(dir, "home.map.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	found := func(ds []*semhome.Discovered) string { b, _ := json.Marshal(ds); return string(b) }
	on := func(what, text, want string) {
		t.Helper()
		if !strings.Contains(text, want) {
			t.Fatalf("%s: %s, want %s", what, text, want)
		}
	}

	// the first start: discovered before it
	h := &remoteHome{name: "home-assistant", url: srv.URL, key: "token one"}
	hw, err := h.wireUp(ctx, c)
	if err != nil || srv.asked.Load() != 1 {
		t.Fatalf("first: %v, discovered %d times", err, srv.asked.Load())
	}
	on("CONTROL: first wired", srv.wired.Load().(string), "light.one")
	first := found(hw.Discovered(ctx, false))

	// the second: at once, though the home does not answer its discovery yet
	srv.lamps.Store("light.two")
	srv.gate = make(chan bool, 1)
	h = &remoteHome{name: "home-assistant", url: srv.URL, key: "token one"}
	if hw, err = h.wireUp(ctx, c); err != nil || srv.asked.Load() != 1 {
		t.Fatalf("second: %v, discovered %d times", err, srv.asked.Load())
	}
	on("second wired", srv.wired.Load().(string), "light.one")
	if got := found(hw.Discovered(ctx, false)); got != first {
		t.Fatalf("her world at the second start: %s, want %s", got, first)
	}
	go hw.Watch(ctx, func(semhome.Event) (semhome.Out, error) { return semhome.Out{}, nil }, func(string, string) {})
	srv.gate <- true
	select {
	case <-hw.Rediscover:
	case <-time.After(5 * time.Second):
		t.Fatal("her world was not told of the home found behind her start")
	}
	on("her world then", found(hw.Discovered(ctx, true)), "light.two")
	if n := srv.asked.Load(); n != 2 {
		t.Fatalf("discovered %d times, want 2: the one behind her start is the one told", n)
	}
	b, _ := os.ReadFile(mapPath)
	on("the map she runs over", string(b), "light.one")
	srv.gate <- true
	on("CONTROL: asked again later", found(hw.Discovered(ctx, true)), "light.two")
	if n := srv.asked.Load(); n != 3 {
		t.Fatalf("CONTROL: a later ask is a discovery of its own: %d", n)
	}

	// the third: the map found while she ran
	h = &remoteHome{name: "home-assistant", url: srv.URL, key: "token one"}
	if _, err = h.wireUp(ctx, c); err != nil || srv.asked.Load() != 3 {
		t.Fatalf("third: %v, discovered %d times", err, srv.asked.Load())
	}
	on("third wired", srv.wired.Load().(string), "light.two")
	if _, err := os.Stat(nextMap(mapPath)); !os.IsNotExist(err) {
		t.Errorf("the next map was not taken: %v", err)
	}

	// CONTROL: another token is another home until it is discovered
	srv.gate = nil
	h = &remoteHome{name: "home-assistant", url: srv.URL, key: "token two"}
	if _, err = h.wireUp(ctx, c); err != nil || srv.asked.Load() != 4 {
		t.Fatalf("CONTROL: a setting changed: %v, discovered %d times, want 4", err, srv.asked.Load())
	}
	if b, _ := os.ReadFile(foundPath(mapPath)); strings.Contains(string(b), "token") {
		t.Error("a setting is in home.found.json")
	}
}
