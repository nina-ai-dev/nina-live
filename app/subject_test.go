package app

import (
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// A provider's device list as the world's discovered event: a light is a device switched on and off, in its room;
// a thermometer is its room's reading; a unit is said to be left out, never dropped silently. The world takes it.
func TestAProvidersDevicesAreTheWorldsDiscovery(t *testing.T) {
	d, left := discoveredOf("tuya", []homeDevice{
		{Kind: "light", Entity: "light.bedroom_led", Name: "Bedroom LED", Room: "Bedroom"},
		{Kind: "thermometer", Name: "Kitchen sensor", Room: "Kitchen", Temperature: "sensor.kitchen_t", Humidity: "sensor.kitchen_h"},
		{Kind: "thermometer", Name: "Bedroom sensor", Room: "bedroom", Temperature: "sensor.bedroom_t"},
		{Kind: "unit", Name: "Prana", Room: "Bedroom", Prefix: "prana_bedroom"},
	})
	if d.Source != "tuya" || len(d.Rooms) != 2 || len(d.Devices) != 1 || len(left) != 1 {
		t.Fatalf("%+v, left %q", d, left)
	}
	if r := d.Rooms[0]; r.UID != "bedroom" || r.Temperature != "sensor.bedroom_t" {
		t.Fatalf("the bedroom: %+v", r)
	}
	if r := d.Rooms[1]; r.Temperature != "sensor.kitchen_t" || r.Humidity != "sensor.kitchen_h" {
		t.Fatalf("the kitchen: %+v", r)
	}
	if x := d.Devices[0]; x.Room != "bedroom" || x.Kind != "light" || x.Entity != "light.bedroom_led" {
		t.Fatalf("the light: %+v", x)
	}
	w := semhome.New(&semhome.Map{}, semhome.DefaultParams)
	out, err := w.Apply(semhome.Event{At: 1, Kind: "discovered", Home: d})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range out.Found.Names {
		names = append(names, n.Handle)
	}
	if len(names) != 3 {
		t.Fatalf("the world names %v", names)
	}
}
