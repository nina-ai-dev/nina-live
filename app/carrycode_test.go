package app

import (
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// An order its provider did not take (an alarm panel that asks for a code refuses her DISARM: nina-ha-plugin
// TestAnAlarmThatAsksForACodeIsNotTaken) is the carrier's error, which her host makes the rules' failed(ACT), said as
// not reached (metis-runtime metishome). It is asked once: never again, and with no code (she has none to give).
// CONTROL: an order the provider takes is carried.
func TestAnOrderNotTakenIsAFailureAskedOnce(t *testing.T) {
	srv, got := fakeHome(t)
	c := providerCarrier{by: map[string]*remoteHome{"home-assistant": {name: "home-assistant", url: srv.URL}}}
	panel := semhome.Order{Source: "home-assistant", Kind: "alarm", Handle: "hall_house_alarm", Entity: "alarm_control_panel.house"}
	off := panel
	off.Act = "turn_off" // DISARM
	err := c.Carry(off)
	if err == nil || !strings.Contains(err.Error(), "did not take turn_off on alarm_control_panel.house") {
		t.Fatalf("a disarm not taken: %v, want the carrier's failure", err)
	}
	on := panel
	on.Act = "turn_on" // the fake takes on: ARM
	if err := c.Carry(on); err != nil {
		t.Fatalf("CONTROL: an arm taken is not carried: %v", err)
	}
	var calls []string
	for _, g := range got() {
		if strings.HasPrefix(g, "nina_home_do ") {
			calls = append(calls, g)
		}
	}
	if len(calls) != 2 || !strings.Contains(calls[0], `"act":"turn_off"`) || !strings.Contains(calls[1], `"act":"turn_on"`) {
		t.Fatalf("the provider was asked %q, want the disarm once, then the arm", calls)
	}
	for _, c := range calls {
		if strings.Contains(c, "code") {
			t.Errorf("an order carries a code: %s", c)
		}
	}
}
