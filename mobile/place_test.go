package nina

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// PROTOTYPE (s-5621d2ba; the maintainer, 2026-12-05): her place for the weather is a step of her own setup, optional,
// written to the same file the app's start page wrote (now gone), read at her start.
func TestHerPlaceInHerSetup(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".config/nina/place")
	in := placeSetup(path)
	if !in.Optional || len(in.Steps) != 1 || in.Steps[0].Input != "text" {
		t.Fatalf("integration: %+v", in)
	}
	st := in.Steps[0]
	ctx := context.Background()
	if r := in.Status(ctx, nil); r.OK {
		t.Fatalf("no place yet: %+v", r)
	}
	if r := st.Check(ctx, nil, "somewhere"); r.OK {
		t.Fatalf("not a place: %+v", r)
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
		t.Fatalf("read at her start: %q %v", w, ok)
	}
	if r := in.Status(ctx, nil); !r.OK {
		t.Fatalf("kept: %+v", r)
	}
}
