package nina

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// waitsHere blocks until released: a goroutine whose stack the dump must name.
func waitsHere(ready chan<- struct{}, release <-chan struct{}) {
	close(ready)
	<-release
}

// A hang's dump names what each goroutine waits on (her app's watchdog writes it before it starts her again).
// CONTROL: a path that cannot be written says why, and writes nothing.
func TestGoroutinesNamesWhatEachWaitsOn(t *testing.T) {
	ready, release := make(chan struct{}), make(chan struct{})
	go waitsHere(ready, release)
	<-ready
	defer close(release)
	p := filepath.Join(t.TempDir(), "hang-go.txt")
	if why := Goroutines(p); why != "" {
		t.Fatalf("Goroutines: %s", why)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "waitsHere") || !strings.Contains(s, "chan receive") {
		t.Fatalf("the dump does not name the waiting goroutine and what it waits on:\n%.2000s", s)
	}
	if why := Goroutines(filepath.Join(t.TempDir(), "no", "such", "dir", "x.txt")); why == "" {
		t.Fatal("CONTROL: an unwritable path said nothing")
	}
}
