package app

import (
	"context"
	"sync"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
)

// With no provider settling her world, her own second settles it, at her clock; CONTROL: a provider that settles
// every period gets no settle of hers beside its own.
func TestHerOwnSecondSettlesHerWorldWhereNoProviderDoes(t *testing.T) {
	var mu sync.Mutex
	var mine []sw.Event
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(mine) }
	world := func(ev sw.Event) (sw.Out, error) {
		mu.Lock()
		mine = append(mine, ev)
		mu.Unlock()
		return sw.Out{}, nil
	}

	o := newOwnSecond(func() float64 { return 1797711643 })
	o.every = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { o.run(ctx, world); close(done) }()
	time.Sleep(200 * time.Millisecond)
	cancel()
	<-done // stopped: no settle of this run reaches the CONTROL's count (nina-live CI on 6691d58: one did)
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
	provider := o.wrap(func(ev sw.Event) (sw.Out, error) {
		mu.Lock()
		theirs++
		mu.Unlock()
		return sw.Out{}, nil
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
				_, _ = provider(sw.Event{Kind: "settle"})
			}
		}
	}()
	_, _ = provider(sw.Event{Kind: "settle"}) // settled before her first period
	done = make(chan struct{})
	go func() { o.run(ctx, world); close(done) }()
	time.Sleep(600 * time.Millisecond)
	cancel()
	<-done
	if n := count(); n != 0 {
		t.Errorf("CONTROL: a provider settling, and %d settles of hers beside (want none; theirs %d)", n, theirs)
	}
}
