package core

import (
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// Somebody coming in after the place was empty is an occasion for a word of hers, when her rules say so: not the
// first reading after her start, not while the person asked for quiet (her narration: urgent things only), and again
// once they let her speak again.
func TestSomebodyComingInIsGreetedUnlessQuietIsAsked(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	r.k.Cfg.GreetAfter = time.Millisecond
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
	r.k.Narration("urgent", "settings")
	comes()
	if n := greeted(); n != 1 {
		t.Fatalf("greeted while quiet was asked: %d", n)
	}
	leaves()
	r.k.Narration("important", "settings")
	comes()
	if n := greeted(); n != 2 {
		t.Fatalf("quiet is over: %d greetings", n)
	}
}

// Somebody greeted who is still there a while later, nobody having spoken, may hear one remark; not when they left,
// and not twice for one arrival.
func TestSomebodyWhoLingersMayHearOneRemark(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	r.k.Cfg.GreetAfter, r.k.Cfg.SmallTalkAfter = time.Millisecond, 200*time.Millisecond
	remarks := func() int {
		r.v.mu.Lock()
		defer r.v.mu.Unlock()
		n := 0
		for _, s := range r.v.notes {
			if strings.Contains(s, "still here and nobody has spoken") {
				n++
			}
		}
		return n
	}
	r.k.Presence(Presence{Present: true, Distance: 3})
	r.k.Presence(Presence{})
	time.Sleep(20 * time.Millisecond)
	r.k.Presence(Presence{Present: true, Distance: 3}) // greeted
	time.Sleep(600 * time.Millisecond)
	if n := remarks(); n != 1 {
		t.Fatalf("lingered: %d remarks\n%v", n, r.v.notes)
	}
	r.k.Presence(Presence{})
	time.Sleep(20 * time.Millisecond)
	r.k.Presence(Presence{Present: true, Distance: 3})
	r.k.Presence(Presence{}) // gone before the remark was due
	time.Sleep(600 * time.Millisecond)
	if n := remarks(); n != 1 {
		t.Fatalf("a remark to nobody: %d", n)
	}
}

// Do-not-disturb, from her card or a phone, holds the greeting as her narration setting does.
func TestDoNotDisturbHoldsTheGreeting(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || r.k.World == nil {
		t.Skip("no ontology")
	}
	if err := r.k.DND(true, "phone"); err != nil {
		t.Fatal(err)
	}
	if !r.k.quietNow() {
		t.Fatal("do not disturb: not quiet")
	}
	if err := r.k.DND(false, "phone"); err != nil {
		t.Fatal(err)
	}
	if r.k.quietNow() {
		t.Fatal("do not disturb off: quiet still")
	}
}
