package app

import (
	"context"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/homedomain"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

func TestASceneIsSweptOnlyOnARequest(t *testing.T) {
	metisc := os.Getenv("METISC")
	root, err := filepath.Abs("../catalog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "domains", "build")); metisc == "" || err != nil {
		rigenv.Missing(t, "requires the compiled catalogue and METISC")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "home.map.json")
	if err := os.WriteFile(path, []byte(`{"rooms":{"r1":{"name":"bedroom"}},"lights":{"l2":{"room":"r1","words":["bedroom light"],"entity":"light.test_bedroom"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METIS_HOME_MAP", path)
	t.Setenv("METIS_HOME_HA", "")
	log, err := nlog.Open(filepath.Join(dir, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	device := make(bindingDevice, 4)
	// the home a provider found and carries the world's orders for (HOME-MODEL.md §10 step 7: the lights are her member
	// devices', acting only on what the world was told): the map's one light, its orders as the binding's commands
	found := &semhome.Discovered{Source: "test", Rooms: []semhome.DRoom{{UID: "r1", Name: "bedroom"}},
		Devices: []semhome.DDevice{{UID: "l2", Name: "bedroom light", Room: "r1", Kind: "light", Entity: "light.test_bedroom",
			Can: []string{"power"}, Read: map[string]map[string]string{"power": {"off": "off", "*": "on"}}}}}
	carrier := metishome.CarrierFunc(func(o semhome.Order) error {
		device.Do(o.Kind, map[string]string{"light.test_bedroom": "l2"}[o.Entity], map[string]string{"turn_on": "on", "turn_off": "off"}[o.Act], nil)
		return nil
	})
	k, err := core.Open(ctx, core.Config{Domain: homedomain.Make, DomainParams: homedomain.Params(), Root: root, Map: path, Log: log, Metisc: metisc, Composed: true, Device: device,
		Carrier: carrier, Discovered: homedomain.Discovering(func(context.Context, bool) []*semhome.Discovered { return []*semhome.Discovered{found} })})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := homedomain.HomeApply(k.World.Apply)((semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.test_bedroom", State: "on"}})); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); k.Run(ctx, 40*time.Millisecond) }()
	defer func() { cancel(); <-done }()

	scene := voiceTools(k, nil, "", nil).Funcs["home_scenes"]
	// what the turn was is the interpreter's word (the call's act), not read from the person's words here: a sweep
	// proposed on a farewell, a question or a supposition is left
	for _, force := range []string{"farewell", "question", "supposition"} {
		proposed := scene(dialoguegate.WithForce(ctx, force), map[string]any{"intent": "NIGHT"})
		if proposed["status"] != "refused" {
			t.Fatalf("a sweep proposed on a %s returned %v", force, proposed)
		}
	}
	if len(device) != 0 {
		t.Fatal("a control reached the device provider")
	}
	const bedtime = "Good night Nina, I'm off to sleep"
	proposed := scene(dialoguegate.WithForce(dialoguegate.WithPersonWords(ctx, bedtime), "request"), map[string]any{"intent": "NIGHT"})
	if proposed["status"] != "done" {
		t.Fatalf("the guarded scene refused the bedtime control: %v", proposed)
	}
	select {
	case command := <-device:
		if command != "light:l2:off" {
			t.Fatalf("the scene issued %q", command)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the scene never reached the device provider")
	}
}
