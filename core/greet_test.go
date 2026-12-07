package core

import (
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// Somebody coming in after the place was empty is an occasion for a word of hers, when her rules say so: not the
// first reading after her start, not while quiet is asked, and again once quiet is over.
func TestSomebodyComingInIsGreetedUnlessQuietIsAsked(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	quiet := false
	r.k.Cfg.GreetAfter = time.Millisecond
	r.k.Cfg.Quiet = func() bool { return quiet }
	greeted := func() int {
		time.Sleep(300 * time.Millisecond)
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		n := 0
		for _, s := range r.v.notes {
			if strings.Contains(s, "has just come in") {
				n++
			}
		}
		return n
	}
	comes := func() { r.k.Presence(Presence{Present: true, Distance: 3}) }
	leaves := func() { r.k.Presence(Presence{}); time.Sleep(20 * time.Millisecond) }
	comes()
	if n := greeted(); n != 0 {
		t.Fatalf("greeted somebody who may have been here all along: %d", n)
	}
	leaves()
	comes()
	if n := greeted(); n != 1 {
		t.Fatalf("somebody came in: %d greetings\n%v", n, r.v.notes)
	}
	leaves()
	quiet = true
	comes()
	if n := greeted(); n != 1 {
		t.Fatalf("greeted while quiet was asked: %d", n)
	}
	leaves()
	quiet = false
	comes()
	if n := greeted(); n != 2 {
		t.Fatalf("quiet is over: %d greetings", n)
	}
}
