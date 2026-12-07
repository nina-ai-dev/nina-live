package wasmplug

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// bluetoothctl's lines as a Pi prints them (the prompt, carriage returns, colours), addresses made up: a paired
// phone's service data between other devices' manufacturer data.
const nearFixture = "[bluetoothctl]> \r      \r\x1b[0;93m[CHG]\x1b[0m Device 11:22:33:44:55:66 RSSI: 0xffffffc4 (-60)\n" +
	"[bluetoothctl]> \r      \r[CHG] Device AA:BB:CC:DD:EE:FF ManufacturerData.Key: 0x004c (76)\n" +
	"[bluetoothctl]> \r      \r[CHG] Device AA:BB:CC:DD:EE:FF ManufacturerData.Value:\n" +
	"[bluetoothctl]> \r      \r  10 05 01 18 2d 07 c3 2c                          ....-..,        \n" +
	"[bluetoothctl]> \r      \r[CHG] Device 11:22:33:44:55:66 ServiceData.Key: 2d07c32c-f665-4345-aae8-1494b8abeaf2\n" +
	"[bluetoothctl]> \r      \r[CHG] Device 11:22:33:44:55:66 ServiceData.Value:\n" +
	"[bluetoothctl]> \r      \r  de ad be ef 01 02 03 04                          ........        \n" +
	"[bluetoothctl]> \r      \r[CHG] Device 77:22:33:44:55:66 ServiceData.Key: 0000fe2c-0000-1000-8000-00805f9b34fb\n" +
	"[bluetoothctl]> \r      \r[CHG] Device 77:22:33:44:55:66 ServiceData.Value:\n" +
	"[bluetoothctl]> \r      \r  00 11 22                                         .\"              \n" +
	"[bluetoothctl]> \r      \r[CHG] Device AA:BB:CC:DD:EE:FF RSSI: 0xffffffb0 (-80)\n"

func TestNearHearsOnlyAPairedPhonesCode(t *testing.T) {
	var got []string
	var rssi []int
	parseNear(strings.NewReader(nearFixture), func(code string, r int) { got = append(got, code); rssi = append(rssi, r) })
	if len(got) != 1 || got[0] != "deadbeef01020304" || rssi[0] != -60 {
		t.Fatalf("heard %v %v, want only the paired phone's deadbeef01020304 at -60", got, rssi)
	}
}

func TestNearSightingsAreKeptTwoMinutesAndCarryNoAddress(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	n := &nearScanner{seen: map[string]sighting{}, now: func() time.Time { return now },
		command: func(ctx context.Context) *exec.Cmd {
			c := exec.CommandContext(ctx, "cat")
			c.Stdin = strings.NewReader(nearFixture)
			return c
		}}
	n.Sightings() // starts the scan
	deadline := time.Now().Add(5 * time.Second)
	for {
		if s, _ := n.Sightings(); len(s) == 1 {
			if s[0].Code != "deadbeef01020304" || s[0].RSSI != -60 || s[0].Age != 0 {
				t.Fatalf("sighting %+v", s[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the scan heard nothing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	n.mu.Lock()
	now = now.Add(nearKeep + time.Second)
	n.mu.Unlock()
	if s, _ := n.Sightings(); len(s) != 0 {
		t.Fatalf("a phone unheard for over two minutes is still given: %+v", s)
	}
}

// bluetoothctl 5.64 (Ubuntu 22.04, Pascal 2026-12-07) writes its prompt and an erase-line before each line, the
// service data's key and value as two words, and the RSSI as a plain number.
func TestTheScanIsReadFromAnOlderBluetoothctlToo(t *testing.T) {
	const old = "\x1b[0;94m[bluetooth]\x1b[0m# \r\x1b[K[\x01\x1b[0;93m\x02CHG\x01\x1b[0m\x02] Device 11:22:33:44:55:66 RSSI: -69\n" +
		"\x1b[0;94m[bluetooth]\x1b[0m# \r\x1b[K[\x01\x1b[0;93m\x02CHG\x01\x1b[0m\x02] Device 11:22:33:44:55:66 ServiceData Key: 2d07c32c-f665-4345-aae8-1494b8abeaf2\n" +
		"\x1b[0;94m[bluetooth]\x1b[0m# \r\x1b[K[\x01\x1b[0;93m\x02CHG\x01\x1b[0m\x02] Device 11:22:33:44:55:66 ServiceData Value:\n" +
		"\x1b[0;94m[bluetooth]\x1b[0m# \r\x1b[K  a2 67 cd 25 ef d2 b7 89                          .g.%....        \n" +
		"\x1b[0;94m[bluetooth]\x1b[0m# \r\x1b[K[\x01\x1b[0;93m\x02CHG\x01\x1b[0m\x02] Device 77:22:33:44:55:66 RSSI: -80\n"
	var code string
	var rssi int
	parseNear(strings.NewReader(old), func(c string, r int) { code, rssi = c, r })
	if code != "a267cd25efd2b789" || rssi != -69 {
		t.Fatalf("heard %q at %d", code, rssi)
	}
}
