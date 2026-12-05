package nina

import (
	"path/filepath"

	"github.com/nina-ai-dev/nina-live/setup"
)

// For nina-local (cmd/nina-local: her persona on a desktop, for testing her setup before the phone): the phone's own
// setup steps and its place, from files (her HOME there) as start reads them.

// Place is the services.weather lines her start appends for her place, "" when none is kept.
func Place(files string) string {
	if w, ok := place(filepath.Join(files, placeFile)); ok {
		return "\nservices:\n  weather: " + w + "\n"
	}
	return ""
}

// Setup is the phone's own steps in her setup (her place for the weather).
func Setup(files string) []setup.Integration {
	return []setup.Integration{placeSetup(filepath.Join(files, placeFile))}
}
