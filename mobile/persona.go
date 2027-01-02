package nina

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	fmobile "github.com/nina-ai-dev/fsttm-live/pkg/mobile"
	"github.com/nina-ai-dev/nina-core/tasks"
	"github.com/nina-ai-dev/nina-live/app"
	"github.com/nina-ai-dev/nina-live/services/weather"
	"github.com/nina-ai-dev/nina-live/setup"
)

func init() {
	fmobile.SetPersona(start)
	// her own pages only (PROTOTYPE s-5621d2ba; the maintainer, 2026-12-05): with no keys she starts in her setup mode,
	// and her guided setup (Google's sign-in, her Gemini keys made in the person's own projects, her place for the
	// weather: placeSetup) is what the app shows; no plain start page before it
	fmobile.SetSetupPanel(setupPanel)
	// her own screen: her face and the conversation (nina-kiosk's ha-ui/www/nina, put in the app's files as
	// nina-ui and served by her panel at /nina/), remote: her card alone, no Home Assistant beside it
	fmobile.SetPanel(facePanel)
}

const (
	setupPanel = "http://127.0.0.1:8770/nina/setup.html"
	facePanel  = "http://127.0.0.1:8770/nina/shell.html?remote&fps=20,8&lite&scale=0.7"
)

// start is Nina in the app (2026-11-28): the same persona as at home (nina-live app: her rules, her voice,
// her tasks, her settings and guided setup, her screen's stage), from the app's files: nina/nina.yaml (the
// tablet's config: no Home Assistant), nina/dialogue.yaml, nina/nina.md, nina/voice.md, catalog/ (her rules'
// image, built with the APK). The tablet's own radio, alarms and timers are the deployment's tools.
func start(ctx context.Context, files string) (*dialogue.Dialogue, error) {
	os.Setenv("HOME", files) // the config's ~/ (Android's own HOME is not the app's)
	// temporary files in the app's own folder: Android's default, /data/local/tmp, is not the app's to write (a plugin's
	// own rules were not loaded: the kitchen's, 2026-12-12)
	tmp := filepath.Join(files, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, fmt.Errorf("her temporary files: %w", err)
	}
	os.Setenv("TMPDIR", tmp)
	// her panel's token (panel_token.go): made before her panel starts, in her pages' addresses for their cookie
	token, err := ensurePanelToken(files)
	if err != nil {
		return nil, fmt.Errorf("her panel's token: %w", err)
	}
	setPanelToken(token)
	fmobile.SetSetupPanel(setupPanel + "?token=" + token)
	fmobile.SetPanel(facePanel + "&token=" + token)
	limitMemory() // her Go memory, within the device's (memory.go)
	raw, err := os.ReadFile(filepath.Join(files, "nina", "nina.yaml"))
	if err != nil {
		return nil, fmt.Errorf("her config: %w", err)
	}
	var c app.Config
	if err := app.LoadConfig(raw, &c); err != nil {
		return nil, fmt.Errorf("her config: %w", err)
	}
	if small(memTotal("/proc/meminfo")) && !c.Plan.Off { // a small device: no planner (memory.go smallBelow)
		c.Plan.Off = true
		log.Printf("a small device: her planner is not opened here")
	}
	android, androidDir := intentsTool(files) // its intents tool (opens things on the device), tied by its ontology.yaml
	b := app.Backends{Device: app.NoDevice{}, // no home devices until the home-assistant plugin is installed: an empty house (nina/home.map.json)
		Music:    androidMusic{}, // the Android plugin: the app's media player is the music domain's backend
		Tools:    []tasks.Tool{android},
		Builtins: map[string]string{"nina-android": androidDir},
		Restart:  func() { fmobile.Act("app.restart", nil) },
		Has:      []string{"android", "android-actions/1"}, // for the plugins' needs: her app on a phone or tablet (its action set 1)
		Target:   "android",                                // the plugins' targets: a plugin for a computer only is not offered here
		Weather:  Weather(files)}                           // her place, from the app's own files: never in a committed config
	b.Setup = Setup(files, b.Weather) // the app's own steps in her setup: her place for the weather (set at once)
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
	lat, lon, ok := latLon(v)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("{lat: %.4f, lon: %.4f}", lat, lon), true
}

