package app

import (
	"os"
	"path/filepath"
	"testing"
)

// The charter says the home's rooms from its map, in the slots' order; no map, nothing.
func TestTheCharterSaysTheHomesRoomsFromItsMap(t *testing.T) {
	p := filepath.Join(t.TempDir(), "home.map.json")
	os.WriteFile(p, []byte(`{"rooms": {"_doc": "x", "r10": {"name": "attic"}, "r2": {"name": "bedroom"},
		"r1": {"name": "living room", "words": ["living room", "lounge", "lab"]}, "r5": {"words": ["office", "study"]}}}`), 0o644)
	if got, want := homeLine(p), "The home has a living room (also called lounge, lab), a bedroom, an office (also called study) and an attic."; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	if got := homeLine(filepath.Join(t.TempDir(), "none.json")); got != "" {
		t.Fatalf("no map: %q", got)
	}
	// a map with no room (an office with no home provider, plagiator 2026-12-09): she is told it has none
	os.WriteFile(p, []byte(`{"rooms": {}, "lights": {}, "thermometers": {}}`), 0o644)
	if got := homeLine(p); got != noRooms {
		t.Fatalf("no rooms: %q", got)
	}
}
