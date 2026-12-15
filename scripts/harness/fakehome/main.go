//go:build wasip1

// fakehome: an invented home provider on Nina's module contract (../../../wasmplug/ABI.md), for the office harness
// (office.sh HOME_PROVIDER=fake): what a Tuya account gives her home, with nothing behind it. A thermometer and a light
// in the studio hall: discovered for her map (nina_home_discover), their states told to her world as a home's are
// (home_event, ha_state), the light turned on and off by her rules (nina_home_do). And a kitchen thermometer whose air
// is damp (78 %): the plan harness's kitchen (office.sh PREMISES=house). A test changes a sensor's reading by its card's
// route (/api/do plugin_call {"plugin":"fakehome","path":"/ui/set","body":{"entity","state"}}; state "" puts it back).
// And its own health, as a plugin's self-check tells it (docs/design/plugin-health.md): POST /ui/health {"link":
// "well|unset|unsigned|unreachable|refused","why","fix"} is told to her as plugin_health, as a lapsed sign-in would be.
// Built with Go:
// GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o bin/fakehome.wasm .
package main

import (
	"os"
	"strconv"
	"unsafe"
)

func main() {}

var (
	in  [16 << 10]byte
	out [16 << 10]byte
	buf [4 << 10]byte

	told     = map[string]string{} // entity → the state last accepted by her world
	set      = map[string]string{} // entity → a reading a test put in its place (POST /ui/set {"entity","state"})
	refused  = map[string]string{} // entity → why her world last refused it (logged once)
	dehumOn  bool                  // the kitchen's dehumidifier (fakehome_dehumidifier)
	dryTo    float64               // the kitchen's humidity walks to this while it runs (config dehumidify_to; 0: it does not)
	dryEvery = 10                  // seconds a point takes (config dehumidify_every): 2 points in 5 s read as a weird reading
	ticks    int
)

// lights: entity → on; the studio light starts off, the kitchen's two on
var lights = map[string]bool{kLight1: true, kLight2: true}

const (
	room        = "studio hall"
	lightEntity = "light.fake_studio_light"
	kLight1     = "light.fake_kitchen_ceiling_light" // the kitchen has two lights: "the kitchen lights" are both (a scene's exception)
	kLight2     = "light.fake_kitchen_counter_light"
	tempEntity  = "sensor.fake_studio_temperature"
	humEntity   = "sensor.fake_studio_humidity"
	kitchen     = "kitchen"
	kTempEntity = "sensor.fake_kitchen_temperature"
	kHumEntity  = "sensor.fake_kitchen_humidity"
)

func ptr(b []byte) uint32 { return uint32(uintptr(unsafe.Pointer(unsafe.SliceData(b[:1])))) }

func sptr(s string) uint32 {
	if s == "" {
		return 0
	}
	return uint32(uintptr(unsafe.Pointer(unsafe.StringData(s))))
}

func answer(s string) uint64 { return uint64(ptr(out[:]))<<32 | uint64(copy(out[:], s)) }

func fail(why string) uint64 { return 1<<63 | answer(why) }

//go:wasmimport nina json
func hostJSON(docP, docN, pathP, pathN, outP, outCap uint32) int32

//go:wasmimport nina tell
func hostTell(actP, actN, argP, argN, outP, outCap uint32) int32

//go:wasmimport nina log
func hostLog(p, n uint32)

func logf(s string) { hostLog(sptr(s), uint32(len(s))) }

// arg: a string argument of a tool's JSON ("" when missing).
func arg(doc []byte, key string) string {
	if len(doc) == 0 {
		return ""
	}
	n := hostJSON(ptr(doc), uint32(len(doc)), sptr(key), uint32(len(key)), ptr(buf[:]), uint32(len(buf)))
	if n < 0 {
		return ""
	}
	return string(buf[:n])
}

