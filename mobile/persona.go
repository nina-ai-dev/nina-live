package nina

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	fmobile "github.com/nina-ai-dev/fsttm-live/pkg/mobile"
	_ "github.com/nina-ai-dev/nina-google-plugin/binding" // her Google Services plugin (registers google-services): the setup's Google steps, her Google backends
	_ "github.com/nina-ai-dev/nina-ha-plugin/binding"     // her Home Assistant plugin (registers home-assistant): the home, once installed with its address and token
	"github.com/nina-ai-dev/nina-live/app"
	"github.com/nina-ai-dev/nina-live/setup"
	"github.com/nina-ai-dev/nina-live/tasks"
)

func init() {
	fmobile.SetPersona(start)
	// her own pages only (PROTOTYPE s-5621d2ba; the maintainer, 2026-12-05): with no keys she starts in her setup mode,
	// and her guided setup (Google's sign-in, her Gemini keys made in the person's own projects, her place for the
	// weather: placeSetup) is what the app shows; no plain start page before it
	fmobile.SetSetupPanel("http://127.0.0.1:8770/nina/setup.html")
	// her own screen: her face and the conversation (acasa's ha-ui www/nina, put in the app's files as
	// nina-ui and served by her panel at /nina/), remote: her card alone, no Home Assistant beside it
	fmobile.SetPanel("http://127.0.0.1:8770/nina/shell.html?remote&fps=20,8&lite&scale=0.7")
}

// start is Nina in the app (2026-11-28): the same persona as at home (nina-live app: her rules, her voice,
// her tasks, her settings and guided setup, her screen's stage), from the app's files: nina/nina.yaml (the
// tablet's config: no Home Assistant), nina/dialogue.yaml, nina/nina.md, nina/voice.md, catalog/ (her rules'
// image, built with the APK). The tablet's own radio, alarms and timers are the deployment's tools.
func start(ctx context.Context, files string) (*dialogue.Dialogue, error) {
	os.Setenv("HOME", files) // the config's ~/ (Android's own HOME is not the app's)
	limitMemory()            // her Go memory, within the device's (memory.go)
	raw, err := os.ReadFile(filepath.Join(files, "nina", "nina.yaml"))
	if err != nil {
		return nil, fmt.Errorf("her config: %w", err)
	}
	if w, ok := place(filepath.Join(files, placeFile)); ok { // her place, from the app's own files: never in a committed config
		raw = append(raw, []byte("\nservices:\n  weather: "+w+"\n")...)
	}
	var c app.Config
	if err := app.LoadConfig(raw, &c); err != nil {
		return nil, fmt.Errorf("her config: %w", err)
	}
	b := app.Backends{Device: app.NoDevice{}, // no home devices until the home-assistant plugin is installed: an empty house (nina/home.map.json)
		Music:   androidMusic{},                   // the Android plugin: the app's media player is the music domain's backend
		Tools:   []tasks.Tool{intentsTool(files)}, // and its intents tool (opens things on the device)
		Restart: func() { fmobile.Act("app.restart", nil) },
		Has:     []string{"android", "android-actions/1"}, // for the plugins' needs: her app on a phone or tablet (its action set 1)
		Setup:   Setup(files)}                             // the app's own steps in her setup: her place for the weather
	// the home: the home-assistant plugin's when it is installed (its Settings: the address, e.g. http://192.168.1.140:8123,
	// and a token), discovered from its registries; else the empty house. Her own player stays hers
	if b, err = app.WithHome(ctx, c, b); err != nil {
		return nil, fmt.Errorf("the home: %w", err)
	}
	a, err := app.New(ctx, c, b)
	if err != nil {
		return nil, err
	}
	fmobile.SetupMode(a.SetupOnly) // no Gemini key yet: the app shows her setup's guide, not her face
	if err := a.Start(ctx); err != nil {
		return nil, err
	}
	fmobile.OnStopped(func(kind, what, why string) { // the app's radio stopped without her: her music rules are told
		if kind == "radio" {
			a.RadioStopped(what, why == "person")
		}
	})
	return a.D, nil
}

// placeFile is her place for the weather in the app's private files, typed in her setup (placeSetup).
const placeFile = ".config/nina/place"

// place reads "lat, lon" (or "lat lon") from the file: the services.weather value, or false when it is missing or
// not two numbers in range.
func place(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return parsePlace(string(b))
}

// parsePlace: "lat, lon" (or "lat lon") as the services.weather value, or false.
func parsePlace(v string) (string, bool) {
	f := strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == ';' })
	if len(f) != 2 {
		return "", false
	}
	lat, err1 := strconv.ParseFloat(f[0], 64)
	lon, err2 := strconv.ParseFloat(f[1], 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return "", false
	}
	return fmt.Sprintf("{lat: %.4f, lon: %.4f}", lat, lon), true
}

// placeSetup is her place for the weather as a step of her own setup (it was the app's plain start page's, now gone):
// optional, typed as "lat, lon", checked, written to the same file (0600), read at her next start (she restarts with
// it). Its status: the place kept, or not set (optional: her weather has no place then).
func placeSetup(path string) setup.Integration {
	check := func(_ context.Context, _ *setup.Setup, v string) setup.Result {
		if v == "" { // what is there now
			if w, ok := place(path); ok {
				return setup.Result{OK: true, Detail: "her place for the weather is " + w}
			}
			return setup.Result{Detail: "no place set", Hint: "Type its latitude and longitude, e.g. 48.85, 2.35, then press Check and keep."}
		}
		w, ok := parsePlace(v)
		if !ok {
			return setup.Result{Detail: "not a place: two numbers, latitude (-90 to 90) and longitude (-180 to 180)",
				Hint: "Type it as latitude, longitude, e.g. 48.85, 2.35."}
		}
		return setup.Result{OK: true, Detail: "her place for the weather is " + w}
	}
	return setup.Integration{ID: "place", Title: "Her place for the weather", Optional: true,
		Why: "where her weather is for: a latitude and longitude, kept on this device",
		Steps: []setup.Step{{ID: "place", Title: "Her place", Input: "text", Placeholder: "48.85, 2.35",
			Text:  "Type the latitude and longitude of where you are (e.g. 48.85, 2.35), then Check and keep, then Next.",
			Say:   "Type the latitude and longitude of where you are, for my weather, then press Check and keep, and Next.",
			Check: check,
			Save: func(_ *setup.Setup, v string) error {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					return err
				}
				return os.WriteFile(path, []byte(strings.TrimSpace(v)+"\n"), 0o600)
			}}},
		Status: func(ctx context.Context, s *setup.Setup) setup.Result { return check(ctx, s, "") }}
}
