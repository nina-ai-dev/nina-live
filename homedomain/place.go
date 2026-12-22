package homedomain

import (
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

// The persona's place contract (nina-narratives workspaces/persona/README.md): her standalone composition reads the
// place it is in through two belief ports, place_mode (present, absent, quiet) and place_mood (a mood), and no
// longer through the house's mode and mood_new. The world offers both, filled from the home's own mode and mood,
// so the standalone image starts with no premises (v0.6.0-rc1's image stopped at its start: "timers: belief mode_b
// reads port place_mode, which this world does not offer") and a mode or a mood set in the world reaches her
// timers and her music under the place's names. A premises provider with its own state replaces these two.

// placeScene: the home's mode under each of the place's scenes.
var placeScene = map[string]string{"present": "home", "absent": "away", "quiet": "night"}

// place is when live time began, as Home.Live keeps it for mood_new (it has no reader there).
type place struct{ live float64 }

func (p *place) offer(h *semhome.Home) {
	keys := func(vals ...string) func() [][]string {
		return func() [][]string {
			out := make([][]string, len(vals))
			for i, v := range vals {
				out[i] = []string{v}
			}
			return out
		}
	}
	w := h.W
	h.B.Offer(&sw.Port{Name: "place_mode", One: "M", Src: func([]string) sw.Source { return w.Var("home", "mode").Src },
		Keys: keys("present", "absent", "quiet"),
		P: func(a []string) (float64, bool) {
			v := w.Var("home", "mode")
			return v.P(placeScene[a[0]]), v.Src.Kind != "prior"
		}})
	// place_mood: as mood_new, the mood only when it was set since live time began (a mood replayed from her log
	// at a start is no new mood, so her radio does not start with her)
	h.B.Offer(&sw.Port{Name: "place_mood", One: "M", Src: func([]string) sw.Source { return w.Var("home", "mood").Src },
		Keys: keys(semhome.Moods...),
		P: func(a []string) (float64, bool) {
			v := w.Var("home", "mood")
			if p.live == 0 || v.At < p.live {
				return 0, v.Src.Kind != "prior"
			}
			return v.P(a[0]), v.Src.Kind != "prior"
		}})
}
