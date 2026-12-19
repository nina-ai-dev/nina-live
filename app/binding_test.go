package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The widest installed image runs (nina-narratives methodology/PREMISES-AND-ROLES.md; the maintainer, 2026-12-19:
// "generic Nina should have no binding … no role should be assigned"): of the installed plugins that bring a
// composition, the one whose members contain every other's; nothing in her config chooses. A plugin that brings only
// data competes with none. CONTROLS: none installed, her own image (nil); a plugin turned off brings nothing; two
// images of which neither contains the other: the larger runs and the other is named as left out; a composition that
// cannot be read, or a charter leaving its plugin, is warned of and not taken.
func TestTheWidestInstalledImageRuns(t *testing.T) {
	dir := t.TempDir()
	mk := func(name, manifest string, members ...string) Plugin {
		d := filepath.Join(dir, name)
		os.MkdirAll(filepath.Join(d, "domains"), 0o755)
		os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte("name: "+name+"\n"+manifest), 0o644)
		if len(members) > 0 {
			os.WriteFile(filepath.Join(d, "domains", "composition.yaml"), []byte("specialists: ["+strings.Join(members, ", ")+"]\n"), 0o644)
		}
		return Plugin{Name: name, Path: d}
	}
	image := "skill: {composition: domains/composition.yaml}\n"
	personality := mk("personality", image, "timers", "music", "attention")
	household := mk("household", "skill: {composition: domains/composition.yaml, day: day.yaml}\n", "timers", "music", "attention", "devices", "air")
	car := mk("car", image, "timers", "music", "seats", "route")
	older := mk("office-worker", "binds: {premises: office, role: community-organizer, composition: domains/composition.yaml}\n", "timers", "music", "attention", "devices")
	data := mk("almanac", "skill: {day: day.yaml}\n")
	plain := mk("search", "")
	broken := mk("broken", image) // names a composition it does not have
	evil := mk("evil", "binds: {premises: lair, charter: ../../etc/passwd}\n")
	var warned []string
	warn := func(f string, a ...any) { warned = append(warned, fmt.Sprintf(f, a...)) }
	runs := func(off map[string]bool, listed ...Plugin) (string, []string) {
		t.Helper()
		b, err := activeBinding(listed, off, warn)
		if err != nil {
			t.Fatal(err)
		}
		if b == nil {
			return "", nil
		}
		return b.Plugin, b.leftOut
	}
	if got, _ := runs(nil, plain); got != "" {
		t.Fatalf("CONTROL: nothing installed brings an image, and %s's runs", got)
	}
	if got, left := runs(nil, plain, personality); got != "personality" || len(left) != 0 {
		t.Fatalf("her personality alone: %s, left out %v", got, left)
	}
	// installed in either order, whatever her config says: the household's contains her personality's
	for _, listed := range [][]Plugin{{personality, household, plain}, {household, plain, personality}} {
		if got, left := runs(nil, listed...); got != "household" || len(left) != 0 {
			t.Fatalf("the household's image contains her personality's: %s runs, left out %v", got, left)
		}
	}
	if got, _ := runs(map[string]bool{"household": true}, personality, household); got != "personality" {
		t.Fatalf("CONTROL: the household turned off, and %s's image runs", got)
	}
	// neither contains the other: the larger runs, the other is said
	got, left := runs(nil, car, household, personality)
	if got != "household" || !slices.Equal(left, []string{"car"}) {
		t.Fatalf("CONTROL: two images apart: %s runs, left out %v", got, left)
	}
	if said := premisesChoice([]Plugin{car, household, personality}, nil); !strings.Contains(said, "household and car each bring a whole set of rules") || !strings.Contains(said, "she runs household's") {
		t.Fatalf("her Plugins card is told %q", said)
	}
	if said := premisesChoice([]Plugin{household, personality}, nil); said != "" {
		t.Fatalf("CONTROL: one contains the other, and her card is told %q", said)
	}
	// the older block is read as the same thing, its premises no longer a choice
	if got, left := runs(nil, older, personality); got != "office-worker" || len(left) != 0 {
		t.Fatalf("an older plugin's binds: %s, left out %v", got, left)
	}
	// data alone competes with no image, and is hers when no image is brought
	if got, _ := runs(nil, data, personality); got != "personality" {
		t.Fatalf("a plugin of data beside an image: %s", got)
	}
	if got, _ := runs(nil, data, plain); got != "almanac" {
		t.Fatalf("a plugin of data alone: %q", got)
	}
	warned = nil
	if got, _ := runs(nil, broken, evil, personality); got != "personality" || len(warned) != 2 {
		t.Fatalf("CONTROL: a composition that is not there, a charter leaving its plugin: %s runs, warned %v", got, warned)
	}
}

// A premises on top of the home reads its own map until her home's providers discover one (the maintainer,
// 2026-12-13): the one its binds: names, else its only world/*.map.json; with none, or several and none named, no
// map (an empty one), never the house's catalog map.
func TestAPremisesReadsItsOwnMapUntilOneIsDiscovered(t *testing.T) {
	for _, trial := range []struct {
		name, fallback string
		maps           []string
		want           string // the plugin's file, or "" the empty map
	}{
		{name: "its only map", maps: []string{"office.map.json"}, want: "world/office.map.json"},
		{name: "the one it names", fallback: "world/b.map.json", maps: []string{"a.map.json", "b.map.json"}, want: "world/b.map.json"},
		{name: "none", want: ""},
		{name: "several, none named", maps: []string{"a.map.json", "b.map.json"}, want: ""},
	} {
		t.Run(trial.name, func(t *testing.T) {
			dir, house := t.TempDir(), t.TempDir()
			for _, m := range trial.maps {
				if err := os.MkdirAll(filepath.Join(dir, "world"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "world", m), []byte(`{"rooms":{"r1":{"name":"studio"}}}`), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var c Config
			c.Log = filepath.Join(t.TempDir(), "nina.db")
			c.Home.Root = house
			b := &binding{Dir: dir}
			b.Premises, b.Map, b.FallbackMap = "office", "discover", trial.fallback
			fallback, err := b.ownMap(&c)
			if err != nil {
				t.Fatal(err)
			}
			c.Home.Fallback, c.Home.Discover = fallback, true
			got := MapPath(c)
			if trial.want != "" {
				if got != filepath.Join(dir, filepath.FromSlash(trial.want)) {
					t.Fatalf("her map before any discovery is %s, not the premises' %s", got, trial.want)
				}
				return
			}
			if strings.HasPrefix(got, house) || strings.HasPrefix(got, dir) {
				t.Fatalf("with no map of its own she reads %s", got)
			}
			if b, err := os.ReadFile(got); err != nil || strings.TrimSpace(string(b)) != "{}" {
				t.Fatalf("with no map of its own she reads %s: %q %v", got, b, err)
			}
		})
	}
	t.Run("a named map that leaves the plugin", func(t *testing.T) {
		b := &binding{Dir: t.TempDir()}
		b.Premises, b.Map, b.FallbackMap = "office", "discover", "../house/world/home.map.json"
		if _, err := b.ownMap(&Config{}); err == nil {
			t.Fatal("a fallback_map outside the plugin was taken")
		}
	})
}
