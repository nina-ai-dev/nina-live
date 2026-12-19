package app

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"gopkg.in/yaml.v3"
)

// A deployed start has the machine's clock whatever its config says (nina-controller, 2026-12-12: "It must not be
// reachable from a deployed config: no key in nina.yaml, only the harness binary or its flag"): no key of nina.yaml
// turns the simulated clock on, and without it the desk's action is refused, her modules are given no clock of
// hers, and the time read is the machine's.
func TestADeployedStartIgnoresTheSimulatedClock(t *testing.T) {
	var c Config
	file := "sim_clock: true\nsimclock: true\nSimClock: true\nsimulated_clock: true\nsimulated-clock: true\nclock: {simulated: true, at: \"2024-10-15 07:00\"}\n"
	if err := yaml.Unmarshal([]byte(file), &c); err != nil {
		t.Fatal(err)
	}
	if c.SimClock {
		t.Fatal("a key of nina.yaml turned the simulated clock on")
	}
	if clockOf(c) != nil {
		t.Fatal("a deployed start has a simulated clock")
	}
	p := &procs{clock: clockOf(c)}
	ok, err := p.Action("sim_clock", `{"at":"2024-10-15 07:00","token":"x"}`)
	if !ok || err == nil || !strings.Contains(err.Error(), "not a harness's start") {
		t.Fatalf("sim_clock in a deployed start: %v %v", ok, err)
	}
	if p.moduleClock() != nil {
		t.Fatal("her modules are given a clock of hers in a deployed start")
	}
	if voiceClock(c) != nil {
		t.Fatal("her voice is given a clock of hers in a deployed start")
	}
	if d := time.Since(clockOf(c).Now()); d < 0 || d > time.Second {
		t.Fatalf("her clock is %v off the machine's", d)
	}
	if d := math.Abs(clockOf(c).unix() - float64(time.Now().UnixNano())/1e9); d > 1 {
		t.Fatalf("her core's clock is %.1fs off the machine's", d)
	}
}

// In a harness's start (-simulated-clock) the invented desk sets her clock to its world's start and moves it: her
// core and her modules read that one clock. CONTROLS: before a world sets it, it is the machine's; a malformed
// action changes nothing.
func TestTheDeskSetsAndMovesHerSimulatedClock(t *testing.T) {
	harnessClock = simClock{}
	defer func() { harnessClock = simClock{} }()
	k := clockOf(Config{SimClock: true})
	if k == nil {
		t.Fatal("no simulated clock with the flag")
	}
	if d := time.Since(k.Now()); d < 0 || d > time.Second {
		t.Fatalf("CONTROL: before a world sets it, her clock is %v off the machine's", d)
	}
	p := &procs{clock: k}
	if _, err := p.Action("sim_clock", `{"at":"15 October","token":"x"}`); err == nil {
		t.Fatal("CONTROL: a malformed time was taken")
	}
	if _, err := p.Action("sim_clock", `{"token":"x"}`); err == nil {
		t.Fatal("CONTROL: neither at nor advance was taken")
	}
	if d := time.Since(k.Now()); d < 0 || d > time.Second {
		t.Fatalf("CONTROL: a refused action moved her clock (%v)", d)
	}
	start := time.Date(2024, 10, 15, 7, 0, 0, 0, time.Local)
	if _, err := p.Action("sim_clock", `{"at":"2024-10-15 07:00","speed":1,"token":"x"}`); err != nil {
		t.Fatal(err)
	}
	if d := k.Now().Sub(start); d < 0 || d > time.Second {
		t.Fatalf("set to the world's start, her clock is %v after it", d)
	}
	if _, err := p.Action("sim_clock", `{"advance":3600,"token":"x"}`); err != nil {
		t.Fatal(err)
	}
	if d := k.Now().Sub(start.Add(time.Hour)); d < 0 || d > time.Second {
		t.Fatalf("moved on an hour, her clock is %v after it", d)
	}
	if d := math.Abs(k.unix() - float64(k.Now().UnixNano())/1e9); d > 1 { // her core's
		t.Fatalf("her core reads %.1fs off", d)
	}
	if m := p.moduleClock(); m == nil || m().Sub(k.Now()) > time.Second || k.Now().Sub(m()) > time.Second { // her modules'
		t.Fatal("her modules do not read her clock")
	}
	if v := voiceClock(Config{SimClock: true}); v == nil || v().Sub(k.Now()) > time.Second || k.Now().Sub(v()) > time.Second { // her voice's day
		t.Fatal("her voice's turns are not told her clock")
	}
	// speed: sixty of her seconds for each of the machine's
	if _, err := p.Action("sim_clock", `{"at":"2027-03-08 09:00","speed":60,"token":"x"}`); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if d := k.Now().Sub(time.Date(2027, 3, 8, 9, 0, 0, 0, time.Local)); d < 5*time.Second || d > 30*time.Second {
		t.Fatalf("at speed 60, a tenth of a second is %v of hers", d)
	}
}

// Her world reads her clock (R1, 2026-12-18): in a harness's start the settles of her world and a reading a module
// posts without a time are stamped by her simulated clock, the one a timer's deadline is set on; before, they had the
// machine's, and a timer set on the world's day (79 days ahead of the machine) never rang. CONTROL: with no
// simulated clock (a deployed start) both are the machine's.
func TestHerWorldSettlesOnHerClock(t *testing.T) {
	harnessClock = simClock{}
	defer func() { harnessClock = simClock{} }()
	k := clockOf(Config{SimClock: true})
	if _, err := (&procs{clock: k}).Action("sim_clock", `{"at":"2027-03-08 09:00","speed":1,"token":"x"}`); err != nil {
		t.Fatal(err)
	}
	world := time.Date(2027, 3, 8, 9, 0, 0, 0, time.Local)
	for _, c := range []struct {
		name  string
		clock *simClock
		at    func() time.Time
	}{{"a harness's start", k, func() time.Time { return world }}, {"CONTROL: a deployed start", nil, time.Now}} {
		h := &remoteHome{name: "home-assistant", clock: c.clock}
		var hw registry.HomeWiring
		h.wire(homeCaps{}, &hw)
		got := make(chan semhome.Event, 16)
		ctx, cancel := context.WithCancel(context.Background())
		go hw.Watch(ctx, func(e semhome.Event) (semhome.Out, error) { got <- e; return semhome.Out{}, nil }, func(string, string) {})
		near := func(what string, e semhome.Event) {
			t.Helper()
			if d := math.Abs(e.At - float64(c.at().UnixNano())/1e9); d > 5 {
				t.Errorf("%s: %s at %s, %.0fs off her clock", c.name, what, time.Unix(int64(e.At), 0).Format(time.DateTime), d)
			}
		}
		select {
		case e := <-got:
			if e.Kind != "settle" {
				t.Fatalf("%s: %s, not a settle", c.name, e.Kind)
			}
			near("a settle", e)
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: no settle in 3 s", c.name)
		}
		if _, err := h.posted("home_event", []byte(`{"event":{"kind":"settle"}}`)); err != nil {
			t.Fatal(err)
		}
		for e := range got {
			if e.At != 0 {
				near("a module's post without a time", e)
				break
			}
		}
		cancel()
	}
}