// tell: a state to her world; true when she took it (before she wires her home she refuses: told again next tick).
func tell(entity, state, unit, class string) bool {
	a := `{"event":{"kind":"ha_state","ha":{"entity_id":` + strconv.Quote(entity) + `,"state":` + strconv.Quote(state) + `,"attributes":{`
	if unit != "" {
		a += `"unit_of_measurement":` + strconv.Quote(unit) + `,"device_class":` + strconv.Quote(class)
	}
	a += `}}}}`
	act := "home_event"
	n := hostTell(sptr(act), uint32(len(act)), sptr(a), uint32(len(a)), ptr(buf[:]), uint32(len(buf)))
	if n < 0 {
		why := ""
		if m := int(-n); m > 0 && m <= len(buf) {
			why = string(buf[:m])
		}
		if refused[entity] != why { // each new refusal once: a test reads why a reading did not reach her world
			refused[entity] = why
			logf("fakehome: her world refused " + entity + "=" + state + ": " + why)
		}
		return false
	}
	delete(refused, entity)
	logf("fakehome: her world took " + entity + "=" + state) // a test reads when its reading reached her world
	return true
}

func lightState(entity string) string {
	if lights[entity] {
		return "on"
	}
	return "off"
}

// toHome: each state she has not taken yet, or that changed; all again every half hour (her world grows unsure of a
// reading nobody repeats).
func toHome() {
	if ticks%1800 == 0 {
		clear(told)
	}
	for _, s := range [][4]string{{lightEntity, lightState(lightEntity), "", ""}, {kLight1, lightState(kLight1), "", ""}, {kLight2, lightState(kLight2), "", ""}, {tempEntity, "22.5", "°C", "temperature"}, {humEntity, "41", "%", "humidity"},
		{kTempEntity, "23", "°C", "temperature"}, {kHumEntity, "78", "%", "humidity"}} {
		if v, ok := set[s[0]]; ok {
			s[1] = v
		}
		if told[s[0]] == s[1] {
			continue
		}
		if tell(s[0], s[1], s[2], s[3]) {
			told[s[0]] = s[1]
		}
	}
}

//go:wasmexport nina_in
func ninaIn(n uint32) uint32 {
	if int(n) > len(in) {
		return 0
	}
	return ptr(in[:])
}

// startReadings: a test's readings in place of the fixed ones from the start (its config in nina.yaml, e.g.
// config: {kitchen_humidity: "45", studio_temperature: "16"}), so that her world's first belief is the test's: a later
// change far from it is one her world's outlier gate refuses for a while (metis-worlds semworld Gauss.Observe)
func startReadings() {
	cfg := []byte(os.Getenv("NINA_PLUGIN_CONFIG"))
	for key, entity := range map[string]string{"studio_temperature": tempEntity, "studio_humidity": humEntity,
		"kitchen_temperature": kTempEntity, "kitchen_humidity": kHumEntity} {
		if v := arg(cfg, key); v != "" {
			set[entity] = v
			logf("fakehome: " + entity + " starts at " + v)
		}
	}
	if v, err := strconv.ParseFloat(arg(cfg, "dehumidify_to"), 64); err == nil {
		dryTo = v
	}
	if v, err := strconv.Atoi(arg(cfg, "dehumidify_every")); err == nil && v > 0 {
		dryEvery = v
	}
}

// dry: while the dehumidifier runs, the kitchen's humidity walks down to dryTo, a point every dryEvery seconds (a
// sensor's reports)
func dry() {
	if !dehumOn || dryTo <= 0 || ticks%dryEvery != 0 {
		return
	}
	now := 78.0
	if v, ok := set[kHumEntity]; ok {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			now = f
		}
	}
	if now <= dryTo {
		return
	}
	next := now - 1
	if next < dryTo {
		next = dryTo
	}
	set[kHumEntity] = strconv.FormatFloat(next, 'f', 1, 64)
}

