package main

// Her facilities for the plugins made modules on every machine (s-231fe072, docs/design/plugin-unification.md): a
// pulled socket's exchange inside one call (sock_recv), her taste, a sign-in's access token.

import "strconv"

//go:wasmimport nina sock_recv
func hostSockRecv(id, waitMS, outP, outCap uint32) int64

//go:wasmimport nina taste
func hostTaste(reqP, reqN, outP, outCap uint32) int32

//go:wasmimport nina token
func hostToken(p, n, outP, outCap uint32) int32

// pullRecv is the pulled socket's next event as a line: "KIND bytes", or "fail why".
func pullRecv(id uint32, wait uint32) string {
	r := hostSockRecv(id, wait, ptr(scratch[:]), uint32(len(scratch)))
	if r < 0 {
		return "fail " + string(scratch[:-r])
	}
	return strconv.Itoa(int(r>>32)) + " " + string(scratch[:uint32(r)])
}

func unifyTool(name string, args []byte) uint64 {
	switch name {
	case "pull": // {spec, send, n}: a pulled socket opened, send said once it is open, n events read, closed
		spec := append([]byte{}, arg(args, "spec")...)
		send := append([]byte{}, arg(args, "send")...)
		k, _ := strconv.Atoi(string(arg(args, "n")))
		id := hostSockOpen(ptr(spec), uint32(len(spec)), ptr(out[:]), uint32(len(out)))
		if id < 0 {
			return fail(string(out[:-id]))
		}
		var b []byte
		for i := 0; i < k; i++ {
			l := pullRecv(uint32(id), 2000)
			b = append(append(b, l...), '\n')
			if i == 0 && len(send) > 0 && l[:2] == "1 " {
				hostSockSend(uint32(id), ptr(send), uint32(len(send)))
			}
		}
		hostSockClose(uint32(id))
		b = append(append(b, "after close: "...), pullRecv(uint32(id), 10)...)
		return answer(out[:copy(out[:], b)])
	case "taste": // {req}
		req := append([]byte{}, arg(args, "req")...)
		n := hostTaste(ptr(req), uint32(len(req)), ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail(string(out[:-n]))
		}
		return answer(out[:n])
	case "token": // {spec}
		spec := append([]byte{}, arg(args, "spec")...)
		n := hostToken(ptr(spec), uint32(len(spec)), ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail(string(out[:-n]))
		}
		return answer(out[:n])
	}
	return fail("no tool " + name)
}
