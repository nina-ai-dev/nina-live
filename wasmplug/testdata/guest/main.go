// A test plugin on Nina's contract (../../ABI.md): every facility, and its own allocation count (mallocs), so a test
// can see that a call between them allocates nothing on its side either.
package main

import (
	"encoding/hex"
	"runtime"
	"strconv"
	"unsafe"
)

var (
	in      [64 << 10]byte // Nina writes a request here (nina_in)
	out     [64 << 10]byte // an answer
	scratch [64 << 10]byte // a facility's output
	ticks   int64
	saved   int // config bytes at start
)

func ptr(b []byte) uint32 { return uint32(uintptr(unsafe.Pointer(unsafe.SliceData(b)))) }

func answer(b []byte) uint64 { return uint64(ptr(b))<<32 | uint64(len(b)) }

func fail(why string) uint64 { n := copy(out[:], why); return 1<<63 | answer(out[:n]) }

//go:wasmimport nina http
func hostHTTP(reqP, reqN, outP, outCap uint32) int64

//go:wasmimport nina json
func hostJSON(docP, docN, pathP, pathN, outP, outCap uint32) int32

//go:wasmimport nina config_get
func hostConfigGet(outP, outCap uint32) int32

//go:wasmimport nina config_set
func hostConfigSet(p, n uint32) int32

//go:wasmimport nina tell
func hostTell(actP, actN, argP, argN, outP, outCap uint32) int32

//go:wasmimport nina hmac_sha256
func hostHMAC(keyP, keyN, inP, inN, outP uint32)

//go:wasmimport nina aes_gcm_seal
func hostSeal(keyP, keyN, nonceP, nonceN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina aes_gcm_open
func hostOpen(keyP, keyN, nonceP, nonceN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina qr
func hostQR(p, n, outP, outCap uint32) int32

//go:wasmimport nina log
func hostLog(p, n uint32)

func str(s string) (uint32, uint32) {
	return uint32(uintptr(unsafe.Pointer(unsafe.StringData(s)))), uint32(len(s))
}

// arg is the arguments' value at path, in scratch.
func arg(args []byte, path string) []byte {
	pp, pn := str(path)
	n := hostJSON(ptr(args), uint32(len(args)), pp, pn, ptr(scratch[:]), uint32(len(scratch)))
	if n < 0 {
		return nil
	}
	return scratch[:n]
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
	saved = int(hostConfigGet(ptr(scratch[:]), uint32(len(scratch))))
	return answer(out[:0])
}

//go:wasmexport nina_tick
func ninaTick(now int64) { ticks++ }

//go:wasmexport nina_tool
func ninaTool(nlen, alen uint32) uint64 {
	name, args := in[:nlen], in[nlen:nlen+alen]
	switch string(name) {
	case "echo":
		return answer(out[:copy(out[:], arg(args, "text"))])
	case "fetch":
		u := arg(args, "url")
		req := append(append(out[:0], "GET "...), u...)
		req = append(req, "\nX-From: the guest\n\n"...)
		r := hostHTTP(ptr(req), uint32(len(req)), ptr(scratch[:]), uint32(len(scratch)))
		if r < 0 {
			return fail("fetch: " + string(scratch[:-r]))
		}
		b := strconv.AppendInt(out[:0], r>>32, 10)
		b = append(b, ' ')
		return answer(append(b, scratch[:uint32(r)]...))
	case "save":
		t := arg(args, "text")
		if hostConfigSet(ptr(t), uint32(len(t))) != 0 {
			return fail("not saved")
		}
		return answer(out[:copy(out[:], "saved")])
	case "saved":
		return answer(strconv.AppendInt(out[:0], int64(saved), 10))
	case "tell":
		a, x := str("observe")
		g, gn := str(`{"key":"guest","line":"the guest is here"}`)
		if n := hostTell(a, x, g, gn, ptr(scratch[:]), uint32(len(scratch))); n < 0 {
			return fail("tell: " + string(scratch[:-n]))
		}
		return answer(out[:copy(out[:], "told")])
	case "hmac":
		k, kn := str("key")
		m, mn := str("The quick brown fox jumps over the lazy dog")
		hostHMAC(k, kn, m, mn, ptr(scratch[:]))
		return answer(hex.AppendEncode(out[:0], scratch[:32]))
	case "aes":
		k, kn := str("0123456789abcdef")
		nc, nn := str("twelve bytes")
		t := arg(args, "text")
		t = append(in[:0:0], t...) // its own copy: scratch is the output
		n := hostSeal(k, kn, nc, nn, ptr(t), uint32(len(t)), ptr(scratch[:]), uint32(len(scratch)))
		if n < 0 {
			return fail("seal")
		}
		m := hostOpen(k, kn, nc, nn, ptr(scratch[:]), uint32(n), ptr(out[:]), uint32(len(out)))
		if m < 0 {
			return fail("open")
		}
		return answer(out[:m])
	case "qr":
		t, tn := str("hello")
		n := hostQR(t, tn, ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail("qr")
		}
		return answer(out[:22]) // "data:image/png;base64,"
	case "ticks":
		return answer(strconv.AppendInt(out[:0], ticks, 10))
	case "mallocs":
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return answer(strconv.AppendUint(out[:0], m.Mallocs, 10))
	case "log":
		l, ln := str("a line from the guest")
		hostLog(l, ln)
		return answer(out[:0])
	}
	return fail("no tool " + string(name))
}

//go:wasmexport nina_ui
func ninaUI(n uint32) uint64 {
	line := in[:n]
	for i, c := range line {
		if c == '\n' {
			line = line[:i]
			break
		}
	}
	b := append(out[:0], "200\n{\"got\":\""...)
	b = append(b, line...)
	return answer(append(b, "\"}"...))
}

func main() {}
