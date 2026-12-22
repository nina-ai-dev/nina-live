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
	tickAt  int64 // the time its last tick was given (ms)
	saved   int   // config bytes at start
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

//go:wasmimport nina mcp
func hostMCP(reqP, reqN, outP, outCap uint32) int32

//go:wasmimport nina data_get
func hostDataGet(nameP, nameN, outP, outCap uint32) int32

//go:wasmimport nina data_set
func hostDataSet(nameP, nameN, p, n uint32) int32

//go:wasmimport nina http_relay
func hostRelay(fromP, fromN, toP, toN, outP, outCap uint32) int64

//go:wasmimport nina clock
func hostClock(outP, outCap uint32) int32

//go:wasmimport nina log
func hostLog(p, n uint32)

//go:wasmimport nina random
func hostRandom(p, n uint32)

//go:wasmimport nina hkdf_sha256
func hostHKDF(saltP, saltN, ikmP, ikmN, infoP, infoN, outP, outCap uint32) int32

//go:wasmimport nina pbkdf2_sha256
func hostPBKDF2(passP, passN, saltP, saltN, iter, outP, outCap uint32) int32

//go:wasmimport nina aes_gcm_seal_ad
func hostSealAD(keyP, keyN, nonceP, nonceN, inP, inN, adP, adN, outP, outCap uint32) int32

//go:wasmimport nina aes_gcm_open_ad
func hostOpenAD(keyP, keyN, nonceP, nonceN, inP, inN, adP, adN, outP, outCap uint32) int32

