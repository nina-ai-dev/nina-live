package wasmplug

import (
	"fmt"
	"testing"
)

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

// host("stay running WHY"): online for as long as a channel is linked, across plugins; off when the last lets go
// or closes (the maintainer's Pixel, 2026-12-08: WhatsApp linked, Nina frozen out of sight).
func TestStayRunningWhileAnyChannelHoldsIt(t *testing.T) {
	defer func(f func(bool, string)) { StayRunning = f }(StayRunning)
	a, b := &Plugin{c: Config{Name: "communication"}}, &Plugin{c: Config{Name: "telegram"}}
	StayRunning = nil
	if got := a.stayRunning("WhatsApp"); got != "not needed here" {
		t.Fatalf("a desktop: %q", got)
	}
	var told []string
	StayRunning = func(on bool, why string) { told = append(told, fmt.Sprint(on, " ", why)) }
	a.stayRunning("WhatsApp")
	a.stayRunning("WhatsApp")
	b.stayRunning("Telegram")
	a.stayRunning("off")
	b.Close(t.Context())
	want := []string{"true WhatsApp", "true Telegram, WhatsApp", "true Telegram", "false "}
	if fmt.Sprint(told) != fmt.Sprint(want) {
		t.Fatalf("told %q, want %q", told, want)
	}
}
