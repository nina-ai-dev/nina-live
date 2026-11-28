package nina

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	fmobile "github.com/nina-ai-dev/fsttm-live/pkg/mobile"
	_ "github.com/nina-ai-dev/nina-google-plugin/binding" // her Google Services plugin (registers google-services): the setup's Google steps, her Google backends
	"github.com/nina-ai-dev/nina-live/app"
	"github.com/nina-ai-dev/nina-live/tasks"
)

func init() {
	fmobile.SetPersona(start)
	// her keys, typed on the app's start page when missing (kept in its private files); the rest of her keys
	// and her Google account: her guided setup (her settings page, the setup card)
	fmobile.SetKeys(fmobile.Key{Name: "gemini", Label: "Gemini API key (Google AI Studio)", Path: ".config/fsttm/gemini.key"},
		fmobile.Key{Name: "openrouter", Label: "OpenRouter API key (the tasks' last fallback)", Path: ".config/nina/openrouter.env", Optional: true})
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
	raw, err := os.ReadFile(filepath.Join(files, "nina", "nina.yaml"))
	if err != nil {
		return nil, fmt.Errorf("her config: %w", err)
	}
	if err := relocateImages(filepath.Join(files, "catalog", "domains")); err != nil {
		return nil, fmt.Errorf("her rules' image: %w", err)
	}
	var c app.Config
	if err := app.LoadConfig(raw, &c); err != nil {
		return nil, fmt.Errorf("her config: %w", err)
	}
	a, err := app.New(ctx, c, app.Backends{Device: app.NoDevice{}, // no home devices: an empty house (nina/home.map.json)
		Music:   androidMusic{},                              // the Android plugin: the app's media player is the music domain's backend
		Tools:   []tasks.Tool{intentsTool()},                 // and its intents tool (opens things on the device)
		Restart: func() { fmobile.Act("app.restart", nil) }}) // her app reopens itself after the setup wrote keys
	if err != nil {
		return nil, err
	}
	if err := a.Start(ctx); err != nil {
		return nil, err
	}
	return a.D, nil
}

// relocateImages points each built image's members at the packages as the app has them (catalog/domains/<name>).
// The image's lock records each member's folder as the path it was built from (the build machine's checkout);
// the runtime reads a member's card (intent.yaml: its verbs) from there, and finding none it takes no intents
// (2026-11-29, the tablet: "this domain takes no intents" for music and timers). The rest of the lock is kept.
func relocateImages(domains string) error {
	locks, _ := filepath.Glob(filepath.Join(domains, "build", "*.image.v-*", "image.lock"))
	for _, lock := range locks {
		b, err := os.ReadFile(lock)
		if err != nil {
			return err
		}
		var l map[string]any
		if err := json.Unmarshal(b, &l); err != nil {
			return fmt.Errorf("%s: %w", lock, err)
		}
		members, _ := l["members"].(map[string]any)
		changed := false
		for name, m := range members {
			mm, _ := m.(map[string]any)
			dir, _ := mm["dir"].(map[string]any)
			if dir == nil {
				continue
			}
			want := filepath.Join(domains, name)
			if have, _ := dir["path"].(string); have == want {
				continue
			}
			if _, err := os.Stat(filepath.Join(want, "domain.yaml")); err != nil {
				continue // not a package the app carries: left as built
			}
			dir["path"] = want
			changed = true
		}
		if !changed {
			continue
		}
		out, err := json.MarshalIndent(l, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(lock, out, 0o644); err != nil {
			return err
		}
	}
	return nil
}
