package wasmplug

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero/api"
)

// The machine she runs on (the maintainer, 2026-12-07): a module has no files of the host (its WASI has no mount), so
// what it may know of the machine is asked here. Read only, and only what is asked: today its temperature, for a
// plugin that tells her world how warm her machine is (a Raspberry Pi in a closed office, a PC).

// hostSys is where the machine's sensors are read (a test's own folder in tests).
var hostSys = "/sys"

// HostZone is one of the machine's temperature sensors.
type HostZone struct {
	Name    string  `json:"name"`
	Celsius float64 `json:"celsius"`
}

// HostTemperature: the machine's sensors, and the warmest of them (celsius). The kernel's thermal zones (a Pi's
// cpu-thermal) and its hardware monitors (a PC's coretemp or k10temp), in millidegrees; a reading outside -40..150 °C is
// no reading.
func HostTemperature(sys string) (warmest float64, zones []HostZone, err error) {
	read := func(p string) string {
		b, _ := os.ReadFile(p)
		return strings.TrimSpace(string(b))
	}
	add := func(name, milli string) {
		v, err := strconv.ParseFloat(milli, 64)
		if err != nil {
			return
		}
		if c := v / 1000; c > -40 && c < 150 {
			zones = append(zones, HostZone{name, math.Round(c*10) / 10})
		}
	}
	tz, _ := filepath.Glob(filepath.Join(sys, "class", "thermal", "thermal_zone*"))
	for _, d := range tz {
		add(firstOf(read(filepath.Join(d, "type")), filepath.Base(d)), read(filepath.Join(d, "temp")))
	}
	hw, _ := filepath.Glob(filepath.Join(sys, "class", "hwmon", "hwmon*", "temp*_input"))
	for _, f := range hw {
		dir, base := filepath.Dir(f), strings.TrimSuffix(filepath.Base(f), "_input")
		name := read(filepath.Join(dir, "name"))
		if l := read(filepath.Join(dir, base+"_label")); l != "" {
			name += " " + l
		}
		add(firstOf(name, base), read(f))
	}
	seen := map[string]int{} // a PC repeats its monitors' names (three dell_smm): each its own
	for i := range zones {
		if seen[zones[i].Name]++; seen[zones[i].Name] > 1 {
			zones[i].Name += " " + strconv.Itoa(seen[zones[i].Name])
		}
	}
	if len(zones) == 0 {
		return 0, nil, errors.New("this machine shows no temperature")
	}
	sort.Slice(zones, func(i, j int) bool { return zones[i].Celsius > zones[j].Celsius })
	return zones[0].Celsius, zones, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fHost: host(query, out) → n. query "temperature": {"celsius": the warmest, "zones": [{name, celsius}]}; "scan TYPE",
// "scanned TYPE": the local network's services of a DNS-SD type (scan.go).
func (p *Plugin) fHost(_ context.Context, m api.Module, st []uint64) {
	q := strings.TrimSpace(string(view(m, st[0], st[1])))
	if strings.HasPrefix(q, "stay running") {
		i32res(st, give(m, st[2], st[3], []byte(p.stayRunning(strings.TrimSpace(strings.TrimPrefix(q, "stay running"))))))
		return
	}
	if strings.HasPrefix(q, "keep running") {
		i32res(st, give(m, st[2], st[3], []byte(p.keepRunning(strings.TrimSpace(strings.TrimPrefix(q, "keep running"))))))
		return
	}
	if q == "camera" || strings.HasPrefix(q, "camera ") { // the device's camera (camera.go)
		b, err := p.camera(strings.TrimSpace(strings.TrimPrefix(q, "camera")))
		if err != nil {
			i32res(st, refuse(m, st[2], st[3], "host: camera: "+err.Error()))
		} else {
			i32res(st, give(m, st[2], st[3], b))
		}
		return
	}
	if b, err, ok := scanQuery(q); ok { // the local network's services of a type (scan.go)
		if err != nil {
			i32res(st, refuse(m, st[2], st[3], err.Error()))
		} else {
			i32res(st, give(m, st[2], st[3], b))
		}
		return
	}
	if q != "temperature" {
		i32res(st, refuse(m, st[2], st[3], "host: it answers temperature, keep running, stay running, scan, scanned, camera"))
		return
	}
	warmest, zones, err := HostTemperature(hostSys)
	if err != nil {
		i32res(st, refuse(m, st[2], st[3], err.Error()))
		return
	}
	b, _ := json.Marshal(map[string]any{"celsius": warmest, "zones": zones})
	i32res(st, give(m, st[2], st[3], b))
}

// KeepRunning keeps the app she runs in running for why until release (nil: nothing to keep, a desktop's process
// runs on). Nina Pocket's is her setup's hold (setup/google.Hold: a foreground service "Nina is setting up", a wake
// lock, at most 15 minutes): Android freezes an app out of sight, and a plugin waiting on the person in another app
// would miss its answer (the maintainer's Pixel, 2026-12-08: WhatsApp's link by code typed in WhatsApp on the same
// phone, Nina frozen meanwhile, the phone's answer never read).
var KeepRunning func(why string) (release func())

// keepRunning is host("keep running WHY") (held until "keep running off", or its plugin closed; one hold per plugin)
// and host("keep running off"): "held", "released", or "not needed here".
func (p *Plugin) keepRunning(why string) string {
	if why == "off" {
		if p.keep != nil {
			p.keep()
			p.keep = nil
		}
		return "released"
	}
	if KeepRunning == nil {
		return "not needed here"
	}
	if p.keep == nil {
		if why == "" {
			why = p.c.Name
		}
		p.keep = KeepRunning(why)
	}
	return "held"
}

// StayRunning keeps the app she runs in running, with no time limit, for as long as a plugin's channel is linked
// (nil: nothing to keep, a desktop). Nina Pocket's: a foreground service "Nina is online" (OnlineService, type
// remoteMessaging) while any plugin holds it (the maintainer's Pixel, 2026-12-08: WhatsApp linked, Nina frozen within
// seconds of leaving her screen, the connection cut, nothing received until she was opened again).
var StayRunning func(on bool, why string)

var stay = struct {
	sync.Mutex
	by map[*Plugin]string
}{by: map[*Plugin]string{}}

// stayRunning is host("stay running WHY") (held until "stay running off" or its plugin closed) and
// host("stay running off"): "online", "released", or "not needed here".
func (p *Plugin) stayRunning(why string) string {
	if StayRunning == nil {
		return "not needed here"
	}
	stay.Lock()
	defer stay.Unlock()
	if why == "off" {
		if _, ok := stay.by[p]; ok {
			delete(stay.by, p)
			stayTell()
		}
		return "released"
	}
	if why == "" {
		why = p.c.Name
	}
	if stay.by[p] != why {
		stay.by[p] = why
		stayTell()
	}
	return "online"
}

func (p *Plugin) stayOff() {
	if StayRunning == nil {
		return
	}
	stay.Lock()
	defer stay.Unlock()
	if _, ok := stay.by[p]; ok {
		delete(stay.by, p)
		stayTell()
	}
}

// stayTell tells the app what holds it online ("WhatsApp", "WhatsApp, Telegram"), or off when nothing does.
func stayTell() {
	var whys []string
	for _, w := range stay.by {
		whys = append(whys, w)
	}
	sort.Strings(whys)
	StayRunning(len(whys) > 0, strings.Join(whys, ", "))
}
