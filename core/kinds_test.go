package core

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// kindsHome: a provider's home of a kitchen with a counter lamp, a dehumidifier (its device class said) and a
// humidifier with none, and a garage with a blind and a garage door; the orders it was given, by entity.
type kindsHome struct {
	mu   sync.Mutex
	sent []string
	core *Core // its states read back into her world a moment after an order, as Home Assistant reports them
}

func (h *kindsHome) Discovered(context.Context, bool) []*semhome.Discovered {
	onoff := map[string]map[string]string{"power": {"off": "off", "*": "on"}}
	openshut := map[string]map[string]string{"motion": {"open": "open", "closed": "shut"}}
	power, motion := []string{"power"}, []string{"motion"}
	return []*semhome.Discovered{{Source: "rig", Rooms: []semhome.DRoom{{UID: "k1", Name: "Kitchen"}, {UID: "g1", Name: "Garage"}},
		Devices: []semhome.DDevice{
			{UID: "lamp", Name: "Counter lamp", Room: "k1", Kind: "light", Entity: "light.counter", Can: power, Read: onoff},
			{UID: "dry", Name: "Dryer", Room: "k1", Kind: "dehumidifier", Entity: "humidifier.dryer", Class: "dehumidifier",
				Can: power, Read: onoff},
			{UID: "mist", Name: "Mister", Room: "k1", Kind: "humidifier", Entity: "humidifier.mister", Can: power, Read: onoff},
			{UID: "blind", Name: "Garage blind", Room: "g1", Kind: "shade", Entity: "cover.garage_blind", Class: "blind",
				Can: motion, Read: openshut},
			{UID: "door", Name: "Garage door", Room: "g1", Kind: "door", Entity: "cover.garage_door", Class: "garage",
				Can: motion, Read: openshut},
		}}}
}

func (h *kindsHome) Carry(o semhome.Order) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent = append(h.sent, o.Act+" "+o.Entity)
	state := map[string]string{"turn_on": "on", "turn_off": "off", "open": "open", "shut": "closed"}[o.Act]
	if k := h.core; k != nil && state != "" {
		go func() {
			time.Sleep(100 * time.Millisecond)
			k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: o.Entity, State: state}})
		}()
	}
	return nil
}

func (h *kindsHome) orders() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.sent)
}

// kindsRig: a core over kindsHome, everybody asking as everybody ("": the owner).
func kindsRig(t *testing.T, everybody string) (*Core, *kindsHome) {
	home := &kindsHome{}
	rigConfig = func(c *Config) { c.Discovered, c.Carrier, c.Everybody = home.Discovered, home, everybody }
	t.Cleanup(func() { rigConfig = nil })
	r := newRig(t, tasks.All)
	rigConfig = nil
	home.mu.Lock()
	home.core = r.k
	home.mu.Unlock()
	return r.k, home
}

// THE DEVICES CARD'S DEEDS ARE EACH DEVICE'S KIND'S (s-bc9a6dee, the devices card over kinds): the card's verbs are over
// Home Assistant's kinds (nina-narratives devices/devices/port.llp), each device's kind declared by its label (its
// entity's domain and device class: ha.llp known_as). ON on the dryer alone is begin dehumidifying, never lighting.
// "Everything off in the kitchen" is asked once for each class among its devices: the lamp's end lighting and the
// dryer's end dehumidifying both go, and the reply says each. CONTROL: the mister, a humidifier with no device class,
// has no label, so its kind is never declared: it is not done, never guessed, and it blocks neither of the others.
func TestEverythingOffIsAskedForEachKind(t *testing.T) {
	k, home := kindsRig(t, "")
	for _, e := range []string{"light.counter", "humidifier.dryer", "humidifier.mister"} {
		k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "on"}})
	}
	ctx := context.Background()
	from := k.Log.Last()
	out := k.Call(ctx, "home_devices", map[string]any{"intent": "OFF", "room": "kitchen"})
	t.Logf("%s: %s", out.Status, out.Text)
	if out.Status != "done" || !strings.Contains(out.Text, "(lighting)") || !strings.Contains(out.Text, "(dehumidifying)") {
		t.Errorf("everything off: %s %q, want the lamp's lighting and the dryer's dehumidifying done", out.Status, out.Text)
	}
	if !strings.Contains(out.Text, "Not done") || !strings.Contains(out.Text, "mister") {
		t.Errorf("CONTROL: the mister, of no kind declared, is not said as not done: %q", out.Text)
	}
	sent := home.orders()
	if !slices.Contains(sent, "turn_off light.counter") || !slices.Contains(sent, "turn_off humidifier.dryer") {
		t.Errorf("orders %v, want the lamp and the dryer turned off", sent)
	}
	if slices.Contains(sent, "turn_off humidifier.mister") {
		t.Errorf("CONTROL: the mister was turned off with no kind of its own: %v", sent)
	}
	asked := func(from int64) (deeds []string) { // what her director was asked, in order
		k.Log.Read(ctx, from, func(e nlog.Event) error {
			var c struct{ To, What string }
			if e.Kind == "crossing" && json.Unmarshal(e.Data, &c) == nil && c.To == "director" {
				deeds = append(deeds, strings.Fields(c.What)[0])
			}
			return nil
		})
		return deeds
	}
	if a := asked(from); len(a) != 2 || !slices.Contains(a, "asked(end,lighting)") || !slices.Contains(a, "asked(end,dehumidifying)") {
		t.Errorf("her director was asked %v, want end lighting and end dehumidifying, once each", a)
	}
	from = k.Log.Last()
	out = k.Call(ctx, "home_devices", map[string]any{"intent": "ON", "device": "dryer"})
	if a := asked(from); out.Status != "done" || !slices.Equal(a, []string{"asked(begin,dehumidifying)"}) {
		t.Errorf("on the dryer: %s %q, her director asked %v, want begin dehumidifying (never lighting)", out.Status, out.Text, a)
	}
}

