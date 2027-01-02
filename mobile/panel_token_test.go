package nina

import (
	"os"
	"path/filepath"
	"testing"
)

// Her panel's token is made once (0600), kept across starts, and long enough for the panel (16 at least).
func TestHerPanelTokenIsMadeOnceAndKept(t *testing.T) {
	files := t.TempDir()
	a, err := ensurePanelToken(files)
	if err != nil || len(a) < 32 {
		t.Fatalf("made: %q %v", a, err)
	}
	st, _ := os.Stat(filepath.Join(files, panelTokenFile))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("its mode %v", st.Mode().Perm())
	}
	b, _ := ensurePanelToken(files)
	if b != a {
		t.Fatal("a second start made another")
	}
	if c, _ := ensurePanelToken(t.TempDir()); c == a {
		t.Fatal("CONTROL: two installations share one")
	}
}
