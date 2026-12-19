package app

import (
	"context"
	"sync"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// With no provider settling her world, her own second settles it, at her clock; CONTROL: a provider that settles
// every period gets no settle of hers beside its own.
func TestHerOwnSecondSettlesHerWorldWhereNoProviderDoes(t *testing.T) {
	var mu sync.Mutex
	var mine []semhome.Event
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(mine) }
	world := func(ev semhome.Event) (semhome.Out, error) {
		mu.Lock()
		mine = append(mine, ev)
		mu.Unlock()
		return semhome.Out{}, nil
	}

	o := newOwnSecond(func() float64 { return 1797711643 })
	o.every = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	go o.run(ctx, world)
	time.Sleep(200 * time.Millisecond)
	cancel()
	if n := count(); n < 2 {
		t.Fatalf("no provider: %d settles of her own in 200 ms, want several", n)
	}
	mu.Lock()
	if mine[0].Kind != "settle" || mine[0].At != 1797711643 {
		t.Errorf("her settle: %+v (want kind settle at her clock)", mine[0])
	}
	mu.Unlock()

	// CONTROL: a provider settling every period through the wrapped apply; her period is long beside the provider's,
	// so a busy machine's pause (nina-testing integration 50546265197: one settle of hers beside 20) is no quiet
	mu.Lock()
	mine = nil
	mu.Unlock()
	var theirs int
	o = newOwnSecond(func() float64 { return 1 })
	o.every = 100 * time.Millisecond
	provider := o.wrap(func(ev semhome.Event) (semhome.Out, error) {
		mu.Lock()
		theirs++
		mu.Unlock()
		return semhome.Out{}, nil
	})
	ctx, cancel = context.WithCancel(context.Background())
	go func() {
		t := time.NewTicker(5 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_, _ = provider(semhome.Event{Kind: "settle"})
			}
		}
	}()
	_, _ = provider(semhome.Event{Kind: "settle"}) // settled before her first period
	go o.run(ctx, world)
	time.Sleep(600 * time.Millisecond)
	cancel()
	if n := count(); n != 0 {
		t.Errorf("CONTROL: a provider settling, and %d settles of hers beside (want none; theirs %d)", n, theirs)
	}
}
