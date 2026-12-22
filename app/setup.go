package app

import (
	stdlog "log"
	"os"
	"slices"
	"strings"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-live/narration"
	"github.com/nina-ai-dev/nina-live/setup"
)

// openRouterFile is the file of OpenRouter's key where this device's own config names OpenRouter (a model of her tasks,
// or her narration) and that file; else "". There is no default: one left from before would be sent to OpenRouter by
// the check at every start, on a device that does not use it (the Android app; claudia's review, 2026-12-02).
func openRouterFile(c Config) string {
	if c.Tasks.Provider == "openrouter" && c.Tasks.Key != "" {
		return c.Tasks.Key
	}
	for _, f := range c.Tasks.Fallback {
		if f.Provider == "openrouter" && f.Key != "" {
			return f.Key
		}
	}
	if p := c.Narration.Provider; p == narration.OpenRouter || p == narration.Auto {
		return c.Narration.Key
	}
	return ""
}

// geminiFile is the file of her Gemini key: the voice's, else her tasks' where their provider is Google, else the default.
// Her tasks' key file is another provider's where they use one: taken as Gemini's, the check
// would send that key to Google and a Gemini key given in the setup would be written over it.
func geminiFile(c Config, voiceKey string) string {
	if voiceKey != "" {
		return voiceKey
	}
	if c.Tasks.Provider == "google" && c.Tasks.Key != "" {
		return c.Tasks.Key
	}
	return "~/.config/nina/gemini.key"
}

// setupEndpoints: the far ends her setup's checks call, her config's where it names a fake (the SITL's Google, a
// harness's Gemini), else Google's own (e).
func setupEndpoints(c Config, e setup.Endpoints) setup.Endpoints {
	if g := strings.TrimRight(c.Services.Google.Endpoint, "/"); g != "" { // the SITL's fake Google
		e.GoogleToken, e.GoogleRevoke, e.Google = g+"/token", g+"/revoke", g
	}
	if g := strings.TrimRight(c.Services.Gemini.Endpoint, "/"); g != "" { // a harness's fake Gemini (office.sh NOKEY=1)
		e.Gemini = g
	}
	return e
}

// newSetup is her guided setup on this machine's files (her config's, or where a new machine keeps
// them: ~/.config/nina). Her narration is said word for word (the dialogue's SAY); her screens hear of
// it in the settings event; what was done goes to her log (stream setup), nothing secret in it.
func newSetup(c Config, voiceKey, tasksKey string, b Backends, d *dialogue.Dialogue, a *App, L *nlog.Log) *setup.Setup {
	or := openRouterFile(c)
	s := setup.New(setup.Paths{
		Gemini:      geminiFile(c, voiceKey),
		GeminiTasks: tasksKey,
		YouTube:     youTubeKeyFile(c),
		OpenRouter:  or,
		Google:      firstOf(c.Services.Google.Token, "~/.config/nina/google-token.json"),
		Client:      "~/.config/nina/google-oauth-client.json",
		Clients:     "~/.config/nina",
		SearXNG:     c.Search.SearXNG,
	})
	if or == "" { // not a step here at all: neither checked at a start (a hidden one is), nor found by an action
		s.List = slices.DeleteFunc(s.List, func(in setup.Integration) bool { return in.ID == "openrouter" })
	}
	s.E = setupEndpoints(c, s.E)
	// her narration of the setup goes to her screens (event setup_say), and the page says it with the browser's own
	// speech (Chrome's; Firefox and a browser without it: the text alone): during a first setup there is no Gemini
	// key yet, so no voice of hers to say it (the user, 2026-11-28)
	s.Say = func(text string) { d.Log("setup_say", map[string]any{"text": text}) }
	s.WhatsApp = func() setup.WhatsApp { // her channel, a plugin's (the communication plugin's WhatsApp)
		for _, ch := range a.chans {
			if w, ok := ch.(setup.WhatsApp); ok {
				return w
			}
		}
		return nil
	}
	s.Restart = b.Restart
	if s.Restart == nil {
		s.Restart = func() {
			stdlog.Print("setup: ending, to start again with her new keys (her service starts her)")
			os.Exit(75) // EX_TEMPFAIL: systemd's Restart=on-failure starts her again
		}
	}
	s.Log = func(kind string, data map[string]any) {
		verb, _ := data["verb"].(string)
		in, _ := data["integration"].(string)
		L.Append(now(), "setup", verb, in, "", data, 1)
	}
	return s
}

// withIntegrations is her own integrations, then her plugins' (in the plugins' order: Google's, then the
// communication plugin's WhatsApp, as her settings page showed them before the plugins).
func withIntegrations(own, plugins []setup.Integration) []setup.Integration {
	return append(append([]setup.Integration(nil), own...), plugins...)
}
