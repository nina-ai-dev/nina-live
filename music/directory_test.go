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
