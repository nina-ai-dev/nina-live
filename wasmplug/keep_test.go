package wasmplug

import "testing"

// host("keep running WHY"): one hold of the app per plugin, released by "off" or its close; nothing on a desktop
// (the maintainer's Pixel, 2026-12-08: Nina frozen while the person typed WhatsApp's code in WhatsApp).
func TestKeepRunningHoldsTheAppOncePerPluginUntilOff(t *testing.T) {
	defer func(f func(string) func()) { KeepRunning = f }(KeepRunning)
	p := &Plugin{c: Config{Name: "communication"}}
	KeepRunning = nil
	if got := p.keepRunning("linking WhatsApp"); got != "not needed here" || p.keep != nil {
		t.Fatalf("a desktop: %q", got)
	}
	holds, releases := []string{}, 0
	KeepRunning = func(why string) func() { holds = append(holds, why); return func() { releases++ } }
	if got := p.keepRunning("linking WhatsApp"); got != "held" {
		t.Fatal(got)
	}
	p.keepRunning("linking WhatsApp again")
	if len(holds) != 1 || holds[0] != "linking WhatsApp" {
		t.Fatalf("holds %q", holds)
	}
	if got := p.keepRunning("off"); got != "released" || releases != 1 || p.keep != nil {
		t.Fatalf("%q, %d released", got, releases)
	}
	p.keepRunning("off")
	if releases != 1 {
		t.Fatal("released twice")
	}
	p.keepRunning("")
	if holds[1] != "communication" {
		t.Fatalf("no reason: %q", holds)
	}
	p.Close(t.Context())
	if releases != 2 || p.keep != nil {
		t.Fatalf("its close: %d released", releases)
	}
}
