// Package homedomain is her home as the world's domain (nina-split step 2c, 2026-12-22): metis-worlds' home, as
// nina-live has it. The common set (world, core) names no domain and reads this one through semworld's events and
// the world's faces (world.Domain, world.Self, world.Places); here they are the home's. What only a home has is
// kept here too: a room's further thermometers read as its own (more.go), the place's ports from the home's mode and
// mood (place.go), a provider's discovered home told to the world (Discover).
package homedomain

import (
	"context"
	"fmt"
	"log"
	"os"
	"sort"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/homeworld"
	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-core/world"
)

// Domain is her home's world: the composition host's (metishome.FamilyWorld: Take, Hash, World, Board, the families)
// and the world's (world.Domain, world.Self, world.Places).
type Domain struct {
	*semhome.Home
	more  map[string]string // a room's further thermometers' entities → its thermometer's (more.go)
	place *place
}

var (
	_ world.Domain = (*Domain)(nil)
	_ world.Self   = (*Domain)(nil)
	_ world.Places = (*Domain)(nil)

	_ metishome.FamilyWorld = (*Domain)(nil)
)

// New is the home of the map at MAP with P (the zero value: semhome.DefaultParams), the place's ports offered.
func New(mapPath string, p semhome.Params) (*Domain, error) {
	if p == (semhome.Params{}) {
		p = semhome.DefaultParams
	}
	mb, err := os.ReadFile(mapPath)
	if err != nil {
		return nil, err
	}
	m, err := semhome.LoadMap(mapPath)
	if err != nil {
		return nil, err
	}
	d := &Domain{Home: semhome.New(m, p), more: moreThermometers(mb), place: &place{}}
	d.place.offer(d.Home)
	return d, nil
}

// Make is her home of the map at MAP with the home's own parameters (core.Config.Domain).
func Make(mapPath string) (world.Domain, error) { return New(mapPath, semhome.Params{}) }

// Of is world.Config.New of the home of the map at MAP.
func Of(mapPath string) func() (world.Domain, error) {
	return func() (world.Domain, error) { return Make(mapPath) }
}

// Params are the home's own parameters as her world's genesis keeps them (core.Config.DomainParams): the genesis
// hash of a log written before the domain was the product's (nina-split 2c) is the same.
func Params() any { return semhome.DefaultParams }

func (d *Domain) World() *sw.World { return d.Home.W }
func (d *Domain) Board() *sw.Board { return d.Home.B }

// Families are the home's families, as the composition host's home host reads them.
func (d *Domain) Families() metishome.Families { return homeworld.Of(d.Home).Families() }

// Take is the home's Take, a further thermometer's reading read as its room's thermometer's.
func (d *Domain) Take(n sw.Event) (sw.Out, error) {
	ev, err := semhome.Lift(n)
	if err != nil {
		return sw.Out{}, err
	}
	out, err := d.Home.Apply(asRoom(d.more, ev))
	return out.Neutral(), err
}

// Live: live time begins (the place's mood since then is new; the home's mood_new likewise).
func (d *Domain) Live(now float64) {
	d.place.live = now
	d.Home.Live(now)
}

// NarrationIs: her own entry's narration setting is LEVEL, surely.
func (d *Domain) NarrationIs(level string) bool {
	d.Home.W.Lock()
	defer d.Home.W.Unlock()
	v := d.Home.W.Var(semhome.Self, semhome.Narration)
	return v != nil && v.P(level) == 1
}

// Places are the map's rooms.
func (d *Domain) Places() []world.Place {
	var out []world.Place
	if d.Home.M == nil {
		return nil
	}
	for id, r := range d.Home.M.Rooms {
		out = append(out, world.Place{ID: id, Name: r.Name, Words: r.Words})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Fixtures are the map's fixtures of a family: its lights ("light"), its units ("unit").
func (d *Domain) Fixtures(family string) []world.Fixture { return d.fixtures()[family] }

func (d *Domain) fixtures() map[string][]world.Fixture {
	out := map[string][]world.Fixture{}
	if d.Home.M == nil {
		return out
	}
	for slot, l := range d.Home.M.Lights {
		out["light"] = append(out["light"], world.Fixture{Slot: slot, Place: l.Room, Words: l.Words})
	}
	for slot, u := range d.Home.M.Units {
		out["unit"] = append(out["unit"], world.Fixture{Slot: slot, Place: u.Room, Words: u.Words})
	}
	for _, fs := range out {
		sort.Slice(fs, func(i, j int) bool { return fs[i].Slot < fs[j].Slot })
	}
	return out
}

// Lit: the light at SLOT is lit, as the world reads it, and whether it is known.
func (d *Domain) Lit(slot string) (lit, known bool) {
	l, ok := d.Home.State().Lights[slot]
	return l.Lit, ok && l.OK
}

// Discovered is a provider's home as the world's event.
func Discovered(home *semhome.Discovered, at float64) (sw.Event, error) {
	return semhome.Event{At: at, Kind: "discovered", Home: home}.Neutral()
}

// Discover tells the world each of the providers' homes (through APPLY: her log first) and says what changed.
func Discover(homes []*semhome.Discovered, at float64, apply func(sw.Event) (sw.Out, error)) (d world.Discovery, errs []error) {
	for _, h := range homes {
		ev, err := Discovered(h, at)
		if err == nil {
			var out sw.Out
			if out, err = apply(ev); err == nil {
				d.N++
				if o, ok := out.Ext.(*semhome.Out); ok && o.Found != nil {
					f := o.Found
					d.Added, d.Removed, d.Renamed = append(d.Added, f.Added...), append(d.Removed, f.Removed...), append(d.Renamed, f.Renamed...)
					d.Findings = append(d.Findings, f.Findings...)
				}
				continue
			}
		}
		errs = append(errs, fmt.Errorf("home: %s's discovery: %w", h.Source, err))
	}
	return
}

// Discovering is core.Config.Discovered of the providers' homes (DISCOVERED; nil: none), each told now, a refused
// one logged.
func Discovering(discovered func(ctx context.Context, fresh bool) []*semhome.Discovered) func(context.Context, bool, func(sw.Event) (sw.Out, error)) world.Discovery {
	if discovered == nil {
		return nil
	}
	return func(ctx context.Context, fresh bool, apply func(sw.Event) (sw.Out, error)) world.Discovery {
		d, errs := Discover(discovered(ctx, fresh), float64(time.Now().UnixNano())/1e9, apply)
		for _, err := range errs {
			log.Print(err)
		}
		return d
	}
}

// HomeApply is her world's writer as a home's provider writes to it (plugin.HomeWiring.Watch: a home's events and
// answers): its events go to her log as the provider wrote them (an ha_state stays one: a binary from before reads
// the log after a rollback; the reading comes with the providers that tell the world themselves), the answer is the
// home's.
func HomeApply(apply func(sw.Event) (sw.Out, error)) func(semhome.Event) (semhome.Out, error) {
	return func(ev semhome.Event) (semhome.Out, error) {
		n, err := ev.Neutral()
		if err != nil {
			return semhome.Out{}, err
		}
		out, err := apply(n)
		if o, ok := out.Ext.(*semhome.Out); ok {
			return *o, err
		}
		return semhome.Out{}, err
	}
}
