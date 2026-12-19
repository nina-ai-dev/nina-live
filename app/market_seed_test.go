package app

import (
	"os"
	"path/filepath"
	"testing"
)

// seedMarket: a marketplace on disk listing one plugin, as the build's plugin_markets: would name it.
func seedMarket(t *testing.T, dir, name string) string {
	t.Helper()
	mk := filepath.Join(dir, name)
	os.MkdirAll(filepath.Join(mk, ".nina-plugin"), 0o755)
	os.MkdirAll(filepath.Join(mk, "plugins", "chess"), 0o755)
	os.WriteFile(filepath.Join(mk, ".nina-plugin", "marketplace.json"), []byte(`{"name": "`+name+`", "owner": {"name": "o"}, "plugins": [{"name": "chess", "source": "./plugins/chess"}]}`), 0o644)
	os.WriteFile(filepath.Join(mk, "plugins", "chess", "plugin.yaml"), []byte("name: chess\nversion: 0.1.0\n"), 0o644)
	return mk
}

// G4 (the user, 2026-12-19): a fresh install starts with the build's marketplace added, its plugins on her settings to
// pick from, nothing installed. CONTROL: a store that has its own list (one the person added, or one they emptied) is
// not changed by it.
func TestAFreshInstallStartsWithTheBuildsMarketplace(t *testing.T) {
	tmp := t.TempDir()
	release := seedMarket(t, tmp, "release-market")

	m := newMarket(Config{PluginStore: filepath.Join(tmp, "fresh")}, nil)
	told := 0
	m.Changed = func() { told++ }
	m.seed([]string{release})
	known, _ := m.st.Marketplaces()
	installed, _ := m.st.Installed()
	if _, ok := known["release-market"]; !ok || len(known) != 1 || told != 1 || len(installed) != 0 {
		t.Fatalf("fresh install: known %v, told %d, installed %v", known, told, installed)
	}
	if av, _ := m.View()["available"].([]map[string]any); len(av) == 0 {
		t.Fatalf("its plugins not offered: %v", m.View())
	}

	// CONTROL: the person's own marketplace, and no other added over it
	own := seedMarket(t, tmp, "own-market")
	m2 := newMarket(Config{PluginStore: filepath.Join(tmp, "theirs")}, nil)
	if _, err := m2.st.AddMarketplace(own); err != nil {
		t.Fatal(err)
	}
	m2.seed([]string{release})
	if known, _ := m2.st.Marketplaces(); len(known) != 1 || known["own-market"].From == "" {
		t.Fatalf("their list overwritten: %v", known)
	}

	// CONTROL: they removed the one they had: an empty list is theirs too, not a fresh install
	if err := m2.st.RemoveMarketplace("own-market"); err != nil {
		t.Fatal(err)
	}
	m2.seed([]string{release})
	if known, _ := m2.st.Marketplaces(); len(known) != 0 {
		t.Fatalf("their emptied list seeded again: %v", known)
	}
}
