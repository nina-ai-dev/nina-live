package core

import (
	"sync/atomic"
	"testing"
	"time"
)

// The changes that come while her settings are being drawn are one more drawing, after the last of them, and none of
// their callers waits for it.
func TestChangesWhileDrawingAreOneDrawingAfter(t *testing.T) {
	var drawn atomic.Int32
	in, out := make(chan bool, 8), make(chan bool)
	k := &Core{Cfg: Config{Now: func() float64 { return 0 }}, MarketView: func() map[string]any { drawn.Add(1); in <- true; <-out; return nil }}
	k.voice = &waking{}
	first := make(chan bool)
	go func() { k.WhatsAppChanged(); close(first) }()
	<-in
	for i := 0; i < 10; i++ {
		k.WhatsAppChanged() // returns at once
	}
	out <- true
	<-first
	<-in // the one after
	out <- true
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		k.redraw.Lock()
		busy := k.redrawing
		k.redraw.Unlock()
		if !busy {
			break
		}
		if time.Now().After(end) {
			t.Fatal("still drawing")
		}
	}
	if n := drawn.Load(); n != 2 {
		t.Fatalf("drawn %d times, want 2", n)
	}
	go func() { <-in; out <- true }()
	k.WhatsAppChanged() // and a later change is drawn again
	if n := drawn.Load(); n != 3 {
		t.Fatalf("a later change: drawn %d times, want 3", n)
	}
}
