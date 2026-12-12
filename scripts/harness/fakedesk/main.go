//go:build wasip1

// fakedesk: an invented desk on Nina's module contract (../../../wasmplug/ABI.md), for the harness (office.sh
// DESK=fake): what nina-google-plugin gives her tasks (its tools by their own names, its adapter as it is), with no
// Google account behind it. One person's calendar, task lists, mail and documents, loaded as a world; every call kept;
// a clock of its own, so a world dated in another year can be asked about, and what the world brings while she works
// (a mail, an event) arrives when that clock passes it. For the personal-assistant benchmark's whole-stack layer
// (nina-narratives evaluation/personal-assistant): her task runner, the skill that admits these tools, her gate on
// each deed, and this in the provider's place. README.md has the world's form and its routes. Never a real account;
// for tests only. Built with Go: GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o bin/fakedesk.wasm .
package main

import (
	"strconv"
	"strings"
	"time"
	"unsafe"
)

func main() {}

var (
	in   [4 << 20]byte // a world is loaded through it
	out  [4 << 20]byte
	buf  [1 << 20]byte
	desk = Desk{J: host{}}
	last int64 // her clock at the last tick (unix seconds)
)

func ptr(b []byte) uint32 { return uint32(uintptr(unsafe.Pointer(unsafe.SliceData(b[:1])))) }

func sptr(s string) uint32 {
	if s == "" {
		return 0
	}
	return uint32(uintptr(unsafe.Pointer(unsafe.StringData(s))))
}

func answer(s string) uint64 {
	if len(s) > len(out) {
		return fail("needs " + strconv.Itoa(len(s)) + " bytes")
	}
	return uint64(ptr(out[:]))<<32 | uint64(copy(out[:], s))
}

func fail(why string) uint64 { return 1<<63 | uint64(ptr(out[:]))<<32 | uint64(copy(out[:], why)) }

//go:wasmimport nina json
func hostJSON(docP, docN, pathP, pathN, outP, outCap uint32) int32

//go:wasmimport nina log
func hostLog(p, n uint32)

//go:wasmimport nina tell
func hostTell(actP, actN, argP, argN, outP, outCap uint32) int32

//go:wasmimport nina clock
func hostClock(outP, outCap uint32) int32

// herClock asks her to put her own clock where the desk's is (the plugin action sim_clock: a harness's start with
// -simulated-clock has it, any other refuses), so she lives on the world's day: false when she refused.
func herClock(arg string) bool {
	const act = "sim_clock"
	return hostTell(sptr(act), uint32(len(act)), sptr(arg), uint32(len(arg)), ptr(buf[:]), uint32(len(buf))) >= 0
}

// sync: with her clock set to the world's (desk.Hers), the desk's time is hers, read as the world writes its own
// ("2024-10-15T07:00:00+02:00 Zone": the first nineteen characters, plain).
func sync() {
	if !desk.Hers {
		return
	}
	n := hostClock(ptr(buf[:]), uint32(len(buf)))
	if n < 19 {
		return
	}
	if t, err := time.Parse("2006-01-02T15:04:05", string(buf[:19])); err == nil {
		desk.At(t)
	}
}

func logf(s string) { hostLog(sptr(s), uint32(len(s))) }

// host: the document read through Nina's json facility.
type host struct{}

func (host) Get(doc []byte, path string) (string, bool) {
	if len(doc) == 0 {
		return "", false
	}
	n := hostJSON(ptr(doc), uint32(len(doc)), sptr(path), uint32(len(path)), ptr(buf[:]), uint32(len(buf)))
	if n < 0 {
		return "", false
	}
	return string(buf[:n]), true
}

func (h host) Count(doc []byte, path string) int {
	v, ok := h.Get(doc, path+"#")
	if !ok {
		return 0
	}
	n, _ := strconv.Atoi(v)
	return n
}

//go:wasmexport nina_in
func ninaIn(n uint32) uint32 {
	if int(n) > len(in) {
		return 0
	}
	return ptr(in[:])
}

//go:wasmexport nina_start
func ninaStart() uint64 {
	logf("fakedesk: an invented desk under the Google plugin's tool names; no world yet (POST /ui/world)")
	return answer("")
}

//go:wasmexport nina_tick
func ninaTick(t int64) {
	if t > 1e12 { // milliseconds
		t /= 1000
	}
	if desk.Hers {
		sync()
	} else if last != 0 && t > last {
		desk.Advance((t - last) * desk.Speed)
	}
	last = t
}

