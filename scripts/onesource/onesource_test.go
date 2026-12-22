package onesource

import (
	"os"
	"path/filepath"
	"testing"
)

// nina-live holds no copy of nina-core's packages or data: they come from the pin. CONTROL: a directory of the set
// made in a tree is found.
func TestNinaLiveHasNoCopyOfNinaCore(t *testing.T) {
	if c := Copies("../.."); len(c) != 0 {
		t.Errorf("nina-live has nina-core's %v: import them from github.com/nina-ai-dev/nina-core (the pin), not a copy", c)
	}
	tree := t.TempDir()
	for _, d := range []string{"world", "prompts", "homedomain"} {
		if err := os.MkdirAll(filepath.Join(tree, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if c := Copies(tree); len(c) != 2 || c[0] != "world" || c[1] != "prompts" {
		t.Errorf("CONTROL: a tree with world/, prompts/ and homedomain/ gives %v (want [world prompts])", c)
	}
}