// ONE CLASS REFUSED NEVER BLOCKS ANOTHER: on premises where everybody is a guest, the garage is closed. SHUT on its
// blind is begin shading, a guest's to do; on its garage door it is shut a door, which her rules bar a guest (agency:
// barred(guest, shut)). The blind goes, the door is refused with her reason, and the reply says each. CONTROL: where
// everybody is the owner, both go.
func TestOneRefusedClassDoesNotBlockAnother(t *testing.T) {
	shut := func(everybody string) (metishome.Outcome, []string) {
		k, home := kindsRig(t, everybody)
		for _, e := range []string{"cover.garage_blind", "cover.garage_door"} {
			k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "open"}})
		}
		out := k.Call(context.Background(), "home_devices", map[string]any{"intent": "SHUT", "room": "garage"})
		t.Logf("%q: %s: %s", everybody, out.Status, out.Text)
		return out, home.orders()
	}
	out, sent := shut("guest")
	if out.Status != "done" || !strings.Contains(out.Text, "garage_blind (shading)") || !strings.Contains(out.Text, "Not done") ||
		!strings.Contains(out.Text, "garage_door (door") {
		t.Errorf("a guest shuts the garage: %s %q, want the blind done and the door not, with why", out.Status, out.Text)
	}
	if !slices.Contains(sent, "shut cover.garage_blind") || slices.Contains(sent, "shut cover.garage_door") {
		t.Errorf("a guest's orders %v, want the blind shut and not the door", sent)
	}
	out, sent = shut("")
	if out.Status != "done" || strings.Contains(out.Text, "Not done") || !slices.Contains(sent, "shut cover.garage_door") ||
		!slices.Contains(sent, "shut cover.garage_blind") {
		t.Errorf("CONTROL: the owner shuts the garage: %s %q, orders %v", out.Status, out.Text, sent)
	}
}

// HER OWN DEED IN A ROOM IS ITS CLASS'S DEVICES ONLY (s-bc9a6dee, a wish's lighting after the card went over kinds):
// her begin lighting in the kitchen turns on its lamp, never its dehumidifier; her begin dehumidifying turns on the
// dehumidifier, never the lamp (two unrelated kinds, one card verb ON). CONTROL: her begin heating there reaches no
// device of the kitchen's and is refused, nothing turned on.
func TestHerOwnDeedInARoomIsItsClasssDevicesOnly(t *testing.T) {
	k, home := kindsRig(t, "")
	for _, e := range []string{"light.counter", "humidifier.dryer", "humidifier.mister"} { // everything off
		k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "off"}})
	}
	ctx := metishome.WithRole(context.Background(), FromHer)
	on := func(class string) (metishome.Outcome, []string) {
		was := len(home.orders())
		out := k.Call(forClass(ctx, class), "home_devices", map[string]any{"intent": "ON", "room": "Kitchen"})
		return out, home.orders()[was:]
	}
	if out, sent := on("lighting"); out.Status != "done" || !slices.Equal(sent, []string{"turn_on light.counter"}) {
		t.Errorf("her begin lighting: %s %q, orders %v, want the lamp alone", out.Status, out.Text, sent)
	}
	if out, sent := on("dehumidifying"); out.Status != "done" || !slices.Equal(sent, []string{"turn_on humidifier.dryer"}) {
		t.Errorf("her begin dehumidifying: %s %q, orders %v, want the dryer alone", out.Status, out.Text, sent)
	}
	if out, sent := on("heating"); out.Status != "refused" || len(sent) != 0 {
		t.Errorf("CONTROL: her begin heating in a kitchen with no heater: %s %q, orders %v", out.Status, out.Text, sent)
	}
}
