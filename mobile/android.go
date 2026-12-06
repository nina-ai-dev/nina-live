package nina

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
// The tool is data (2026-11-29, the user: the Android plugin upgradable without a new app): its table (plugin/
// intents.json: each intent's arguments, the Android action, the address and extras as templates, a fallback, what
// she says she opened) is the marketplace's installed copy, else the one the app carries. The app's code is the
// small set it can do (MainActivity intent.build, allow-listed actions and address schemes; app.open), never a raw
// intent from the table; a table written for a newer action set than this app's (actionsLevel) is not taken.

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

// Volume: the music host's volume (0..1) is counted on its player's scale, which on a host is MPD's software mixer:
// exponential, (e^(4v)-1)/(e^4-1) of full scale (music.Link's note), so each 0.1 of it is about 3.5 dB. The app's
// player (MediaPlayer.setVolume) takes a plain gain, where the same numbers were another loudness and uneven steps
// (0.45, a lively mood: -7 dB here, -20 dB on a host; the maintainer, 2026-12-06: "check how it's counted"). The
// number is put through MPD's law here, so a volume, a mood's level and a step of her Radio card's + and - are the
// same on every device. It is the radio's own gain, under the device's volume keys and apart from her voice.
func (androidMusic) Volume(_ context.Context, v float64) error {
	return act("radio.volume", map[string]any{"volume": playerGain(v)})
}

// playerGain is MPD's volume law: the gain (0..1) of volume v (0..1).
func playerGain(v float64) float64 {
	v = math.Max(0, math.Min(1, v))
	return (math.Exp(4*v) - 1) / (math.Exp(4) - 1)
}

// actionsLevel is this app's action set (MainActivity intent.build and app.open); a table needing more is refused.
const actionsLevel = 1

// table is plugin/intents.json (format nina-android-intents/1).
type table struct {
	Format  string `json:"format"`
	Actions int    `json:"actions"`
	Tool    struct{ Name, Description string }
	Args    map[string]string `json:"args"`
	Numbers []string          `json:"numbers"`
	Intents map[string]intent `json:"intents"`
	from    string            // where it was read
}

// step is one Android action as templates: {arg} or {arg|filter} (web, enc, int, 02, seconds, or:default, pick).
type step struct {
	Action  string            `json:"action"`
	URI     string            `json:"uri"`
	Type    string            `json:"type"`
	Extras  map[string]string `json:"extras"`
	Chooser string            `json:"chooser"`
	App     string            `json:"app"` // open an app by its name (app.open)
}

type intent struct {
	step
	Args     []string          `json:"args"`
	Said     string            `json:"said"`
	Fallback *step             `json:"fallback"`
	Pick     map[string]string `json:"pick"`
}

// loadTable reads the installed copy (the marketplace's store), else the app's own (files/plugins/nina-android).
func loadTable(files string) (*table, error) {
	var tries []string
	if b, err := os.ReadFile(filepath.Join(files, ".local/share/nina/plugins/installed_plugins.json")); err == nil {
		var in map[string]struct{ Path string }
		if json.Unmarshal(b, &in) == nil && in["nina-android"].Path != "" {
			tries = append(tries, filepath.Join(in["nina-android"].Path, "intents.json"))
		}
	}
	tries = append(tries, filepath.Join(files, "plugins", "nina-android", "intents.json"))
	var why []string
	for _, p := range tries {
		t, err := readTable(p)
		if err == nil {
			return t, nil
		}
		why = append(why, err.Error())
	}
	return nil, fmt.Errorf("android: no intent table: %s", strings.Join(why, "; "))
}

func readTable(p string) (*table, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var t table
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if t.Format != "nina-android-intents/1" || len(t.Intents) == 0 {
		return nil, fmt.Errorf("%s: not an intent table (format nina-android-intents/1)", p)
	}
	if t.Actions > actionsLevel {
		return nil, fmt.Errorf("%s: written for the app's action set %d, this app has %d", p, t.Actions, actionsLevel)
	}
	if t.Tool.Name == "" {
		t.Tool.Name = "android"
	}
	t.from = p
	return &t, nil
}

var tmplVar = regexp.MustCompile(`\{([a-z_]+)(?:\|([a-z0-9]+(?::[^}]*)?))?\}`)

