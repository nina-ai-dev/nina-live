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
	rigConfig = func(c *Config) { c.GreetAfter = time.Millisecond } // before her loop runs
	t.Cleanup(func() { rigConfig = nil })
	r := newRig(t, tasks.All)
	rigConfig = nil
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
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
	rigConfig = func(c *Config) { c.GreetAfter, c.SmallTalkAfter = time.Millisecond, 200*time.Millisecond } // before her loop
	t.Cleanup(func() { rigConfig = nil })
	r := newRig(t, tasks.All)
	rigConfig = nil
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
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

// Do-not-disturb's three sources ask the same quiet: the switch, the phone, and a time span of her settings; it
// ends when the last of them does.
func TestDoNotDisturbByTheSwitchThePhoneAndTheTimeOfDay(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil || r.k.World == nil {
		t.Skip("no ontology")
	}
	at := time.Date(2026, 12, 7, 21, 0, 0, 0, time.Local) // a Monday evening
	r.k.Cfg.Now = func() float64 { return float64(at.Unix()) }
	quiet := func(want bool, what string) {
		t.Helper()
		r.k.dndSync(false)
		if got := r.k.quietNow(); got != want {
			t.Fatalf("%s: quiet %v, want %v (%v)", what, got, want, r.k.dndView())
		}
	}
	quiet(false, "nothing asked")
	if done, err := r.k.Action("dnd_spans", `[{"name":"Night","from":"22:00","to":"07:00","days":[1,2,3,4,5]}]`); !done || err != nil {
		t.Fatal(done, err)
	}
	quiet(false, "before the span")
	at = at.Add(90 * time.Minute) // 22:30 Monday
	quiet(true, "in the span")
	if why := r.k.dndView()["why"]; why != "schedule Night" {
		t.Fatalf("why: %v", why)
	}
	at = time.Date(2026, 12, 12, 6, 0, 0, 0, time.Local) // Saturday 06:00: Friday's night still
	quiet(true, "the morning after a day of the span")
	at = time.Date(2026, 12, 13, 6, 0, 0, 0, time.Local) // Sunday 06:00: Saturday is not one of its days
	quiet(false, "the morning after a day that is not")
	if err := r.k.DNDFrom(true, "phone"); err != nil {
		t.Fatal(err)
	}
	quiet(true, "the phone")
	if err := r.k.DNDFrom(true, "settings"); err != nil {
		t.Fatal(err)
	}
	if err := r.k.DNDFrom(false, "phone"); err != nil {
		t.Fatal(err)
	}
	quiet(true, "the switch, the phone's ended")
	if err := r.k.DNDFrom(false, "settings"); err != nil {
		t.Fatal(err)
	}
	quiet(false, "all ended")
	if _, err := r.k.Action("dnd_spans", `[{"from":"25:00","to":"07:00"}]`); err == nil {
		t.Fatal("a time that is none was taken")
	}
}
