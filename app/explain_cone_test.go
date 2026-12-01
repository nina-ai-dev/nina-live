package app

import "testing"

// The why-cone is on unless her config says explain: {cone: false} (the user, 2026-12-01: "keep it on").
func TestTheConeIsOnUnlessTurnedOff(t *testing.T) {
	for _, c := range []struct {
		yaml string
		off  bool
	}{{"name: nina\n", false}, {"explain: {cone: true}\n", false}, {"explain: {cone: false}\n", true}, {"explain: {stop: repeat}\n", false}} {
		var cfg Config
		if err := LoadConfig([]byte(c.yaml), &cfg); err != nil {
			t.Fatalf("%q: %v", c.yaml, err)
		}
		if got := ConeOff(cfg); got != c.off {
			t.Errorf("%q: off %v, want %v", c.yaml, got, c.off)
		}
	}
}
