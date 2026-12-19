package app

import (
	"context"
	"sync"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// Her world's clock is its settles: a due timer rings, a routine's moment comes and what fades with time fades only
// at a settle (core: the settle's out.Due). Settles came only from a home provider's process (remotehome: its own,
// or its second when it watches nothing), so a Nina with none (Nina Pocket with personality's image alone, 2026-12-19:
// emulator-5562) never settled: a one-minute timer set at 22:19:43 had not rung at 22:21:55, and none ever had. Her
// own second keeps the clock going whenever no provider settles it; with one that does, it adds nothing.

// applyFn is her world's one writer (world.World.Apply).
type applyFn func(semhome.Event) (semhome.Out, error)

// ownSecond: the time of the last settle, from anyone; her own settle when none came for two of its periods.
type ownSecond struct {
	mu    sync.Mutex
	last  time.Time
	now   func() float64 // her clock (a harness's simulated one too): the settle's At
	every time.Duration
}

func newOwnSecond(now func() float64) *ownSecond { return &ownSecond{now: now, every: time.Second} }

// wrap: the apply a provider is given, noting each settle it sends.
func (o *ownSecond) wrap(apply applyFn) applyFn {
	return func(ev semhome.Event) (semhome.Out, error) {
		if ev.Kind == "settle" {
			o.mu.Lock()
			o.last = time.Now()
			o.mu.Unlock()
		}
		return apply(ev)
	}
}

// run: every period, a settle of her own when nobody settled in the last two.
func (o *ownSecond) run(ctx context.Context, apply applyFn) {
	t := time.NewTicker(o.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			o.mu.Lock()
			quiet := time.Since(o.last) > 2*o.every
			if quiet {
				o.last = time.Now()
			}
			o.mu.Unlock()
			if quiet {
				_, _ = apply(semhome.Event{At: o.now(), Kind: "settle"})
			}
		}
	}
}
