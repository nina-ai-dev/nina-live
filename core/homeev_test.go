package core

import (
	"context"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/world"
)

// The tests' home (nina-split 2c and step 3): her world's domain is the product's, and these tests are the common
// set's, so they bring their own: metis-worlds' home as a world.Domain with the faces core reads (world.Self,
// world.Places) and the place's two ports her persona's members read (place_mode, place_mood). No product's home
// (nina-live's homedomain: its further thermometers) is in it. A test writes a home's event as a home's providers do
// (hev) and reads the home itself (homeOf).
type testHome struct {
	*semhome.Home
	live float64 // when live time began (place_mood: a mood set since)
}

var (
	_ world.Domain = (*testHome)(nil)
	_ world.Self   = (*testHome)(nil)
	_ world.Places = (*testHome)(nil)
)

func newTestHome(mapPath string) (world.Domain, error) {
	m, err := semhome.LoadMap(mapPath)
	if err != nil {
		return nil, err
	}
	h := &testHome{Home: semhome.New(m, semhome.DefaultParams)}
	h.offerPlace()
	return h, nil
}

func (h *testHome) World() *sw.World { return h.W }
func (h *testHome) Board() *sw.Board { return h.B }

func (h *testHome) Live(now float64) { h.live = now; h.Home.Live(now) }

func (h *testHome) NarrationIs(level string) bool {
	h.W.Lock()
	defer h.W.Unlock()
	v := h.W.Var(semhome.Self, semhome.Narration)
	return v != nil && v.P(level) == 1
}

func (h *testHome) Places() []world.Place {
	var out []world.Place
	if h.M != nil {
		for id, r := range h.M.Rooms {
			out = append(out, world.Place{ID: id, Name: r.Name, Words: r.Words})
		}
	}
	return out
}

func (h *testHome) Fixtures(family string) []world.Fixture {
	var out []world.Fixture
	if h.M == nil {
		return nil
	}
	switch family {
	case "light":
		for slot, l := range h.M.Lights {
			out = append(out, world.Fixture{Slot: slot, Place: l.Room, Words: l.Words})
		}
	case "unit":
		for slot, u := range h.M.Units {
			out = append(out, world.Fixture{Slot: slot, Place: u.Room, Words: u.Words})
		}
	}
	return out
}

func (h *testHome) Lit(slot string) (lit, known bool) {
	l, ok := h.State().Lights[slot]
	return l.Lit, ok && l.OK
}

// offerPlace: the place's ports from the home's mode and mood (her persona's standalone members read them).
func (h *testHome) offerPlace() {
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
	scene := map[string]string{"present": "home", "absent": "away", "quiet": "night"}
	h.B.Offer(&sw.Port{Name: "place_mode", One: "M", Src: func([]string) sw.Source { return w.Var("home", "mode").Src },
		Keys: keys("present", "absent", "quiet"),
		P: func(a []string) (float64, bool) {
			v := w.Var("home", "mode")
			return v.P(scene[a[0]]), v.Src.Kind != "prior"
		}})
	h.B.Offer(&sw.Port{Name: "place_mood", One: "M", Src: func([]string) sw.Source { return w.Var("home", "mood").Src },
		Keys: keys(semhome.Moods...),
		P: func(a []string) (float64, bool) {
			v := w.Var("home", "mood")
			if h.live == 0 || v.At < h.live {
				return 0, v.Src.Kind != "prior"
			}
			return v.P(a[0]), v.Src.Kind != "prior"
		}})
}

// testHomeAt is world.Config.New of the test home at MAP.
func testHomeAt(mapPath string) func() (world.Domain, error) {
	return func() (world.Domain, error) { return newTestHome(mapPath) }
}

// testParams are the home's parameters as her world's genesis keeps them.
func testParams() any { return semhome.DefaultParams }

// discovering is Config.Discovered of the providers' homes (as a product tells them: each now, through apply).
func discovering(discovered func(context.Context, bool) []*semhome.Discovered) func(context.Context, bool, func(sw.Event) (sw.Out, error)) world.Discovery {
	return func(ctx context.Context, fresh bool, apply func(sw.Event) (sw.Out, error)) world.Discovery {
		var d world.Discovery
		for _, home := range discovered(ctx, fresh) {
			out, err := apply(hev(semhome.Event{At: float64(time.Now().UnixNano()) / 1e9, Kind: "discovered", Home: home}))
			if err != nil {
				continue
			}
			d.N++
			if o, ok := out.Ext.(*semhome.Out); ok && o.Found != nil {
				d.Added, d.Removed, d.Renamed = append(d.Added, o.Found.Added...), append(d.Removed, o.Found.Removed...), append(d.Renamed, o.Found.Renamed...)
				d.Findings = append(d.Findings, o.Found.Findings...)
			}
		}
		return d
	}
}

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
func homeOf(w *world.World) *semhome.Home { return w.Dom.(*testHome).Home }

// withHome gives a test's config the test home.
func withHome(c Config) Config {
	c.Domain, c.DomainParams = newTestHome, testParams()
	return c
}
