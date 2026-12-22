package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// houseDevice obeys every unit of the house, as its feed would report it.
type houseDevice struct{ k **Core }

func (d houseDevice) Do(kind, role, op string, value any) bool {
	if kind == "unit" && (op == "on" || op == "off") {
		go func() {
			time.Sleep(150 * time.Millisecond)
			d.reads("guest_"+strings.TrimPrefix(role, "u"), op)
		}()
	}
	return true
}

func (d houseDevice) reads(prefix, state string) {
	k := *d.k
	for _, f := range []string{"supply", "extract"} {
		k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "fan." + prefix + "_" + f + "_fan", State: state}}))
	}
}

// TestAHomeOfAnySize: a house of twelve rooms with a ventilation unit in each (there were eight of each, the user:
// "our repetitive headache"). The twelfth is commanded, refused when it runs already, asked about, and reached by the
// night scene; a unit the house does not have is still refused. CONTROL: with the fixed slots (u1..u8) the twelfth had
// no rule.
func TestAHomeOfAnySize(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "catalog", "world", "home.map.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	rooms, units := map[string]any{}, map[string]any{}
	for i := 1; i <= 12; i++ {
		name := fmt.Sprintf("guest room %c", 'a'+i-1)
		rooms[fmt.Sprintf("r%d", i)] = map[string]any{"name": name, "words": []any{name}}
		units[fmt.Sprintf("u%d", i)] = map[string]any{"room": fmt.Sprintf("r%d", i), "words": []any{name + " ventilation"},
			"prefix": fmt.Sprintf("guest_%d", i)}
	}
	m["rooms"], m["units"], m["lights"], m["tvs"], m["ir"] = rooms, units, map[string]any{}, map[string]any{}, map[string]any{}
	m["radar"], m["thermometers"] = map[string]any{}, map[string]any{}
	b, _ = json.Marshal(m)
	old := rigMap
	var k *Core
	house := houseDevice{&k}
	rigDevice = house
	rigMap = filepath.Join(t.TempDir(), "home.map.json")
	t.Cleanup(func() { rigMap, rigDevice = old, nil })
	if err := os.WriteFile(rigMap, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METIS_HOME_MAP", rigMap)
	r := newRig(t, tasks.All)
	k = r.k
	for i := 1; i <= 12; i++ {
		house.reads(fmt.Sprintf("guest_%d", i), "off")
	}
	r.k.World.Flush()
	time.Sleep(400 * time.Millisecond)
	ctx := context.Background()
	air := func(intent, device string) string {
		return r.k.Home.Call(ctx, "home_air", map[string]any{"intent": intent, "device": device}).Status
	}
	if s := air("ON", "guest room l ventilation"); s != "done" {
		t.Fatalf("the twelfth unit on: %s", s)
	}
	time.Sleep(2 * time.Second)
	r.k.World.Flush()
	for _, c := range []struct{ intent, device, want string }{
		{"ON", "guest room l ventilation", "refused"}, {"QUERY", "guest room l ventilation", "done"},
		{"ON", "ux", "refused"}, {"ON", "ua", "refused"},
	} {
		if s := air(c.intent, c.device); s != c.want {
			t.Errorf("%s %s: %s, want %s", c.intent, c.device, s, c.want)
		}
	}
	if o := r.k.Home.Call(ctx, "home_scenes", map[string]any{"intent": "NIGHT"}); o.Status != "done" {
		t.Fatalf("the night scene: %+v", o)
	}
	var swept string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && !strings.Contains(swept, "sweep_night[U=u12]"); time.Sleep(200 * time.Millisecond) {
		r.k.World.Flush()
		swept = ""
		r.k.Log.Read(ctx, 0, func(e nlog.Event) error {
			if d := string(e.Data); e.Stream == "reasoning" && strings.Contains(d, `"rule":"sweep_night`) {
				swept += d + "\n"
			}
			return nil
		})
	}
	if !strings.Contains(swept, "sweep_night[U=u12]") {
		t.Errorf("the night scene did not reach the twelfth unit:\n%s", swept)
	}
}
