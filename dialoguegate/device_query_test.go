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

func TestDeviceActuationDistinguishesRequestsFromQuestions(t *testing.T) {
	tests := []struct {
		words string
		held  bool
	}{
		{"Is the bedroom ventilation running?", true},
		{"Is the bedroom ventilation running", true},
		{"Did you turn the fan on?", true},
		{"Should I turn it on?", true},
		{"Can the bedroom fan turn on automatically?", true},
		{"Which light did you turn off?", true},
		{"What mode is the living room fan in?", true},
		{"How’s the living room light on?", true},
		{"It's dark in here, is the hall light on?", true},
		{"Could you tell me if the fan is on?", true},
		{"Can I get a status update on the fan?", true},
		{"Do you mind if I turn on the radio?", true},
		{"Why didn’t you turn the heater on?", true},
		{"If I asked you to turn off the living room light, would you?", true},
		{"If I asked you to, would you turn off the living room light?", true},
		{"Suppose I leave early, can you turn on the fan?", true},
		{`The note says, “Turn the fan off.” Is that what it means?`, true},
		{"Is the fan running and is the heater on?", true},
		{"The fan was loud. How long was it running?", true},
		{"It's dark in here, can you turn the light on?", false},
		{"Can I have the lights on?", false},
		{"Could we get the bedroom ventilation running?", false},
		{"Is it possible to turn on the fan?", false},
		{"Do you mind turning the music off?", false},
		{"Why don’t you start the ventilation?", false},
		{"Lights on, please?", false},
		{"Turn it on, would you?", false},
		{"Would you please switch on the fan?", false},
		{"Nina, I’m home. Please turn off the porch lamp?", false},
		{"Is the fan running? Set the lights to night mode.", false},
		{"Is the bedroom fan on and can you turn it off?", false},
		{"The room is bright but turn the lamp off, please.", false},
		{"It's stuffy; would you mind starting the fan?", false},
		{"Could you turn the fan on and tell me what mode it is in?", false},
		{"Is it cold in here? Leave the ventilation off, please.", false},
		{"Start the fan!", false},
	}
	for _, tt := range tests {
		t.Run(tt.words, func(t *testing.T) {
			ctx := WithPersonWords(context.Background(), tt.words)
			if got := CheckDeviceActuation(ctx, "home_air", nil) != ""; got != tt.held {
				t.Errorf("held=%v, want %v", got, tt.held)
			}
		})
	}
}

func TestDeviceActuationChecksCorrectionsAcrossTheTurn(t *testing.T) {
	for _, tt := range []struct {
		words string
		held  bool
	}{
		{"Turn on the living room light, no, the bedroom one, actually both, wait, neither", true},
		{"Turn on the living room light no wait neither", true},
		{"Turn on the living room light no the bedroom one", true},
		{"Play music actually leave it off", true},
		{"Switch on the lamp. Scratch that.", true},
		{"Turn off the bedroom light, no, the living room one", true},
		{"Play music, actually leave it off.", true},
		{"Never mind, please", true},
		{"No, turn on the bedroom light", false},
		{"Actually, turn on the bedroom light", false},
		{"Turn on the hall light and the kitchen light", false},
		{"Turn the lights on, don't wait", false},
		{"Turn up the music no more than one notch", false},
		{"Good night, but keep the living room bright", false},
	} {
		t.Run(tt.words, func(t *testing.T) {
			ctx := WithPersonWords(context.Background(), tt.words)
			if got := CheckDeviceActuation(ctx, "home_lights", nil) != ""; got != tt.held {
				t.Errorf("held=%v, want %v", got, tt.held)
			}
		})
	}
}