// latLon: "lat, lon" (or "lat lon") as two numbers in range, or false.
func latLon(v string) (lat, lon float64, ok bool) {
	f := strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == ';' })
	if len(f) != 2 {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(f[0], 64)
	lon, err2 := strconv.ParseFloat(f[1], 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}

// geocoder: Open-Meteo's geocoding (CC BY 4.0, no key; her forecast's Open-Meteo already), for a place typed by its
// name (tests: a fake).
var geocoder = "https://geocoding-api.open-meteo.com/v1/search"

// findPlace: a place by its name ("Bucharest", "Paris, France"): its "lat, lon" and how it is called, or why not.
// The name goes to the geocoder only when the person typed it in her setup.
func findPlace(ctx context.Context, name string) (coords, label string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	city, hint, _ := strings.Cut(name, ",") // "Paris, France": the geocoder takes the name alone; the rest picks among its answers
	city, hint = strings.TrimSpace(city), strings.ToLower(strings.TrimSpace(hint))
	q := url.Values{"name": {city}, "count": {"10"}, "format": {"json"}, "language": {"en"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, geocoder+"?"+q.Encode(), nil)
	if err != nil {
		return "", "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("the place search is not reachable: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("the place search answered %s", resp.Status)
	}
	var r struct {
		Results []struct {
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", "", fmt.Errorf("the place search's answer: %v", err)
	}
	for _, p := range r.Results {
		if hint != "" && !strings.Contains(strings.ToLower(p.Country+" "+p.Admin1), hint) {
			continue
		}
		label = p.Name
		for _, part := range []string{p.Admin1, p.Country} {
			if part != "" && part != p.Name {
				label += ", " + part
			}
		}
		return fmt.Sprintf("%.4f, %.4f", p.Latitude, p.Longitude), label, nil
	}
	return "", "", fmt.Errorf("no place called %q found", name)
}

// resolvePlace: what was typed as "lat, lon": two numbers as they are, else a place's name, found (findPlace).
func resolvePlace(ctx context.Context, v string) (coords, label string, err error) {
	v = strings.TrimSpace(v)
	if _, ok := parsePlace(v); ok {
		return v, "", nil
	}
	return findPlace(ctx, v)
}

// placeSetup is her place for the weather as a step of her own setup (it was the app's plain start page's, now gone):
// optional, typed as a town's name or as "lat, lon" (the user, 2026-12-05: a name rather than coordinates), checked,
// written as "lat, lon" to the same file (0600) and set on her weather w at once: no restart (the user, 2026-12-09:
// "It insists to restart, which is redundant"). Its status: the place kept, or not set (optional: her weather has no
// place then).
func placeSetup(path string, w *weather.Source) setup.Integration {
	check := func(ctx context.Context, _ *setup.Setup, v string) setup.Result {
		if v == "" { // what is there now
			if w, ok := place(path); ok {
				return setup.Result{OK: true, Detail: "her place for the weather is " + w}
			}
			return setup.Result{Detail: "no place set", Hint: "Type your town (e.g. Paris, France) or its latitude and longitude, then press Check and keep."}
		}
		coords, label, err := resolvePlace(ctx, v)
		if err != nil {
			return setup.Result{Detail: err.Error(), Hint: "Type a town's name (add its country if there are several), or its latitude and longitude, e.g. 48.85, 2.35."}
		}
		w, _ := parsePlace(coords)
		if label != "" {
			w = label + " " + w
		}
		return setup.Result{OK: true, Detail: "her place for the weather is " + w}
	}
	return setup.Integration{ID: "place", Title: "Her place for the weather", Optional: true,
		Why: "where her weather is for: your town, kept on this device as its latitude and longitude",
		Steps: []setup.Step{{ID: "place", Title: "Her place", Input: "text", Placeholder: "Paris, France  or  48.85, 2.35",
			Text:  "Type your town (or its latitude and longitude), then Check and keep, then Next.",
			Say:   "Type the town you live in, for my weather, then press Check and keep, and Next.",
			Check: check,
			Save: func(_ *setup.Setup, v string) error {
				coords, _, err := resolvePlace(context.Background(), v)
				if err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					return err
				}
				if err := os.WriteFile(path, []byte(coords+"\n"), 0o600); err != nil {
					return err
				}
				if lat, lon, ok := latLon(coords); ok && w != nil {
					w.SetPlace(lat, lon) // her weather from now, for this place
				}
				return nil
			}}},
		Status: func(ctx context.Context, s *setup.Setup) setup.Result { return check(ctx, s, "") }}
}
