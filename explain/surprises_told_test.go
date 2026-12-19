package explain

import (
	"context"
	"strings"
	"testing"
	"time"
)

// "What surprised you?" is told from her Surprises page: each surprise in its own plain sentence, the same one with
// how often, never her records' workings (the user's Pixel, 2026-12-19: she said "four surprises are waiting in the
// open queue, none taken yet, and the rules are holding steady": "Nina narrated part of the system prompt, which is
// not acceptable"). CONTROL: dismissed ones are not told, and with none she says so without a model.
func TestHerSurprisesAreToldInPlainWordsOnly(t *testing.T) {
	x, _ := traced(t, 5000)
	x.WS = &Workspace{Dir: t.TempDir()}
	for i, w := range []string{"The hallway light did not answer.", "The hallway light did not answer.", "The kettle stayed on."} {
		if _, err := x.WS.Drop("air", map[string]any{"kind": "deed", "n": i}, w, time.Unix(4000+int64(i), 0)); err != nil {
			t.Fatal(err)
		}
	}
	var sys, prompt string
	x.Ask = func(_ context.Context, s, p string) (string, error) { sys, prompt = s, p; return "Told.", nil }
	if text, err := x.Surprises(context.Background(), "What surprised you?"); err != nil || text != "Told." {
		t.Fatalf("%q, %v", text, err)
	}
	for _, w := range []string{"The kettle stayed on.", "The hallway light did not answer. (2 times)"} {
		if !strings.Contains(prompt, w) {
			t.Errorf("%q not given: %s", w, prompt)
		}
	}
	for _, w := range []string{"open", "taken", "ruled", "status", "runtime", "By status", "{", "loop"} {
		if strings.Contains(prompt, w) {
			t.Errorf("her workings given (%q): %s", w, prompt)
		}
	}
	if strings.Contains(sys, "how many wait for the loop") || !strings.Contains(sys, "Never speak of her workings") || !strings.Contains(sys, "in the first person") {
		t.Errorf("the instruction: %s", sys)
	}
	// CONTROL: the person dismissed them on her page: nothing to tell, and no model asked
	var ids []string
	for _, e := range x.WS.Page(time.Unix(5000, 0)) {
		ids = append(ids, e.IDs...)
	}
	if err := x.WS.Seen(ids); err != nil {
		t.Fatal(err)
	}
	asked := false
	x.Ask = func(context.Context, string, string) (string, error) { asked = true; return "x", nil }
	if text, _ := x.Surprises(context.Background(), ""); text != "Nothing has surprised me lately." || asked {
		t.Errorf("%q (model asked: %v)", text, asked)
	}
}
