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
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/nina-ai-dev/nina-live/homedomain"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// kindsHome: a provider's home of a kitchen with a counter lamp, a dehumidifier (its device class said) and a
// humidifier with none, and a garage with a blind and a garage door; the orders it was given, by entity.
type kindsHome struct {
	mu    sync.Mutex
	sent  []string
	extra []semhome.DDevice // more of the home's things (a window's contact)
	core  *Core             // its states read back into her world a moment after an order, as Home Assistant reports them
}

func (h *kindsHome) Discovered(context.Context, bool) []*semhome.Discovered {
	onoff := map[string]map[string]string{"power": {"off": "off", "*": "on"}}
	openshut := map[string]map[string]string{"motion": {"open": "open", "closed": "shut"}}
	power, motion := []string{"power"}, []string{"motion"}
	d := []*semhome.Discovered{{Source: "rig", Rooms: []semhome.DRoom{{UID: "k1", Name: "Kitchen"}, {UID: "g1", Name: "Garage"}},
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
	d[0].Devices = append(d[0].Devices, h.extra...)
	return d
}

// kitchenWindow: the kitchen window's contact, a binary_sensor of device class window: on while it is open. As
// nina-ha-plugin's discovery gives it: a reading only (no capability, no mode).
var kitchenWindow = semhome.DDevice{UID: "win", Name: "Kitchen window", Room: "k1", Kind: "sensor", Entity: "binary_sensor.kitchen_window",
	Class: "window", Read: map[string]map[string]string{"window_open": {"on": "on", "off": "off"}}}

func (h *kindsHome) Carry(o semhome.Order) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent = append(h.sent, o.Act+" "+o.Entity)
	state := map[string]string{"turn_on": "on", "turn_off": "off", "open": "open", "shut": "closed"}[o.Act]
	if k := h.core; k != nil && state != "" {
		go func() {
			time.Sleep(100 * time.Millisecond)
			k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: o.Entity, State: state}}))
		}()
	}
	return nil
}

func (h *kindsHome) orders() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.sent)
}

// kindsRig: a core over kindsHome (and EXTRA things of it), everybody asking as everybody ("": the owner).
func kindsRig(t *testing.T, everybody string, extra ...semhome.DDevice) (*Core, *kindsHome) {
	home := &kindsHome{extra: extra}
	rigConfig = func(c *Config) { c.Discovered, c.Carrier = homedomain.Discovering(home.Discovered), home }
	t.Cleanup(func() { rigConfig = nil })
	r := newRig(t, tasks.All)
	rigConfig = nil
	r.k.speaker = everybody
	home.mu.Lock()
	home.core = r.k
	home.mu.Unlock()
	return r.k, home
}

// THE DEVICES CARD'S DEEDS ARE EACH DEVICE'S KIND'S (s-bc9a6dee, the devices card over kinds): the card's verbs are over
// Home Assistant's kinds (nina-narratives devices/devices/port.llp), each device's kind declared by its label (its
// entity's domain and device class: ha.llp known_as). ON on the dryer alone is begin dehumidifying, never lighting.
// "Everything off in the kitchen" is one question to her rules (abstract rooms: asked_all over function, the class
// above both, and her sweep asks each kind that goes on there): the lamp's end lighting and the dryer's end
// dehumidifying both go, each device's call on its pass with no second question, and the reply says each. CONTROL: the
// mister, a humidifier with no device class, has no label, so its kind is never declared: it is not done, never
// guessed, and it blocks neither of the others.
func TestEverythingOffIsAskedForEachKind(t *testing.T) {
	k, home := kindsRig(t, "")
	for _, e := range []string{"light.counter", "humidifier.dryer", "humidifier.mister"} {
		k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "on"}}))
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
				for _, a := range strings.Fields(c.What) {
					if strings.HasPrefix(a, "asked") {
						deeds = append(deeds, a)
					}
				}
			}
			return nil
		})
		return deeds
	}
	if a := asked(from); !slices.Equal(a, []string{"asked_all(end,function,here)"}) {
		t.Errorf("her director was asked %v, want everything function there, once", a)
	}
	from = k.Log.Last()
	out = k.Call(ctx, "home_devices", map[string]any{"intent": "ON", "device": "dryer"})
	if a := asked(from); out.Status != "done" || !slices.Equal(a, []string{"asked(begin,dehumidifying)"}) {
		t.Errorf("on the dryer: %s %q, her director asked %v, want begin dehumidifying (never lighting)", out.Status, out.Text, a)
	}
}

