package dialoguegate

import (
	"context"
	"testing"
)

func TestSceneSweepChecksTheWholeTurn(t *testing.T) {
	for _, tt := range []struct {
		words, except string
		held          bool
	}{
		{"Good night Nina, I'm off to sleep", "", false},
		{"Noapte bună, Nina!", "", false},
		{"Night mode, keep the living room bright for me", "", true},
		{"Night mode, keep the living room bright for me", "living room", false},
		{"Night mode, keep the living room bright for me", "bedroom", true},
		{"Night mode, except the living room and the kitchen", "living room", true},
		{"Set night mode if the windows are closed, except the living room", "living room", true},
		{"Set night mode", "living room", true},
	} {
		ctx := WithPersonWords(context.Background(), tt.words)
		question := CheckSceneSweep(ctx, "home_scenes", map[string]any{"intent": "NIGHT", "except": tt.except})
		if (question != "") != tt.held {
			t.Errorf("scene for %q except %q returned %q, want held %v", tt.words, tt.except, question, tt.held)
		}
	}
}