//go:wasmexport nina_start
func ninaStart() uint64 {
	logf("fakehome: an invented studio (a thermometer, a light) and a damp kitchen (a thermometer, two lights)")
	startReadings()
	return answer("")
}

//go:wasmexport nina_tick
func ninaTick(now int64) { ticks++; dry(); toHome() }

//go:wasmexport nina_ui
func ninaUI(n uint32) uint64 {
	req := string(in[:n])
	head, body, _ := cut(req, "\n")
	doc := []byte(body)
	if head == "POST /ui/health" { // its own self-check's word, as a test puts it
		link := arg(doc, "link")
		switch link {
		case "well", "unset", "unsigned", "unreachable", "refused":
		default:
			return answer("400\nlink: well, unset, unsigned, unreachable or refused")
		}
		a := `{"link":` + strconv.Quote(link) + `,"why":` + strconv.Quote(arg(doc, "why")) + `,"fix":` + strconv.Quote(arg(doc, "fix")) + `}`
		act := "plugin_health"
		if n := hostTell(sptr(act), uint32(len(act)), sptr(a), uint32(len(a)), ptr(buf[:]), uint32(len(buf))); n < 0 {
			return answer("502\nher refusal")
		}
		logf("fakehome: its link told as " + link)
		return answer("200\n{}")
	}
	if head != "POST /ui/set" {
		return answer("404\nno card (a test's POST /ui/set {\"entity\",\"state\"} or POST /ui/health {\"link\",\"why\",\"fix\"} only)")
	}
	entity, state := arg(doc, "entity"), arg(doc, "state")
	switch entity {
	case tempEntity, humEntity, kTempEntity, kHumEntity:
	default:
		return answer("400\nentity: one of the invented sensors")
	}
	if state == "" {
		delete(set, entity)
	} else {
		set[entity] = state
	}
	logf("fakehome: a test set " + entity + " to " + state)
	delete(told, entity) // told at its next tick
	return answer("200\n{}")
}

func cut(s, sep string) (string, string, bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}

//go:wasmexport nina_tool
func ninaTool(nlen, alen uint32) uint64 {
	name, args := string(in[:nlen]), in[nlen:nlen+alen]
	switch name {
	case "nina_home_discover":
		return answer(`{"devices":[` +
			`{"kind":"light","name":"studio light","room":"` + room + `","entity":"` + lightEntity + `"},` +
			`{"kind":"thermometer","name":"studio","room":"` + room + `","temperature":"` + tempEntity + `","humidity":"` + humEntity + `"},` +
			`{"kind":"thermometer","name":"kitchen","room":"` + kitchen + `","temperature":"` + kTempEntity + `","humidity":"` + kHumEntity + `"},` +
			`{"kind":"light","name":"kitchen ceiling light","room":"` + kitchen + `","entity":"` + kLight1 + `"},` +
			`{"kind":"light","name":"kitchen counter light","room":"` + kitchen + `","entity":"` + kLight2 + `"}` +
			`],"summary":"5 invented devices, 5 with a room"}`)
	case "nina_home_wire":
		clear(told)
		return answer(`{}`)
	case "fakehome_dehumidifier":
		op := arg(args, "action")
		if op != "on" && op != "off" {
			return answer(`{"ok":false,"error":"action: on or off"}`)
		}
		dehumOn = op == "on"
		logf("fakehome: the kitchen's dehumidifier " + op)
		return answer(`{"ok":true,"dehumidifier":"` + op + `"}`)
	case "nina_home_do":
		entity, op := arg(args, "entity"), arg(args, "op")
		if entity != lightEntity && entity != kLight1 && entity != kLight2 || (op != "on" && op != "off") {
			return answer(`{"ok":false}`)
		}
		lights[entity] = op == "on"
		logf("fakehome: her rules turned " + entity + " " + op)
		toHome()
		return answer(`{"ok":true}`)
	}
	return fail("no tool " + name)
}
