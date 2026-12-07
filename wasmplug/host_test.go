package wasmplug

import (
	"os"
	"path/filepath"
	"testing"
)

// A Pi shows its temperature as a thermal zone, a PC as hardware monitors: both are read, the warmest first.
func TestTheMachinesTemperatureIsItsWarmestSensor(t *testing.T) {
	sys := t.TempDir()
	put := func(p, v string) {
		f := filepath.Join(sys, p)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := HostTemperature(sys); err == nil {
		t.Fatal("a machine with no sensor has a temperature")
	}
	put("class/thermal/thermal_zone0/type", "cpu-thermal")
	put("class/thermal/thermal_zone0/temp", "61234")
	put("class/hwmon/hwmon1/name", "coretemp")
	put("class/hwmon/hwmon1/temp1_label", "Package id 0")
	put("class/hwmon/hwmon1/temp1_input", "72500")
	put("class/hwmon/hwmon1/temp2_input", "-273000") // no reading
	warmest, zones, err := HostTemperature(sys)
	if err != nil || warmest != 72.5 || len(zones) != 2 || zones[0].Name != "coretemp Package id 0" || zones[1].Celsius != 61.2 {
		t.Fatalf("%v %+v %v", warmest, zones, err)
	}
}
