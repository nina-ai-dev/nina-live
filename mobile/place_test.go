package nina

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeGeocoder answers Open-Meteo's geocoding for "Paris" (France's and Texas's) and nothing else; it counts its calls.
func fakeGeocoder(t *testing.T) *atomic.Int32 {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("name") != "Paris" {
			w.Write([]byte(`{"generationtime_ms":0.1}`))
			return
		}
		w.Write([]byte(`{"results":[
			{"name":"Paris","admin1":"Île-de-France","country":"France","latitude":48.85341,"longitude":2.3488},
			{"name":"Paris","admin1":"Texas","country":"United States","latitude":33.66094,"longitude":-95.55551}]}`))
	}))
	t.Cleanup(srv.Close)
	old := geocoder
	geocoder = srv.URL
	t.Cleanup(func() { geocoder = old })
	return &calls
}

// PROTOTYPE (s-5621d2ba; the maintainer, 2026-12-05): her place for the weather is a step of her own setup, optional,
// written to the same file the app's start page wrote (now gone), read at her start. Typed as coordinates: kept as
// typed, and no search.
func TestHerPlaceInHerSetup(t *testing.T) {
	calls := fakeGeocoder(t)
	files := t.TempDir()
	path := filepath.Join(files, placeFile)
	w := Weather(files) // no place kept yet: her weather has none
	if _, _, ok := w.At(); ok {
		t.Fatal("a place before one was kept")
	}
	in := placeSetup(path, w)
	if !in.Optional || len(in.Steps) != 1 || in.Steps[0].Input != "text" {
		t.Fatalf("integration: %+v", in)
	}
	st := in.Steps[0]
	ctx := context.Background()
	if r := in.Status(ctx, nil); r.OK {
		t.Fatalf("no place yet: %+v", r)
	}
	if r := st.Check(ctx, nil, "48.85, 2.35"); !r.OK {
		t.Fatalf("a place: %+v", r)
	}
	if err := st.Save(nil, " 48.85, 2.35 "); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "48.85, 2.35\n" {
		t.Fatalf("file: %q", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v", fi.Mode())
	}
	if w, ok := place(path); !ok || w != "{lat: 48.8500, lon: 2.3500}" {
		t.Fatalf("kept: %q %v", w, ok)
	}
	// her weather has it at once, no restart (the user, 2026-12-09); her next start reads it from the file
	if lat, lon, ok := w.At(); !ok || lat != 48.85 || lon != 2.35 {
		t.Fatalf("her weather's place now: %v %v %v", lat, lon, ok)
	}
	if lat, lon, ok := Weather(files).At(); !ok || lat != 48.85 || lon != 2.35 {
		t.Fatalf("her weather's place at her next start: %v %v %v", lat, lon, ok)
	}
	if r := in.Status(ctx, nil); !r.OK {
		t.Fatalf("kept: %+v", r)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("coordinates were searched for: %d calls", n)
	}
}

// The user, 2026-12-05: her town by its name, not its coordinates. Found by the geocoder, kept as "lat, lon"; a
// country after a comma picks among towns of the same name. CONTROL: a name it does not know is refused, nothing kept.
func TestHerPlaceByItsName(t *testing.T) {
	fakeGeocoder(t)
	path := filepath.Join(t.TempDir(), ".config/nina/place")
	st := placeSetup(path, nil).Steps[0]
	ctx := context.Background()
	if r := st.Check(ctx, nil, "Paris"); !r.OK || !strings.Contains(r.Detail, "Paris, Île-de-France, France") {
		t.Fatalf("by its name: %+v", r)
	}
	if r := st.Check(ctx, nil, "Paris, Texas"); !r.OK || !strings.Contains(r.Detail, "Texas") {
		t.Fatalf("a country or region picks: %+v", r)
	}
	if err := st.Save(nil, "Paris, France"); err != nil {
		t.Fatal(err)
	}
	if w, ok := place(path); !ok || w != "{lat: 48.8534, lon: 2.3488}" {
		t.Fatalf("kept as its coordinates: %q %v", w, ok)
	}
	if r := st.Check(ctx, nil, "Nowhereville"); r.OK || !strings.Contains(r.Detail, "no place called") {
		t.Fatalf("CONTROL: an unknown name: %+v", r)
	}
	if err := st.Save(nil, "Nowhereville"); err == nil {
		t.Fatal("CONTROL: an unknown name was kept")
	}
	if w, _ := place(path); w != "{lat: 48.8534, lon: 2.3488}" {
		t.Fatalf("CONTROL: the place kept before was changed: %q", w)
	}
}
