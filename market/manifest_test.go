package market

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A plugin.yaml changed on disk is read anew: by its time, by its size, and one written just now each time; one gone is
// an error, whatever was read of it before.
func TestManifestReadsAChangedFileAnew(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "plugin.yaml")
	old := time.Now().Add(-time.Hour)
	put := func(text string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if !at.IsZero() {
			if err := os.Chtimes(f, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := func(v string) {
		t.Helper()
		var m struct {
			Version string `yaml:"version"`
		}
		if err := Manifest(dir, &m); err != nil || m.Version != v {
			t.Fatalf("version %q, %v; want %q", m.Version, err, v)
		}
	}
	put("version: 0.1.0\n", old)
	want("0.1.0")
	want("0.1.0")
	put("version: 0.1.1\n", old.Add(time.Second)) // the same size, another time
	want("0.1.1")
	put("version: 0.1.10\n", old.Add(time.Second)) // the same time, another size
	want("0.1.10")
	put("version: 0.2.0\n", time.Time{}) // written now, twice: the same size, perhaps the same time
	want("0.2.0")
	put("version: 0.3.0\n", time.Time{})
	want("0.3.0")
	put("", old)
	want("")
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	if err := Manifest(dir, &struct{}{}); !os.IsNotExist(err) {
		t.Fatalf("a file gone: %v", err)
	}
}
