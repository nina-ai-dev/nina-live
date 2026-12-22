package world

import (
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

// The world's tests are about a home (semantic-world's test day): the home as the world's domain, with nothing of
// nina-live's own (its place ports, its further thermometers: homedomain, which these tests cannot import).
type testHome struct{ *semhome.Home }

func (h testHome) World() *sw.World { return h.W }
func (h testHome) Board() *sw.Board { return h.B }

func homeAt(path string) func() (Domain, error) {
	return func() (Domain, error) {
		m, err := semhome.LoadMap(path)
		if err != nil {
			return nil, err
		}
		return testHome{semhome.New(m, semhome.DefaultParams)}, nil
	}
}

// homeOf is the world's home.
func homeOf(w *World) *semhome.Home { return w.Dom.(testHome).Home }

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