//go:wasmimport nina data_set
func hostDataSet(nameP, nameN, inP, inN uint32) int32

// keep writes one of its answers as a file of its data folder: her panel's plugin_call returns no body, so a test
// reads what a route said there (her data folder's plugins-data/google-services/NAME).
func keep(name, text string) bool {
	if text == "" {
		text = "{}"
	}
	return hostDataSet(sptr(name), uint32(len(name)), sptr(text), uint32(len(text))) == 0
}

// Its routes, for a test (her panel's /api/do plugin_call {"plugin": "google-services", "path": "/ui/…", "body"};
// office.sh desk …). Each writes what it says into its data folder, where the test reads it:
//
//	/ui/world  a world: the desk is that world from now, its calls forgotten, its clock at the world's start (said.json)
//	/ui/trace  every call since: [{at, tool, args, ok, said}] (trace.json)
//	/ui/state  the world as it is now (state.json)
//	/ui/clock  {"advance": seconds}: the desk's clock moved on, what was to arrive by then arrived (said.json)
//	/ui/answered  she has answered the person: what the world does after her answer counts from now (said.json)
//	/ui/tool   {"name", "args"}: one of its tools called as her task would, with no model, kept in the trace (said.json)
//
//go:wasmexport nina_ui
func ninaUI(n uint32) uint64 {
	head, body, _ := strings.Cut(string(in[:n]), "\n")
	said := func(file, text string) uint64 {
		if !keep(file, text) {
			return answer("500\n" + file + " not written to its data folder")
		}
		return answer("200\n{}")
	}
	switch head {
	case "POST /ui/world":
		doc := []byte(body) // its own copy: the in-buffer is the next call's
		if err := desk.Load(doc); err != nil {
			return answer("400\n" + err.Error())
		}
		desk.Hers = herClock(`{"at":` + quote(desk.Start.Format(stamp)) + `,"speed":` + strconv.FormatInt(desk.Speed, 10) + `}`)
		whose := "its own clock (hers is the machine's: not a start with -simulated-clock)"
		if desk.Hers {
			whose = "her clock set to it: one clock"
		}
		logf("fakedesk: a world loaded, its clock at " + desk.Now().Format(stamp) + " " + desk.Zone + "; " + whose)
		return said("said.json", `{"now":`+quote(desk.Now().Format(stamp))+`,"her_clock":`+strconv.FormatBool(desk.Hers)+`}`)
	case "POST /ui/trace":
		sync()
		return said("trace.json", desk.Trace())
	case "POST /ui/state":
		if !desk.Loaded {
			return answer("404\nno world")
		}
		sync()
		return said("state.json", desk.State())
	case "POST /ui/clock":
		v, _ := desk.J.Get([]byte(body), "advance")
		s, err := strconv.ParseInt(v, 10, 64)
		if err != nil || s <= 0 || !desk.Loaded {
			return answer("400\nadvance: seconds, with a world loaded")
		}
		if desk.Hers { // her clock moved on, and the desk's with it
			if !herClock(`{"advance":` + strconv.FormatInt(s, 10) + `}`) {
				return answer("500\nher clock did not move")
			}
			sync()
		} else {
			desk.Advance(s)
		}
		return said("said.json", `{"now":`+quote(desk.Now().Format(stamp))+`}`)
	case "POST /ui/answered":
		if !desk.Loaded {
			return answer("404\nno world")
		}
		sync()
		desk.Answer()
		return said("said.json", `{"now":`+quote(desk.Now().Format(stamp))+`}`)
	case "POST /ui/tool":
		doc := []byte(body)
		name, _ := desk.J.Get(doc, "name")
		args, _ := desk.J.Get(doc, "args")
		sync()
		text, err := desk.Tool(name, []byte(args))
		if err != nil {
			return said("said.json", `{"ok":false,"said":`+quote(err.Error())+`}`)
		}
		return said("said.json", `{"ok":true,"said":`+quote(text)+`}`)
	}
	return answer("404\nno route " + head)
}

//go:wasmexport nina_tool
func ninaTool(nlen, alen uint32) uint64 {
	name := string(in[:nlen])
	args := []byte(string(in[nlen : nlen+alen])) // its own copy: the json facility reads it while buf is written
	sync()
	said, err := desk.Tool(name, args)
	if err != nil {
		return fail(err.Error())
	}
	return answer(said)
}
