package core

import (
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/homedomain"
	"github.com/nina-ai-dev/nina-live/world"
)

// The tests' home (nina-split 2c): her world's domain is the product's, nina-live's homedomain; a test writes a
// home's event as the home's providers do (hev) and reads the home itself (homeOf).

// hev is a home's event as her world takes it (an ha_state as written: the domain reads it as its reading).
func hev(e semhome.Event) sw.Event {
	n, err := e.Neutral()
	if err != nil {
		panic(err)
	}
	return n
}

func hevs(es []semhome.Event) []sw.Event {
	out := make([]sw.Event, len(es))
	for i, e := range es {
		out[i] = hev(e)
	}
	return out
}

// homeOf is her world's home.
func homeOf(w *world.World) *semhome.Home { return w.Dom.(*homedomain.Domain).Home }

// withHome gives a test's config her home (as the app gives it).
func withHome(c Config) Config {
	c.Domain, c.DomainParams = homedomain.Make, homedomain.Params()
	return c
}
