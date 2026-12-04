package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Her charter split (premises-binding work 3): bound to a house (Home Assistant's charter/house.md, its copy in
// testdata), it is today's charter byte for byte (testdata/charter/today-*.md: prompts/nina.md and voice.md before the
// split, {{home}} filled the same way). With no binding, her defaults fill every slot and nothing of a house is left.
// CONTROLS: a slot neither fills is an error; a fragment naming a slot twice is refused.
func TestHerCharterIsTodaysInAHouseAndHasNoHouseWithout(t *testing.T) {
	const place = "The home's rooms: kitchen, bedroom."
	todayP, _ := os.ReadFile("testdata/charter/today-nina.md")
	todayV, _ := os.ReadFile("testdata/charter/today-voice.md")
	today := string(todayP) + "\n\n" + strings.ReplaceAll(string(todayV), "{{home}}", place)
	persona, voice := filepath.Join("..", "prompts", "nina.md"), filepath.Join("..", "prompts", "voice.md")
	house, err := charterOf(persona, voice, "testdata/charter/house.md", place)
	if err != nil {
		t.Fatal(err)
	}
	if house != today {
		a, b := []rune(house), []rune(today)
		i := 0
		for i < len(a) && i < len(b) && a[i] == b[i] {
			i++
		}
		t.Fatalf("a house's charter is not today's: differs at %d: %q vs %q", i, string(a[i:min(len(a), i+80)]), string(b[i:min(len(b), i+80)]))
	}
	none, err := charterOf(persona, voice, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"{{", "the house", "this home", "Home Assistant", "home_lights", "home_air", "ventilation", "lives here too"} {
		if strings.Contains(none, w) {
			t.Errorf("with no premises, her charter says %q", w)
		}
	}
	if old, err := charterOf("testdata/charter/today-nina.md", "testdata/charter/today-voice.md", "", place); err != nil || old != today {
		t.Errorf("prompts from before the split ({{home}}): %v", err)
	}
	if _, err := assembleCharter([]byte("{{premises.nowhere}}"), []byte(""), nil, nil, ""); err == nil {
		t.Error("CONTROL: a slot nobody fills")
	}
	if _, err := charterSlots([]byte("<!-- slot: a -->\nx\n<!-- slot: a -->\ny\n")); err == nil {
		t.Error("CONTROL: a slot twice")
	}
}
