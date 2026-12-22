package app

import (
	"os/exec"
	"strings"
	"testing"
)

// deps: the packages PKG is built from (go list -deps), its tests left out.
func deps(t *testing.T, pkg string) map[string]bool {
	t.Helper()
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", pkg).Output()
	if err != nil {
		t.Fatalf("go list -deps %s: %v", pkg, err)
	}
	m := map[string]bool{}
	for _, l := range strings.Fields(string(out)) {
		m[l] = true
	}
	return m
}

// Her panel (web) and her buttons (gpio) are in every program built on this package: StartPlugins finds only the
// plugins a program imports (fsttm-live 6fa7ab8), and a missing one refuses her start. CONTROL: a package of the set
// that starts no plugin (nina-core's world) has neither.
func TestHerPanelAndButtonsAreImportedForStartPlugins(t *testing.T) {
	have := deps(t, ".")
	for _, p := range FsttmPlugins {
		if !have[p] {
			t.Errorf("app is not built with %s: StartPlugins refuses a config that enables it", p)
		}
	}
	if len(FsttmPlugins) != 2 {
		t.Errorf("FsttmPlugins: %v (want web and gpio)", FsttmPlugins)
	}
	w := deps(t, "github.com/nina-ai-dev/nina-core/world")
	for _, p := range FsttmPlugins {
		if w[p] {
			t.Errorf("CONTROL: nina-core's world is built with %s: the check tells nothing apart", p)
		}
	}
}