// EVERYTHING OFF ASKS ONLY WHAT GOES ON (abstract rooms: the world's family going_on | still): the lamp is off and the
// dryer on. "Everything off in the kitchen" is one question; her sweep asks the dryer's end dehumidifying, which goes,
// and not the lamp's: nothing of lighting goes on there, and the reply says so. Only the dryer is ordered off. CONTROL:
// with the lamp on as well, both go (TestEverythingOffIsAskedForEachKind).
func TestEverythingOffAsksOnlyWhatGoesOn(t *testing.T) {
	k, home := kindsRig(t, "")
	k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "light.counter", State: "off"}}))
	k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "humidifier.dryer", State: "on"}}))
	out := k.Call(context.Background(), "home_devices", map[string]any{"intent": "OFF", "room": "kitchen"})
	t.Logf("%s: %s", out.Status, out.Text)
	if out.Status != "done" || !strings.Contains(out.Text, "kitchen_dryer (dehumidifying)") ||
		!strings.Contains(out.Text, "kitchen_counter_lamp (lighting: Not asked") {
		t.Errorf("everything off, the lamp off already: %s %q, want the dryer done and the lamp not asked", out.Status, out.Text)
	}
	if sent := home.orders(); !slices.Equal(sent, []string{"turn_off humidifier.dryer"}) {
		t.Errorf("orders %v, want only the dryer turned off", sent)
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
			k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "open"}}))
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
		k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "off"}}))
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

// HER BEGIN OF AIRING IN A ROOM WITH NO FAN IS PROPOSED (nina-controller, s-bc9a6dee: not going on is a fact of the
// place, device or not): the kitchen has no fan, so the world says still(airing, here) there, and her own idea to begin
// the airing is proposed (the carriers decide: one that asks the person to open a window, or none, and her rules say
// it is unreachable). CONTROL: the kitchen window's contact reads open; it signs airing (the devices port: signs), so
// the airing goes on there, and no begin follows.
func TestHerBeginOfAiringInARoomWithNoFanIsProposed(t *testing.T) {
	k, _ := kindsRig(t, "", kitchenWindow)
	k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "binary_sensor.kitchen_window", State: "off"}}))
	kitchen := ""
	homeOf(k.World).W.Lock()
	for id, e := range homeOf(k.World).W.Entries {
		if e.Name == "Kitchen" && e.Kind == sw.KPlace {
			kitchen = id
		}
	}
	homeOf(k.World).W.Unlock()
	idea := func() (out []string) {
		var err error
		k.Home.Hold(func() { out, err = k.gate.L.Consider(ontolink.Frame{"room": kitchen}, "idea(begin,airing)") })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := idea(); !slices.Contains(out, "propose(begin,airing)") || !slices.Contains(out, "still(airing,here)") {
		t.Errorf("her idea to begin the airing in the kitchen (%s), with no fan: %v, want it proposed, the airing still", kitchen, out)
	}
	k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "binary_sensor.kitchen_window", State: "on"}}))
	if out := idea(); slices.Contains(out, "propose(begin,airing)") || !slices.Contains(out, "going_on(airing,here)") {
		t.Errorf("CONTROL: the kitchen window open: %v, want the airing going on and nothing proposed", out)
	}
}

