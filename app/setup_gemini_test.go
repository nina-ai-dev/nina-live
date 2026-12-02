package app

import "testing"

// Her tasks' key file is the Gemini key's only where her tasks use Google: another provider's key is never checked
// with Google, nor written over by a Gemini key.
func TestTheGeminiKeyIsNeverAnotherProvidersFile(t *testing.T) {
	for _, tc := range []struct{ what, conf, voice, want string }{
		{"the voice's key first", "tasks: {enabled: true, provider: google, model: m, key: ~/t.key}\n", "~/voice.key", "~/voice.key"},
		{"Google's tasks", "tasks: {enabled: true, provider: google, model: m, key: ~/t.key}\n", "", "~/t.key"},
		{"Anthropic's tasks", "tasks: {enabled: true, provider: anthropic, model: x, key: ~/anthropic.key}\n", "", "~/.config/nina/gemini.key"},
		{"no tasks", "log: x\n", "", "~/.config/nina/gemini.key"},
	} {
		var c Config
		if err := LoadConfig([]byte(tc.conf), &c); err != nil {
			t.Fatal(err)
		}
		if got := geminiFile(c, tc.voice); got != tc.want {
			t.Errorf("%s: the Gemini key's file is %q, not %q", tc.what, got, tc.want)
		}
	}
}
