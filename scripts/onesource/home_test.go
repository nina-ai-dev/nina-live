package onesource

import (
	"os/exec"
	"strings"
	"testing"
)

// Moved: the home's packages that nina-split step 8 (2026-12-22) moved to github.com/nina-ai-dev/nina-home.
var Moved = []string{
	"github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home",
	"github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/place",
	"github.com/metis-lang-dev/metis-runtime/pkg/homeworld",
}

// stale: the packages of DEPS that are in Moved.
func stale(deps []string) []string {
	var out []string
	for _, d := range deps {
		for _, m := range Moved {
			if d == m {
				out = append(out, d)
			}
		}
	}
	return out
}

// nina-live's home is nina-home's: nothing it builds links the old home packages, so two home types never meet in one
// program. CONTROL: a list holding metis-worlds' home is caught.
func TestNinaLiveLinksTheHomeFromNinaHomeOnly(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "./...")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	if s := stale(deps); len(s) > 0 {
		t.Errorf("nina-live links %v: import github.com/nina-ai-dev/nina-home's home, place and homeworld", s)
	}
	n := 0
	for _, d := range deps {
		if strings.HasPrefix(d, "github.com/nina-ai-dev/nina-home/") {
			n++
		}
	}
	if n == 0 {
		t.Errorf("nina-live links nothing of nina-home: is its home elsewhere?")
	}
	if s := stale([]string{"fmt", Moved[0]}); len(s) != 1 {
		t.Errorf("CONTROL: metis-worlds' home is not caught: %v", s)
	}
}
