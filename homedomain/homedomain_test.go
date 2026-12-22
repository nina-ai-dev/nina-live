package homedomain

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/world"
)

// mapWith is the wired test map with the lab's thermometer given a further one (more.go), at a path of its own.
func mapWith(t *testing.T, more bool) string {
	b, err := os.ReadFile(wired)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if more {
		s = strings.Replace(s, `"humidity": "sensor.lab_humidity"`,
			`"humidity": "sensor.lab_humidity", "more": [{"temperature": "sensor.lab2_temperature", "humidity": "sensor.lab2_humidity"}]`, 1)
	}
	p := filepath.Join(t.TempDir(), "home.map.json")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func reading(t *testing.T, at float64, entity, state string) sw.Event {
	n, err := semhome.Event{At: at, Kind: "ha_state", HA: &semhome.HAState{EntityID: entity, State: state}}.Neutral()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A room's further thermometer is read as its thermometer when the world takes it as a semworld event (the domain's
// Take: the room's temperature is known from it alone), as world/more.go read it before the domain was the product's.
func TestAFurtherThermometersReadingIsItsRoomsThroughTake(t *testing.T) {
	climate := func(more bool) *semhome.Climate {
		d, err := New(mapWith(t, more), semhome.Params{})
		if err != nil {
			t.Fatal(err)
		}
		for i, at := range []float64{10, 20, 30} {
			if _, err := d.Take(reading(t, at, "sensor.lab2_temperature", []string{"23.1", "23.2", "23.1"}[i])); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Take(sw.Event{At: at + 1, Kind: "settle"}); err != nil {
				t.Fatal(err)
			}
		}
		return d.State().Climate["r2"]
	}
	if c := climate(true); c == nil || c.C < 23 || c.C > 23.3 {
		t.Fatalf("the lab's temperature from its further thermometer: %+v", c)
	}
	// CONTROL: a map without it: the reading is nobody's thermometer
	if c := climate(false); c != nil && c.C > 23 {
		t.Fatalf("a thermometer not on the map read as the lab's: %+v", c)
	}
}

// A home provider's events reach her log as it wrote them (an ha_state stays one: a binary from before reads the
// log after a rollback) and its answer is the home's.
func TestAHomeProvidersEventGoesToTheLogAsWrittenAndItsAnswerIsTheHomes(t *testing.T) {
	l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	w, _, err := world.Open(context.Background(), l, cfg("test-apply"))
	if err != nil {
		t.Fatal(err)
	}
	apply := HomeApply(w.Apply)
	if _, err := apply(semhome.Event{At: 1, Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.lab", State: "on"}}); err != nil {
		t.Fatal(err)
	}
	out, err := apply(semhome.Event{At: 2, Kind: "discovered", Home: &semhome.Discovered{Source: "fake",
		Rooms:   []semhome.DRoom{{UID: "x", Name: "Studio"}},
		Devices: []semhome.DDevice{{UID: "d", Name: "Studio lamp", Room: "x", Kind: "light", Entity: "light.fake_studio_lamp", Can: []string{"power"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Found == nil || len(out.Found.Added) == 0 {
		t.Fatalf("the home's answer to a discovery: %+v", out)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	if err := l.Read(context.Background(), 0, func(e nlog.Event) error {
		kinds = append(kinds, e.Kind)
		if e.Kind == "ha_state" && !strings.Contains(string(e.Data), `"entity_id":"light.lab"`) {
			t.Errorf("the ha_state's line: %s", e.Data)
		}
		return nil
	}, world.Stream); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(kinds, " "); !strings.Contains(got, "ha_state") || !strings.Contains(got, "discovered") || strings.Contains(got, "reading") {
		t.Fatalf("her log's world stream: %s", got)
	}
}

// The providers' homes told to her world say what they changed (core.Config.Discovered); a refused one is not
// counted.
func TestDiscoveringTellsEachProvidersHomeAndSaysWhatChanged(t *testing.T) {
	d, err := New(wired, semhome.Params{})
	if err != nil {
		t.Fatal(err)
	}
	homes := []*semhome.Discovered{{Source: "fake", Rooms: []semhome.DRoom{{UID: "x", Name: "Studio"}},
		Devices: []semhome.DDevice{{UID: "d", Name: "Studio lamp", Room: "x", Kind: "light", Entity: "light.fake_studio_lamp", Can: []string{"power"}}}}}
	got := Discovering(func(context.Context, bool) []*semhome.Discovered { return homes })(context.Background(), false, d.Take)
	if got.N != 1 || len(got.Added) == 0 {
		t.Fatalf("one home told: %+v", got)
	}
	// CONTROL: a writer that refuses: nothing told, nothing changed
	refuse := func(sw.Event) (sw.Out, error) { return sw.Out{}, os.ErrPermission }
	if got := Discovering(func(context.Context, bool) []*semhome.Discovered { return homes })(context.Background(), false, refuse); got.N != 0 || len(got.Added) != 0 {
		t.Fatalf("a refused home: %+v", got)
	}
	if Discovering(nil) != nil {
		t.Fatal("no providers' homes: no Discovered")
	}
}
