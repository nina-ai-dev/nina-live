//go:build wasip1

// fakesearch: the search plugin's stand-in on Nina's module contract (../../../wasmplug/ABI.md), for the harness
// (office.sh STORE=1 FAKEWEB=1): nina_web_search asks fakeweb's /search (SearXNG's JSON, invented results) through her
// http facility, as nina-search-plugin asks Google's programmable search. fakeweb's address is built in:
// GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -ldflags "-X main.base=http://127.0.0.1:18895" -o bin/fakesearch.wasm .
package main

import (
	"strconv"
	"unsafe"
)

func main() {}

var base = "http://127.0.0.1:18895" // fakeweb (office.sh FAKEWEB_PORT, set at its build)

var (
	in  [8 << 10]byte
	out [64 << 10]byte
	buf [2 << 10]byte
	req [4 << 10]byte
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

//go:wasmimport nina http
func hostHTTP(reqP, reqN, outP, outCap uint32) uint64

func logf(s string) { hostLog(sptr(s), uint32(len(s))) }

// arg: an argument of a tool's JSON, a string unquoted ("" when missing).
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

// escape: a query's bytes as a URL's query value (unreserved kept, the rest %XX).
func escape(s string) string {
	const hex = "0123456789ABCDEF"
	b := make([]byte, 0, len(s)*3)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b = append(b, c)
		} else {
			b = append(b, '%', hex[c>>4], hex[c&15])
		}
	}
	return string(b)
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
	logf("fakesearch: invented web results from fakeweb at " + base)
	return answer("")
}

//go:wasmexport nina_tick
func ninaTick(t int64) {}

//go:wasmexport nina_ui
func ninaUI(n uint32) uint64 { return answer("404\nno card") }

//go:wasmexport nina_tool
func ninaTool(nlen, alen uint32) uint64 {
	name, args := string(in[:nlen]), in[nlen:nlen+alen]
	if name != "nina_web_search" {
		return fail("no tool " + name)
	}
	q := arg(args, "query")
	if q == "" {
		return fail("a query is needed")
	}
	r := "GET " + base + "/search?format=json&q=" + escape(q) + "\n\n"
	if len(r) > len(req) {
		return fail("the query is too long")
	}
	n := copy(req[:], r)
	got := hostHTTP(ptr(req[:]), uint32(n), ptr(out[:]), uint32(len(out)))
	status, size := got>>32, uint32(got)
	if status != 200 {
		return fail("fakeweb's /search: " + strconv.FormatUint(status, 10) + " " + string(out[:min(size, 200)]))
	}
	return uint64(ptr(out[:]))<<32 | uint64(size)
}
