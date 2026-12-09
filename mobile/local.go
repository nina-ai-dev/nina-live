package nina

import (
	"os"
	"path/filepath"

	"github.com/nina-ai-dev/nina-live/services/weather"
	"github.com/nina-ai-dev/nina-live/setup"
)

// For nina-local (cmd/nina-local: her persona on a desktop, for testing her setup before the phone): the phone's own
// setup steps and its place, from files (her HOME there) as start reads them.

// Weather is her weather for the place kept in files (Unset when none is): the Backends' Weather. Her setup's place
// step sets it while she runs (the user, 2026-12-09: no restart for a place).
func Weather(files string) *weather.Source {
	w := &weather.Source{OpenMeteo: "https://api.open-meteo.com/v1/forecast", Unset: true}
	if b, err := os.ReadFile(filepath.Join(files, placeFile)); err == nil {
		if lat, lon, ok := latLon(string(b)); ok {
			w.SetPlace(lat, lon)
		}
	}
	return w
}

// Setup is the phone's own steps in her setup (her place for the weather, set on w at once).
func Setup(files string, w *weather.Source) []setup.Integration {
	return []setup.Integration{placeSetup(filepath.Join(files, placeFile), w)}
}
