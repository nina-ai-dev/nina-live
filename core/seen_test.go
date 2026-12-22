package core

import (
	"context"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// The devices people carry: kept only for a named person who asked her to know them by one, never by address, and
// forgotten when they take it back. Nothing of a device nobody linked reaches the world or her log.
func TestADeviceIsKnownOnlyForANamedPersonWhoAskedAndNeverByAddress(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.World == nil {
		t.Skip("no world")
	}
	r.k.Cfg.DeviceSalt = "test-salt-not-secret"
	ctx := context.Background()
	const phone, other = "AA:BB:CC:00:11:22", "DE:AD:BE:EF:00:01"
	r.k.Seen([]Sighting{{Address: phone, RSSI: -55, Via: "ble"}, {Address: other, RSSI: -80, Via: "ble"}})
	devices := func() int {
		homeOf(r.k.World).W.Lock()
		defer homeOf(r.k.World).W.Unlock()
		n := 0
		for id := range homeOf(r.k.World).W.Entries {
			if strings.HasPrefix(id, semhome.DevicePrefix) {
				n++
			}
		}
		return n
	}
	if devices() != 0 {
		t.Fatal("a device nobody linked is in the world")
	}
	var said errNotSaid
	if err := r.k.keepDevice(ctx, Here, true); err == nil || !strings.Contains(err.Error(), "name") {
		t.Fatalf("linked to nobody's name: %v %v", err, said)
	}
	if _, err := r.k.World.Apply(hev(semhome.Event{At: r.k.Cfg.Now(), Kind: "tell", Person: "the person", ID: Here, Var: "named", Value: "Ana", Until: r.k.Cfg.Now() + 600})); err != nil {
		t.Fatal(err)
	}
	if err := r.k.keepDevice(ctx, Here, true); err != nil {
		t.Fatalf("Ana opts in: %v", err)
	}
	if devices() != 1 {
		t.Fatalf("devices kept: %d", devices())
	}
	r.k.Seen([]Sighting{{Address: phone, RSSI: -58, Via: "ble"}, {Address: other, RSSI: -79, Via: "ble"}})
	c := homeOf(r.k.World).Constellation(r.k.Cfg.Now(), SeenSpan)
	if len(c["person_ana"]) != 1 {
		t.Fatalf("Ana's phone, the strongest that came in with her: %+v", c)
	}
	if lines := strings.Join(r.k.WorldLines(), "\n"); !strings.Contains(lines, "ana may be here") {
		t.Fatalf("her context:\n%s", lines)
	}
	if n := r.k.unlinkAll("person_ana", "turn"); n != 1 || devices() != 0 {
		t.Fatalf("taken back: %d, left %d", n, devices())
	}
	// no address anywhere in her log
	_ = r.k.Log.Read(ctx, 0, func(e nlog.Event) error {
		for _, a := range []string{phone, other, strings.ToLower(phone), strings.ToLower(other)} {
			if strings.Contains(string(e.Data), a) {
				t.Fatalf("an address in her log (%s/%s): %s", e.Stream, e.Kind, e.Data)
			}
		}
		return nil
	})
}
