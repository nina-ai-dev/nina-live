package music

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// music.directory: the station search asks the directory named, not Radio Browser's own (a harness's stand-in where the
// web is not asked: office.sh FAKEWEB=1). CONTROL: none named, Radio Browser's address is the one used.
func TestTheStationSearchAsksTheDirectoryNamed(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path != "/json/stations/search" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`[{"name":"Invented FM","url_resolved":"http://127.0.0.1:1/invented.wav","tags":"invented","language":"english","codec":"WAV"}]`))
	}))
	defer srv.Close()
	h := New(nil)
	h.Directory, h.Languages = srv.URL, []string{"english"}
	found, err := h.Find(context.Background(), "Invented FM")
	if err != nil || len(found) != 1 || found[0].Name != "Invented FM" || asked.Load() == 0 {
		t.Fatalf("found %v, err %v, the directory asked %d times", found, err, asked.Load())
	}
	if RadioBrowserAt("") == nil || !strings.HasPrefix(RadioBrowser, "https://") {
		t.Fatalf("CONTROL: no directory named is Radio Browser's own")
	}
}

// Picked: a station picked on her card by its id (a search's result, a tile) is the very station her rules' next tune
// plays, though another has its name (the card's picks go through her rules: R3's finding 2). Each of the two picked in
// turn, 20 times: by the name alone (her stations are a map) either could come, so only the id makes every one right.
func TestAStationPickedByItsIdIsTheOneHerRulesPlay(t *testing.T) {
	a := Station{Name: "Invented FM", URL: "http://127.0.0.1:1/a.wav"}
	b := Station{Name: "Invented FM", URL: "http://127.0.0.1:1/b.wav"}
	h := New(nil)
	h.mu.Lock()
	h.register([]Station{a, b}, "gx")
	h.mu.Unlock()
	for i := 0; i < 20; i++ {
		want := []Station{a, b}[i%2]
		name, err := h.Picked(want.ID())
		if err != nil || name != want.Name {
			t.Fatalf("Picked: %q, %v", name, err)
		}
		h.mu.Lock()
		c := h.choose("gx", name, Station{})
		h.mu.Unlock()
		if c.st.URL != want.URL || !c.picked || !c.named {
			t.Fatalf("pick %d: %s picked, her rules' tune %s", i, want.URL, c.st.URL)
		}
	}
	if _, err := h.Picked("station:none"); err == nil {
		t.Fatalf("no such station: no error")
	}
}
