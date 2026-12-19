package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A plugin's own principals and day say who asks on its premises and when somebody is greeted or left in quiet.
func TestThePremisesOwnFilesSayWhoAsksAndItsDay(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("principals.yaml", "roles:\n  manager: {standing: owner}\n  community: {standing: member}\nunidentified: community\non_trust: manager\n")
	write("day.yaml", "routines: {sleep: \"22:00\", wake: \"07:00\"}\nquiet: {from: sleep, to: wake}\narrivals: {greet_after: 10m, small_talk_after: 2m}\n")
	b := &binding{Dir: dir, Binds: Binds{Premises: "office", Principals: "principals.yaml", Day: "day.yaml"}}
	p, err := premisesOf(b)
	if err != nil {
		t.Fatal(err)
	}
	if p.GreetAfter != 10*time.Minute || p.SmallTalkAfter != 2*time.Minute || p.QuietFrom != "22:00" || p.QuietTo != "07:00" {
		t.Fatalf("%+v", p)
	}
	at := func(hhmm string) float64 {
		d, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-07 "+hhmm, time.Local)
		return float64(d.Unix())
	}
	if !p.quietAt(at("23:30")) || !p.quietAt(at("06:59")) || p.quietAt(at("07:00")) || p.quietAt(at("12:00")) {
		t.Fatal("quiet hours across midnight")
	}
	// a plugin that says nothing of it: her defaults
	if p, err := premisesOf(&binding{Dir: dir, Binds: Binds{Premises: "house"}}); err != nil || p != (Premises{}) {
		t.Fatalf("%+v %v", p, err)
	}
	// an older day file whose arrivals is a word, not a map, greets nobody
	write("day.yaml", "arrivals: welcome_when_invited\n")
	if p, err := premisesOf(b); err != nil || p.GreetAfter != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	// its principals are not read: whatever they say of standings, the person speaking is the authority (the
	// maintainer, 2026-12-19)
	write("principals.yaml", "roles: {community: {standing: tenant}}\nunidentified: community\n")
	if _, err := premisesOf(b); err != nil {
		t.Fatalf("its principals were read: %v", err)
	}
}
