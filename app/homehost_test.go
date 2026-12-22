package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/hostkit"
	"github.com/nina-ai-dev/nina-home/homehost"
)

// stubWorld is a world of no home: the CONTROL's.
type stubWorld struct{}

func (stubWorld) Backend() string   { return "stub" }
func (stubWorld) NextBeat()         {}
func (stubWorld) SetComposed(bool)  {}
func (stubWorld) Sem() *hostkit.Sem { return nil }

// Her home on the composition host is nina-home's (nina-split step 8b): the world her rules run on is homehost's,
// registered by its import, never one the runtime holds. CONTROL: with another kind of world registered, homehost
// says the world is not the home's.
func TestTheHomeHerRulesRunOnIsNinaHomes(t *testing.T) {
	root := t.TempDir()
	b, err := os.ReadFile(filepath.Join("..", "homedomain", "testdata", "home.wired.map.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "world"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "world", "home.map.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := homehost.Of(&hostkit.Shared{Root: root}); err != nil {
		t.Errorf("the registered world is not nina-home's: %v", err)
	}

	hostkit.RegisterWorld(hostkit.WorldKind{Name: "stub", Open: func(*hostkit.Shared) (hostkit.World, error) { return stubWorld{}, nil }})
	t.Cleanup(func() { hostkit.RegisterWorld(homehost.Kind) })
	if _, err := homehost.Of(&hostkit.Shared{Root: root}); err == nil {
		t.Error("CONTROL: a stub world was taken for the home")
	}
}
