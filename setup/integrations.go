package setup

import (
	"context"
	"strings"
)

// Integrations are what Nina herself can be given: her keys, her channel (WhatsApp), Home Assistant. A plugin
// brings its own (Google's: nina-google-plugin), put before WhatsApp by the app; her settings page shows the
// ones not hidden (Google and WhatsApp, 2026-11-28).
func Integrations() []Integration {
	return []Integration{
		{ID: "gemini", Title: "Gemini key", Hidden: true, Why: "her voice, her ears and her tasks: without it she cannot talk",
			Steps: []Step{{
				ID: "key", Title: "A Gemini API key", Input: "secret", URL: "https://aistudio.google.com/apikey",
				Text: "In AI Studio: Create API key, copy it, paste it here.",
				Say: "Open Google AI Studio's page. Sign in with your Google account, press Create API key, " +
					"choose your Nina project if you made one, or let it make one, then copy the key and paste it into my settings.",
				Check: checkGemini, Save: saveKey(func(p Paths) string { return p.Gemini }, ""),
			}}},
		{ID: "search", Title: "Web search", Hidden: true, Why: "what she finds on the web: her own search engine first, then Google's through Gemini", Optional: true,
			Status: func(ctx context.Context, s *Setup) Result {
				if r := checkSearXNG(ctx, s, ""); r.OK {
					return r
				}
				if g := checkGemini(ctx, s, ""); g.OK {
					return Result{OK: true, Detail: "Google's search through the Gemini key (no SearXNG of her own)"}
				}
				return Result{Detail: "no search: neither SearXNG nor a Gemini key"}
			},
			Steps: []Step{{
				ID: "searxng", Title: "Her search engine", URL: "https://docs.searxng.org/admin/installation-docker.html",
				Text: "SearXNG on this machine answers? Else her searches go through Gemini (skip).",
				Say: "My web search tries a search engine of my own first, SearXNG, then Google's through the Gemini key. I am checking whether SearXNG answers on this machine. " +
					"If you have none, skip this: Gemini's search is enough.",
				Check: checkSearXNG,
			}}},
		{ID: "openrouter", Title: "OpenRouter key", Hidden: true, Why: "backup models for her tasks when Google's are busy", Optional: true,
			Steps: []Step{{
				ID: "key", Title: "An OpenRouter key", Input: "secret", URL: "https://openrouter.ai/settings/keys",
				Text: "Create key, name Nina, set a weekly limit, copy it at once, paste here.",
				Say: "OpenRouter gives me other models when Google's are busy. Sign in, press Create key, name it Nina, and give it a weekly credit limit, " +
					"so I can never spend more than you allow. Copy the key at once, it is shown only once, and paste it into my settings.",
				Check: checkOpenRouter, Save: saveKey(func(p Paths) string { return p.OpenRouter }, "OPENROUTER_API_KEY"),
			}}},
		{ID: "whatsapp", Title: "WhatsApp", Why: "her own chat on your number: messages to and from her", Optional: true,
			Status: now(checkWhatsApp),
			Steps: []Step{{
				ID: "link", Title: "Link her as a device", Input: "whatsapp",
				Text: "Show the code; on the phone: WhatsApp, Settings, Linked devices, Link a device; scan it.",
				Say: "Press Show the code. Then on your phone open WhatsApp, go to Settings, Linked devices, and press Link a device. Point the phone at the code on my screen. " +
					"When it is linked I will say so.",
				Check: checkWhatsApp,
			}}},
		{ID: "home_assistant", Title: "Home Assistant", Hidden: true, Why: "the home's devices and sensors (lights, climate, music, presence)", Optional: true,
			Steps: []Step{{
				ID: "token", Title: "A long-lived token", Input: "secret", URL: "{hass}/profile/security",
				Text: "Long-lived access tokens: Create token, name Nina, copy it at once, paste here.",
				Say: "In Home Assistant's security page of your profile, scroll to Long-lived access tokens and press Create token. Name it Nina, copy it at once, " +
					"it is shown only once, and paste it into my settings.",
				Check: checkHass, Save: saveKey(func(p Paths) string { return p.HassToken }, ""),
			}}},
	}
}

func checkWhatsApp(_ context.Context, s *Setup, _ string) Result {
	w := s.whatsApp()
	if w == nil {
		return Result{Detail: "WhatsApp is not enabled in her config (whatsapp.enabled)"}
	}
	if w.Linked() {
		return Result{OK: true, Detail: "my device is linked"}
	}
	return Result{Detail: "not linked yet"}
}

// now is a step's check as an integration's status (what is there now).
func now(check func(context.Context, *Setup, string) Result) func(context.Context, *Setup) Result {
	return func(ctx context.Context, s *Setup) Result { return check(ctx, s, "") }
}

func andList(xs []string) string {
	switch len(xs) {
	case 0:
		return "nothing"
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
