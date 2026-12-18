//go:build wasip1

// faketravel: an invented travel provider on Nina's module contract (../../../wasmplug/ABI.md), for the harness
// (office.sh TRAVEL=fake): what nina-travel-plugin gives her, with nothing behind it. Two stops (Altstadt Hbf, Neustadt)
// and one train between them, leaving about 11 minutes after it is first asked for. Its adapter (ontology.yaml) is
// travel's, watch: section and all, so she may hold the journey (nina-live held/). Read again as held, the train runs
// the first time and is cancelled from the second read on: the disruption her rules are told of, as Transitous's
// would be. Built with Go: GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o bin/faketravel.wasm .
package main

import (
	"strconv"
	"unsafe"
)

func main() {}

var (
	in  [16 << 10]byte
	out [16 << 10]byte
	buf [4 << 10]byte

	now    int64 // her clock, from her ticks (unix seconds)
	leaves int64 // the train's planned leaving, fixed when first asked
	reads  int   // the held reads (asked with trips)
)

const (
	source    = "Transitous (invented: the harness's faketravel)"
	cancelled = "RE 5 from Altstadt Hbf is cancelled"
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

//go:wasmimport nina log
func hostLog(p, n uint32)

func logf(s string) { hostLog(sptr(s), uint32(len(s))) }

// arg: an argument of a tool's JSON, a string unquoted, anything else its JSON ("" when missing).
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

func two(n int64) string {
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// utc: unix seconds as RFC 3339 in UTC (no time package in a module).
func utc(t int64) string {
	days, s := t/86400, t%86400
	z := days + 719468 // civil from days (H. Hinnant)
	era := z / 146097
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1
	m := mp + 3
	if m > 12 {
		m -= 12
	}
	if m <= 2 {
		y++
	}
	return strconv.FormatInt(y, 10) + "-" + two(m) + "-" + two(d) + "T" + two(s/3600) + ":" + two(s%3600/60) + ":" + two(s%60) + "Z"
}

func q(s string) string { return strconv.Quote(s) }

//go:wasmexport nina_in
func ninaIn(n uint32) uint32 {
	if int(n) > len(in) {
		return 0
	}
	return ptr(in[:])
}

//go:wasmexport nina_start
func ninaStart() uint64 {
	logf("faketravel: an invented train, Altstadt Hbf to Neustadt (cancelled once held and read again)")
	return answer("")
}

//go:wasmexport nina_tick
func ninaTick(t int64) {
	if t > 1e12 { // milliseconds
		t /= 1000
	}
	now = t
}

//go:wasmexport nina_ui
func ninaUI(n uint32) uint64 { return answer("404\nno card") }

//go:wasmexport nina_tool
func ninaTool(nlen, alen uint32) uint64 {
	name, args := string(in[:nlen]), in[nlen:nlen+alen]
	switch name {
	case "travel_stops":
		return answer(`{"stops":[{"id":"s1","name":"Altstadt Hbf","in":"Altstadt","country":"DE","tz":"Europe/Berlin","means":["train"]},` +
			`{"id":"s2","name":"Neustadt","in":"Neustadt","country":"DE","tz":"Europe/Berlin","means":["train"]}],"source":` + q(source) + `}`)
	case "travel_journeys":
		if leaves == 0 {
			leaves = (now/60 + 11) * 60
		}
		held := arg(args, "trips") != ""
		disrupted := false
		if held {
			reads++
			disrupted = reads > 1
			logf("faketravel: held read " + strconv.Itoa(reads) + ", disrupted " + strconv.FormatBool(disrupted))
		}
		dep, arr := utc(leaves), utc(leaves+40*60)
		dis := ""
		if disrupted {
			dis = cancelled
		}
		j := `{"departs":` + q(dep) + `,"arrives":` + q(arr) + `,"planned":` + q(dep) + `,"minutes":40,"changes":0,"disrupted":` +
			strconv.FormatBool(disrupted) + `,"disruption":` + q(dis) + `,"legs":[{"means":"train","line":"RE 5","direction":"Neustadt",` +
			`"carrier":"Invented Rail","trip":"t1","from":"Altstadt Hbf","to":"Neustadt","departs":` + q(dep) + `,"arrives":` + q(arr) +
			`,"delay_minutes":0,"cancelled":` + strconv.FormatBool(disrupted) + `}]}`
		h := `{"runs":` + strconv.FormatBool(!disrupted) + `,"disrupted":` + strconv.FormatBool(disrupted) + `,"disruption":` + q(dis) +
			`,"arrives":` + q(arr) + `,"changes":[]}`
		return answer(`{"journeys":[` + j + `],"held":` + h + `,"times":"UTC","source":` + q(source) + `}`)
	case "travel_departures": // its one train (t1), from Altstadt Hbf, as its journeys give it: the same world asked
		// another way (the release check's P5, 2026-12-18: "the next train" read here found none)
		if leaves == 0 {
			leaves = (now/60 + 11) * 60
		}
		dep := utc(leaves)
		return answer(`{"departures":[{"means":"train","line":"RE 5","direction":"Neustadt","carrier":"Invented Rail","planned":` + q(dep) +
			`,"expected":` + q(dep) + `,"platform":"2","delay_minutes":0,"cancelled":false}],"stop":"Altstadt Hbf","times":"UTC","source":` + q(source) + `}`)
	}
	return fail("no tool " + name)
}
