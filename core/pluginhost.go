package core

import (
	"github.com/metis-lang-dev/metis-agent/go/pkg/metishome"

	"github.com/nina-ai-dev/nina-live/taste"
)

// PluginHost is a plugin's rules' host: a package of its domains with a Go side (Home Assistant's glow: the bedroom
// light through Alexa, nina-ha-plugin glow/), registered when the composition has the package (Config.Hosts). The
// persona knows only these faces (2026-12-03: Home Assistant's code out of the persona).
type PluginHost struct {
	Package  string
	Host     metishome.Host
	Outcomes []string // the package's outcome atoms
}

// Tasted is a plugin's host that reads and teaches the semantic world's taste (the person's: given at her start).
type Tasted interface{ SetTaste(taste.Client) }

// Moody is a plugin's host that follows the home's moods: the character's tags for its items' kind (MoodKind:
// "colour"), Nina's own mood to show (HerMood: between the morning's and the night's routines only), and the mood it
// holds the home in now (MoodNow: sleep, wake: her temperament's activity).
type Moody interface {
	MoodKind() string
	SetMoods(tags map[string][]string)
	HerMood(m string)
	MoodNow() string
}
