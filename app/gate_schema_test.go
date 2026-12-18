package app

import (
	"slices"
	"testing"
)

// TestEveryVoiceCallMustQuoteTheirWords: act and evidence are required on every tool the voice is given, beside the
// tool's own required arguments (a required field is filled far more often than a sentence asking for it is followed;
// a request with no quote is held for the person's yes, s-2d98c0b9 step 6 slice 2).
func TestEveryVoiceCallMustQuoteTheirWords(t *testing.T) {
	for _, s := range []any{
		map[string]any{"type": "object", "properties": map[string]any{"intent": map[string]any{"type": "string"}}, "required": []any{"intent"}},
		map[string]any{"type": "object"},
	} {
		got, _ := withEvidence(s).(map[string]any)
		req, _ := got["required"].([]any)
		for _, want := range []any{"act", "said_to", "evidence"} {
			if !slices.Contains(req, want) {
				t.Errorf("%v: required %v, no %v", s, req, want)
			}
		}
	}
}