//go:wasmimport nina aes_cbc_encrypt
func hostCBCEnc(keyP, keyN, ivP, ivN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina aes_cbc_decrypt
func hostCBCDec(keyP, keyN, ivP, ivN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina aes_ctr
func hostCTR(keyP, keyN, ivP, ivN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina inflate
func hostInflate(inP, inN, outP, outCap uint32) int32

//go:wasmimport nina key_new
func hostKeyNew(nameP, nameN, outP, outCap uint32) int32

//go:wasmimport nina key_public
func hostKeyPublic(nameP, nameN, outP, outCap uint32) int32

//go:wasmimport nina key_del
func hostKeyDel(nameP, nameN uint32) int32

//go:wasmimport nina x25519
func hostX25519(nameP, nameN, peerP, peerN, outP, outCap uint32) int32

//go:wasmimport nina xeddsa_sign
func hostSign(nameP, nameN, msgP, msgN, outP, outCap uint32) int32

//go:wasmimport nina xeddsa_verify
func hostVerify(pubP, pubN, msgP, msgN, sigP, sigN uint32) int32

//go:wasmimport nina kv_get
func hostKVGet(keyP, keyN, outP, outCap uint32) int32

//go:wasmimport nina kv_set
func hostKVSet(keyP, keyN, valP, valN uint32) int32

//go:wasmimport nina kv_del
func hostKVDel(keyP, keyN uint32) int32

//go:wasmimport nina kv_scan
func hostKVScan(preP, preN, fromP, fromN, flags, outP, outCap uint32) int32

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
	// a supervisor's test: its data file "mode" "fail" fails its start; "starts" counts its starts (each generation's)
	mp, mn := str("mode")
	if n := hostDataGet(mp, mn, ptr(scratch[:]), uint32(len(scratch))); n > 0 && string(scratch[:n]) == "fail" {
		return fail("asked to fail its start")
	}
	sp, sn := str("starts")
	k := 0
	if n := hostDataGet(sp, sn, ptr(scratch[:]), uint32(len(scratch))); n > 0 {
		k, _ = strconv.Atoi(string(scratch[:n]))
	}
	starts = k + 1
	b := strconv.AppendInt(scratch[:0], int64(starts), 10)
	hostDataSet(sp, sn, ptr(b), uint32(len(b)))
	return answer(out[:0])
}

var starts int // its start's number (a generation's)

var (
	spun int      // the spin tool's count
	held [][]byte // the grow tool's memory
)

//go:wasmexport nina_tick
func ninaTick(now int64) { ticks++; tickAt = now }

//go:wasmexport nina_tool
func ninaTool(nlen, alen uint32) uint64 {
	name, args := in[:nlen], in[nlen:nlen+alen]
	switch string(name) {
	case "echo":
		return answer(out[:copy(out[:], arg(args, "text"))])
	case "nina_plugin_test": // her Settings' Test: its settings as saved ({"config": {"url"}}), or why not
		u := arg(args, "config.url")
		if len(u) == 0 {
			return fail("no url set")
		}
		o := append(out[:0], "reached "...)
		return answer(append(o, u...))
	case "nina_web_search": // a search plugin's answer, in SearXNG's JSON (app: searchPlugin)
		o := append(out[:0], `{"query":"`...)
		o = append(o, arg(args, "query")...)
		o = append(o, `","results":[{"title":"From the guest","url":"https://guest.example/a","content":"its answer"}]}`...)
		return answer(o)
	case "hello": // which start (generation) answers
		return answer(strconv.AppendInt(append(out[:0], "hello from start "...), int64(starts), 10))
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
	case "tick_at":
		return answer(strconv.AppendInt(out[:0], tickAt, 10))
	case "mallocs":
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return answer(strconv.AppendUint(out[:0], m.Mallocs, 10))
	case "mcp": // a tool on another MCP server: "URL TOOL\nAuthorization: …[\nMcp-Form: stateless]\n\n{args}"
		req := append(append(out[:0], arg(args, "url")...), ' ')
		req = append(req, arg(args, "tool")...)
		req = append(req, "\nAuthorization: Bearer tok"...)
		if string(arg(args, "stateless")) == "true" {
			req = append(req, "\nMcp-Form: stateless"...)
		}
		req = append(append(req, "\n\n"...), `{"q":"x"}`...)
		req = append(in[:0:0], req...)
		n := hostMCP(ptr(req), uint32(len(req)), ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail("mcp: " + string(out[:-n]))
		}
		return answer(out[:n])
	case "data":
		name := append(in[:0:0], arg(args, "name")...)
		if t := arg(args, "text"); t != nil {
			t = append(in[:0:0], t...)
			if n := hostDataSet(ptr(name), uint32(len(name)), ptr(t), uint32(len(t))); n < 0 {
				return fail("data_set: " + string(t[:0]))
			}
		}
		n := hostDataGet(ptr(name), uint32(len(name)), ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail("data_get: " + string(out[:-n]))
		}
		return answer(out[:n])
	case "relay":
		from := append(append(in[:0:0], "GET "...), arg(args, "from")...)
		from = append(from, "\n\n"...)
		to := append(append(in[:0:0], "POST "...), arg(args, "to")...)
		to = append(to, "\nX-Goog-Upload-File-Name: a.jpg\n\n"...)
		r := hostRelay(ptr(from), uint32(len(from)), ptr(to), uint32(len(to)), ptr(out[:]), uint32(len(out)))
		if r < 0 {
			return fail(string(out[:-r]))
		}
		b := strconv.AppendInt(scratch[:0], r>>32, 10)
		b = append(b, ' ')
		return answer(append(b, out[:uint32(r)]...))
	case "clock":
		n := hostClock(ptr(out[:]), uint32(len(out)))
		return answer(out[:n])
	case "sig":
		return sigTool(args)
	case "connect", "events", "count", "close", "send", "node", "proto":
		return sockTool(string(name), args)
	case "pull", "taste", "token": // unify.go
		return unifyTool(string(name), args)
	case "prims", "kats", "pair_hello", "pair_finish", "kv", "keys":
		return wire(string(name), args)
	case "start", "cancel", "ended", "ends", "chat":
		return asyncTool(string(name), args)
	case "spin": // never answers: a plugin host's deadline closes it
		for spun = 0; ; spun++ {
		}
	case "grow": // holds N MiB more (args: N): a host's memory limit faults it
		n := 0
		for _, c := range args {
			n = n*10 + int(c-'0')
		}
		b := make([]byte, n<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		held = append(held, b)
		return answer(append(out[:0], "held"...))
	case "audio":
		return audioTool(args)
	case "audio_events":
		return answer(out[:copy(out[:], audioEvents)])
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
