package core

import (
	"slices"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// Somebody comes in after nobody was there (the radar; later a device seen again): an occasion for a word of hers.
// Whether is her rules' (the ontology: an arrival is told as a plain thing, which waits while quiet is asked, and a
// greeting that waited is not worth saying). The words are hers: she is given the occasion, not a sentence. She does
// not know who came in: what she was told of whoever was here ended when they left (told.go).
//
// Off unless Cfg.GreetAfter is set (the premises': her role in an office is its communication; at home a person
// passing the screen is no occasion).

// greet: somebody arrived; the place was empty since EMPTY (the world's time; 0: never seen empty).
func (k *Core) greet(empty float64) {
	g := k.gate
	if g == nil || k.Cfg.GreetAfter <= 0 || empty == 0 || k.Cfg.Now()-empty < k.Cfg.GreetAfter.Seconds() {
		return
	}
	out, err := g.L.Tell(ontolink.Frame{}, "arose(arrival,here)")
	if err != nil {
		k.Log.Diagnostic(k.Cfg.Now(), "core", "greet", err.Error())
		return
	}
	said := slices.Contains(out, "say_now(arrival)")
	k.Log.Append(k.Cfg.Now(), "presence", "greeting", "", "", map[string]any{"said": said, "empty_for": k.Cfg.Now() - empty}, 1)
	if !said {
		return
	}
	k.View.Say("presence", "important", "Somebody has just come in after the place was empty for a while. Greet them in a few words of your own, "+
		"fitting the time of day; you do not know who it is, so use no name unless they say it. Ask nothing of them.")
}
