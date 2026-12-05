package dialoguegate

import (
	"context"
	"testing"
)

func TestDeviceActuationChecksTheTurnRatherThanTheToolQuote(t *testing.T) {
	for _, tt := range []struct {
		tool, words string
		held        bool
	}{
		{"home_lights", "Nina, is the lamp on?", true},
		{"home_habits", "What did you do last time?", true},
		{"home_habits", "Do the usual, please.", false},
		{"home_comfort", "How warm is the bedroom?", false},
		{"home_air", "Could you check whether the fan is on", true},
		{"home_air", "Should the bedroom fan be on", true},
		{"home_air", "Would the bedroom fan be on in night mode", true},
		{"home_air", "Could you start the bedroom fan?", false},
		{"home_air", "Would you mind switching on the bedroom fan", false},
	} {
		ctx := WithPersonWords(context.Background(), tt.words)
		if got := CheckDeviceActuation(ctx, tt.tool, nil) != ""; got != tt.held {
			t.Errorf("%s for %q held=%v, want %v", tt.tool, tt.words, got, tt.held)
		}
	}
}
