package nina

import (
	"context"
	"fmt"
	"strings"

	fmobile "github.com/nina-ai-dev/fsttm-live/pkg/mobile"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// The Android plugin (nina-pocket plugin.yaml: name nina-android, kind endpoints, built into the app; the user,
// 2026-11-28: "android plugin goes directly with app ... respect interfaces ... media player and android
// intents ... translation from nina llm intents to android intents"). Its parts meet the persona's interfaces:
//
//   - the music domain's backend (music.Backend): the app's own media player plays the station her music rules
//     chose (radio-browser, the place's languages), stops, sets its volume;
//   - her timers stay the persona's (her world, she rings them); the Clock app only when asked for by name;
//   - one tool, android: her intents as Android intents that only open things: the person finishes the act in the
//     app that opens (a number dialled, not called; a message composed, not sent).
//
// Each reaches the app through its fixed device actions (fsttm-live pkg/mobile Act), never a raw intent.

// androidMusic is the music domain's backend on the phone: the app's media player.
type androidMusic struct{}

func act(kind string, args map[string]any) error {
	out, err := fmobile.Act(kind, args)
	if err != nil {
		return err
	}
	if out["status"] == "error" {
		return fmt.Errorf("%v", out["error"])
	}
	return nil
}

func (androidMusic) Play(_ context.Context, url string) error {
	return act("radio.play", map[string]any{"url": url})
}
func (androidMusic) Stop(context.Context) error { return act("radio.stop", nil) }
func (androidMusic) Volume(_ context.Context, v float64) error {
	return act("radio.volume", map[string]any{"volume": v})
}

// intents: what the android tool can open, and the arguments each takes (the app builds the Android intent).
var intents = map[string][]string{
	"open_url":    {"url"},
	"web_search":  {"query"},
	"dial":        {"number"},
	"sms":         {"number", "text"},
	"email":       {"to", "subject", "text"},
	"map":         {"query"},
	"navigate":    {"destination"},
	"share":       {"text"},
	"open_app":    {"name"},
	"play_search": {"query"},
	"clock_alarm": {"hour", "minute", "label"},
	"clock_timer": {"minutes", "label"},
	"show_alarms": {},
	"settings":    {"which"},
}

// intentsTool: the android tool, the voice's and the tasks'.
func intentsTool() tasks.Tool {
	var names []any
	for _, k := range []string{"open_url", "web_search", "dial", "sms", "email", "map", "navigate", "share", "open_app",
		"play_search", "clock_alarm", "clock_timer", "show_alarms", "settings"} {
		names = append(names, k)
	}
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	num := func(d string) map[string]any { return map[string]any{"type": "number", "description": d} }
	return tasks.Tool{Name: "android", Domain: "android",
		Description: "Open something on this device for the person: a web page (open_url), a web search, the dialer with a number " +
			"(dial: it does not call), a text message or an email ready to send (sms, email: the person sends it), a place on the map " +
			"or directions (map, navigate), the share sheet with a text (share), an app by its name (open_app), music in another app " +
			"(play_search), the Clock app's alarm or timer when the person asks for the Clock app (clock_alarm, clock_timer; her own " +
			"timers are home_timers), the alarms list (show_alarms), or a settings screen (settings: wifi, bluetooth, sound, display, " +
			"apps, battery). Only when the person asks for it.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"intent":      map[string]any{"type": "string", "enum": names, "description": "what to open"},
			"url":         str("open_url: the page's address (http or https)"),
			"query":       str("web_search, map, play_search: what to look for"),
			"number":      str("dial, sms: the phone number"),
			"text":        str("sms, email, share: the message's text"),
			"to":          str("email: the address"),
			"subject":     str("email: the subject"),
			"destination": str("navigate: where to"),
			"name":        str("open_app: the app's name as the person said it"),
			"hour":        num("clock_alarm: 0-23"),
			"minute":      num("clock_alarm: 0-59"),
			"minutes":     num("clock_timer: how long"),
			"label":       str("clock_alarm, clock_timer: what it is for"),
			"which":       str("settings: wifi, bluetooth, sound, display, apps or battery"),
		}, "required": []any{"intent"}},
		Call: func(_ context.Context, a map[string]any) (string, string) {
			kind, _ := a["intent"].(string)
			keys, ok := intents[kind]
			if !ok {
				return "refused", "intent: one of " + strings.Join(intentNames(), ", ")
			}
			args := map[string]any{"intent": kind}
			for _, k := range keys {
				if v, ok := a[k]; ok {
					args[k] = v
				}
			}
			out, err := fmobile.Act("intent.open", args)
			if err != nil {
				return "error", err.Error()
			}
			if out["status"] == "error" {
				return "error", fmt.Sprint(out["error"])
			}
			opened, _ := out["opened"].(string)
			if opened == "" {
				opened = kind
			}
			return "done", "opened on the device: " + opened + "; the person finishes it there"
		}}
}

func intentNames() []string {
	var out []string
	for k := range intents {
		out = append(out, k)
	}
	return out
}