// uriEncode is Android's Uri.encode: everything but letters, digits and _-!.~'()* as %XX.
func uriEncode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_-!.~'()*", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// fill is a template with the person's arguments; number tells whether the whole value is a number filter's.
func fill(tmpl string, args map[string]any, pick map[string]string) (out string, number bool, err error) {
	str := func(k string) string {
		switch v := args[k].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		case nil:
			return ""
		default:
			return fmt.Sprint(v)
		}
	}
	num := func(k string) float64 { f, _ := strconv.ParseFloat(str(k), 64); return f }
	whole := tmplVar.FindStringIndex(tmpl)
	number = whole != nil && whole[0] == 0 && whole[1] == len(tmpl)
	out = tmplVar.ReplaceAllStringFunc(tmpl, func(m string) string {
		g := tmplVar.FindStringSubmatch(m)
		k, f := g[1], g[2]
		switch {
		case f == "":
			number = false
			return str(k)
		case f == "enc":
			number = false
			return uriEncode(str(k))
		case f == "web":
			number = false
			u := str(k)
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				u = "https://" + u
			}
			return u
		case f == "int":
			return strconv.Itoa(int(math.Round(num(k))))
		case f == "02":
			number = false
			return fmt.Sprintf("%02d", int(math.Round(num(k))))
		case f == "seconds":
			return strconv.Itoa(int(math.Round(num(k) * 60)))
		case strings.HasPrefix(f, "or:"):
			number = false
			if v := str(k); v != "" {
				return v
			}
			return strings.TrimPrefix(f, "or:")
		case f == "pick":
			number = false
			v, ok := pick[strings.ToLower(str(k))]
			if !ok {
				err = fmt.Errorf("%s: not one of the choices", k)
			}
			return v
		}
		err = fmt.Errorf("a template filter %q this app does not know", f)
		return ""
	})
	return out, number, err
}

// request is a step filled in: what MainActivity's intent.build (or app.open) is asked.
func request(s step, args map[string]any, pick map[string]string) (string, map[string]any, error) {
	if s.App != "" {
		name, _, err := fill(s.App, args, pick)
		return "app.open", map[string]any{"name": name}, err
	}
	r := map[string]any{}
	for k, t := range map[string]string{"action": s.Action, "uri": s.URI, "type": s.Type, "chooser": s.Chooser} {
		if t == "" {
			continue
		}
		v, _, err := fill(t, args, pick)
		if err != nil {
			return "", nil, err
		}
		r[k] = v
	}
	if len(s.Extras) > 0 {
		ex := map[string]any{}
		for k, t := range s.Extras {
			v, number, err := fill(t, args, pick)
			if err != nil {
				return "", nil, err
			}
			if number {
				n, _ := strconv.Atoi(v)
				ex[k] = n
			} else {
				ex[k] = v
			}
		}
		r["extras"] = ex
	}
	return "intent.build", r, nil
}

// intentsTool is the android tool from the table (the installed copy, else the app's).
func intentsTool(files string) tasks.Tool {
	t, err := loadTable(files)
	if err != nil {
		return tasks.Tool{Name: "android", Domain: "android", Description: "Opening things on this device is not available: " + err.Error(),
			Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
			Call:       func(context.Context, map[string]any) (string, string) { return "error", err.Error() }}
	}
	return t.tool(func(kind string, args map[string]any) (map[string]any, error) { return fmobile.Act(kind, args) })
}

func (t *table) tool(do func(string, map[string]any) (map[string]any, error)) tasks.Tool {
	var names []string
	for k := range t.Intents {
		names = append(names, k)
	}
	sort.Strings(names)
	enum := make([]any, len(names))
	for i, n := range names {
		enum[i] = n
	}
	isNum := map[string]bool{}
	for _, n := range t.Numbers {
		isNum[n] = true
	}
	props := map[string]any{"intent": map[string]any{"type": "string", "enum": enum, "description": "what to open"}}
	for k, d := range t.Args {
		typ := "string"
		if isNum[k] {
			typ = "number"
		}
		props[k] = map[string]any{"type": typ, "description": d}
	}
	return tasks.Tool{Name: t.Tool.Name, Domain: "android", Description: t.Tool.Description,
		Parameters: map[string]any{"type": "object", "properties": props, "required": []any{"intent"}},
		Call: func(_ context.Context, a map[string]any) (string, string) {
			kind, _ := a["intent"].(string)
			in, ok := t.Intents[kind]
			if !ok {
				return "refused", "intent: one of " + strings.Join(names, ", ")
			}
			args := map[string]any{}
			for _, k := range in.Args { // only its own arguments
				if v, ok := a[k]; ok {
					args[k] = v
				}
			}
			said, _, _ := fill(in.Said, args, in.Pick)
			if said == "" {
				said = kind
			}
			try := func(s step) error {
				act, req, err := request(s, args, in.Pick)
				if err != nil {
					return err
				}
				if act == "intent.build" {
					req["said"] = said
				}
				out, err := do(act, req)
				if err != nil {
					return err
				}
				if out["status"] == "error" {
					return fmt.Errorf("%v", out["error"])
				}
				return nil
			}
			err := try(in.step)
			if err != nil && in.Fallback != nil {
				err = try(*in.Fallback)
			}
			if err != nil {
				return "error", err.Error()
			}
			return "done", "opened on the device: " + said + "; the person finishes it there"
		}}
}