// A VENTILATION UNIT KEEPS ITS AIRING AND ITS HEATING (the home map's unit: a recuperator by its label, air port
// known_as; its heater a sensor that signs heating): in the bedroom (r1, as a question's frame names it), with the
// unit stopped and its heater off, both are still; the unit running is airing going on; its heater on is heating going
// on. CONTROL: the living room's unit (r2) is not the bedroom's.
func TestAVentilationUnitKeepsItsAiringAndItsHeating(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	rows := func(room string) map[string]bool {
		out := map[string]bool{}
		for _, g := range r.k.goingRows(ontolink.Frame{"room": room}) {
			if g.Class == "airing" || g.Class == "heating" {
				out[g.Class] = g.On
			}
		}
		return out
	}
	state := func(e, s string) {
		r.k.World.Apply(hev(semhome.Event{At: r.k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: s}}))
	}
	if got := rows("r1"); len(got) != 2 || got["airing"] || got["heating"] {
		t.Errorf("the bedroom's unit stopped, its heater off: %v, want both still", got)
	}
	for _, f := range []string{"supply", "extract"} {
		state("fan.bedroom_badriom_"+f+"_fan", "on")
	}
	if got := rows("r1"); !got["airing"] || got["heating"] {
		t.Errorf("the bedroom's unit running: %v, want airing going on, heating still", got)
	}
	state("switch.bedroom_badriom_heater", "on")
	if got := rows("r1"); !got["airing"] || !got["heating"] {
		t.Errorf("its heater on: %v, want both going on", got)
	}
	if got := rows("r2"); got["airing"] || got["heating"] {
		t.Errorf("CONTROL: the living room's unit is not the bedroom's: %v", got)
	}
}

// boiler: a water heater (ha.llp known_as water_heater), whose temperature is set like a thermostat's.
var boiler = semhome.DDevice{UID: "boil", Name: "Boiler", Room: "k1", Kind: "water_heater", Entity: "water_heater.boiler",
	Can: []string{"power", "level"}, Read: map[string]map[string]string{"power": {"off": "off", "*": "on"}},
	Levels: map[string]semhome.Bounds{"temperature": {Min: &boilerMin, Max: &boilerMax}}}

var boilerMin, boilerMax = 30.0, 75.0

// A PERSON'S VERB IS NEVER HERS (the Fire, 2026-12-16: her acting task for "make it warmer", the comfort card having
// refused it twice, set the living room's thermostat from 83 to 85 through the devices card). The devices card's
// port says SET is a person's verb (persons(set)): her own call of it, as her acting task's, is declined by her link
// (metis-runtime ontolink: Her) before any deed is asked, and the boiler is sent nothing. Before the link knew it,
// her task's SET reached the boiler (orders [set water_heater.boiler]). CONTROLS: the person's own SET on the same
// boiler goes (the refusal is the verb's, not the device's); ON, a verb that is hers too, still turns the lamp on
// for her task.
func TestAPersonsVerbIsNeverHers(t *testing.T) {
	set := map[string]any{"intent": "SET", "device": "Boiler", "what": "temperature", "value": "60"}
	k, home := kindsRig(t, "", boiler)
	for _, e := range []string{"light.counter", "water_heater.boiler"} {
		k.World.Apply(hev(semhome.Event{At: k.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: e, State: "off"}}))
	}
	out := k.Call(metishome.WithRole(context.Background(), FromHerTask), "home_devices", set)
	t.Logf("her task's SET: %s: %s", out.Status, out.Text)
	if out.Status == "done" || len(home.orders()) != 0 {
		t.Fatalf("her task's SET on the boiler went: %s %q, orders %v", out.Status, out.Text, home.orders())
	}
	if !strings.Contains(out.Text, "person") {
		t.Errorf("her task is not told whose verb it is: %q", out.Text)
	}
	out = k.Call(metishome.WithRole(context.Background(), FromHerTask), "home_devices", map[string]any{"intent": "ON", "device": "Counter lamp"})
	if out.Status != "done" || !slices.Equal(home.orders(), []string{"turn_on light.counter"}) {
		t.Errorf("her task's ON on the lamp: %s %q, orders %v", out.Status, out.Text, home.orders())
	}
	k2, home2 := kindsRig(t, "", boiler)
	k2.World.Apply(hev(semhome.Event{At: k2.Cfg.Now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "water_heater.boiler", State: "off"}}))
	out = k2.Call(context.Background(), "home_devices", set)
	t.Logf("the person's SET: %s: %s, orders %v", out.Status, out.Text, home2.orders())
	if out.Status != "done" || !slices.Equal(home2.orders(), []string{"set water_heater.boiler"}) {
		t.Errorf("CONTROL: the person's own SET on the boiler: %s %q, orders %v", out.Status, out.Text, home2.orders())
	}
}
