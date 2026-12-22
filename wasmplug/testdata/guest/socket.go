package main

// A socket as a channel module drives it (../../socket.go): it opens one with Noise and the binary node codec, wraps
// the handshake's messages in their protobuf (by hand: three tiny messages), checks nothing of the server's
// certificate (a test's), and once the channel is open waits for the server's first node (a login's first event)
// before it asks for anything: then it asks for a pairing code.

import (
	"bytes"
	"strconv"
)

//go:wasmimport nina sock_open
func hostSockOpen(specP, specN, outP, outCap uint32) int32

//go:wasmimport nina sock_send
func hostSockSend(id, p, n uint32) int32

//go:wasmimport nina sock_close
func hostSockClose(id uint32) int32

//go:wasmimport nina noise_hello
func hostNoiseHello(id, p, n, outP, outCap uint32) int32

//go:wasmimport nina noise_finish
func hostNoiseFinish(id, p, n, outP, outCap uint32) int32

//go:wasmimport nina node_decode
func hostNodeDecode(cP, cN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina node_encode
func hostNodeEncode(cP, cN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina proto_schema
func hostProtoSchema(p, n, outP, outCap uint32) int32

//go:wasmimport nina proto_decode
func hostProtoDecode(tP, tN, inP, inN, outP, outCap uint32) int32

//go:wasmimport nina proto_encode
func hostProtoEncode(tP, tN, inP, inN, outP, outCap uint32) int32

var (
	sockID   uint32
	stage    int // 0 the handshake; 1 open; 2 counting frames only
	frames   int
	events   []byte // its events, a line each
	hsBuf    [4096]byte
	hsOut    [4096]byte
	answered [64]byte
	schema   [256 << 10]byte
)

const pairRequest = `{"tag":"iq","attrs":{"to":"@s.whatsapp.net","type":"set","id":"2","xmlns":"md"},"content":[` +
	`{"tag":"link_code_companion_reg","attrs":{"jid":"4915100000000@s.whatsapp.net","stage":"companion_hello"}}]}`

func event(kind string, b []byte) {
	if len(events) > 16<<10 {
		return
	}
	events = append(append(append(events, kind...), ' '), b...)
	events = append(events, '\n')
}

func varint(b []byte, n int) []byte {
	for n >= 0x80 {
		b = append(b, byte(n)|0x80)
		n >>= 7
	}
	return append(b, byte(n))
}

func field(b []byte, tag byte, v []byte) []byte { return append(varint(append(b, tag), len(v)), v...) }

// fields reads a message's length-delimited fields: f(number, value).
func fields(b []byte, f func(int, []byte)) {
	for i := 0; i < len(b); {
		tag := int(b[i])
		i++
		n, s := 0, 0
		for i < len(b) {
			c := b[i]
			i++
			n |= int(c&0x7f) << s
			s += 7
			if c < 0x80 {
				break
			}
		}
		if tag&7 != 2 || i+n > len(b) {
			return
		}
		f(tag>>3, b[i:i+n])
		i += n
	}
}

//go:wasmexport nina_recv
func ninaRecv(id, kind, n uint32) uint64 {
	p := in[:n]
	if kind == 7 { // an audio event (audio.go)
		return audioEvent(p)
	}
	if kind >= 5 || isReq(id) { // an http_start request's end (async.go)
		return reqEvent(id, kind, p)
	}
	switch {
	case kind == 1: // open: our ephemeral key; the client hello, sent at once as the answer
		event("open", nil)
		inner := field(hsOut[:0], 0x0a, p)
		return answer(field(answered[:0], 0x12, inner))
	case kind == 2 && stage == 0: // the server hello
		var e, s, pl []byte
		fields(p, func(num int, v []byte) {
			if num == 3 {
				fields(v, func(k int, w []byte) {
					switch k {
					case 1:
						e = w
					case 2:
						s = w
					case 3:
						pl = w
					}
				})
			}
		})
		hello := append(append(append(hsBuf[:0], e...), s...), pl...)
		k := hostNoiseHello(id, ptr(hello), uint32(len(hello)), ptr(hsOut[:]), uint32(len(hsOut)))
		if k < 0 {
			event("hello-failed", hsOut[:-k])
			return answer(out[:0])
		}
		event("hello", hsOut[32:k])
		cp := "its client payload"
		pp, pn := str(cp)
		k = hostNoiseFinish(id, pp, pn, ptr(hsOut[:]), uint32(len(hsOut)))
		if k < 0 {
			event("finish-failed", hsOut[:-k])
			return answer(out[:0])
		}
		inner := field(field(hsBuf[:0], 0x0a, hsOut[:48]), 0x12, hsOut[48:k])
		msg := field(scratch[:0], 0x22, inner)
		hostSockSend(id, ptr(msg), uint32(len(msg)))
		stage = 1
	case kind == 2 && stage == 2:
		frames++
	case kind == 2:
		event("frame", p)
		if bytes.Contains(p, []byte(`"pair-device"`)) {
			rp, rn := str(pairRequest)
			event("sent", strconv.AppendInt(nil, int64(hostSockSend(id, rp, rn)), 10))
		}
	case kind == 3:
		event("closed", p)
	case kind == 4:
		event("refused", p)
	}
	return answer(out[:0])
}

func sockTool(name string, args []byte) uint64 {
	switch name {
	case "connect":
		spec := append([]byte{}, arg(args, "spec")...)
		n := hostSockOpen(ptr(spec), uint32(len(spec)), ptr(out[:]), uint32(len(out)))
		if n < 0 {
			return fail(string(out[:-n]))
		}
		sockID, stage, frames, events = uint32(n), 0, 0, events[:0]
		return answer(strconv.AppendInt(out[:0], int64(n), 10))
	case "events":
		return answer(append(out[:0], events...))
	case "count": // from now on frames are counted only (the allocation test)
		stage = 2
		return answer(strconv.AppendInt(out[:0], int64(frames), 10))
	case "close":
		return answer(strconv.AppendInt(out[:0], int64(hostSockClose(sockID)), 10))
	case "send":
		doc := append([]byte{}, arg(args, "node")...)
		return answer(strconv.AppendInt(out[:0], int64(hostSockSend(sockID, ptr(doc), uint32(len(doc)))), 10))
	case "node": // a node's JSON through the codec and back: wa-binary's hex, and the JSON again
		doc := append([]byte{}, arg(args, "node")...)
		cp, cn := str("wa-binary")
		n := hostNodeEncode(cp, cn, ptr(doc), uint32(len(doc)), ptr(hsBuf[:]), uint32(len(hsBuf)))
		if n < 0 {
			return fail(string(hsBuf[:-n]))
		}
		o := hx(out[:0], hsBuf[:n])
		m := hostNodeDecode(cp, cn, ptr(hsBuf[:]), uint32(n), ptr(hsOut[:]), uint32(len(hsOut)))
		if m < 0 {
			return fail(string(hsOut[:-m]))
		}
		return answer(append(append(o, ' '), hsOut[:m]...))
	case "proto": // its schema from its data folder; a message's hex as JSON and back
		fp, fn := str("schema.fdset")
		n := hostDataGet(fp, fn, ptr(schema[:]), uint32(len(schema)))
		if n < 0 {
			return fail("data_get")
		}
		k := hostProtoSchema(ptr(schema[:]), uint32(n), ptr(hsOut[:]), uint32(len(hsOut)))
		if k < 0 {
			return fail(string(hsOut[:-k]))
		}
		typ := string(append([]byte{}, arg(args, "type")...))
		msg := fromHex(args, "hex")
		tp, tn := str(typ)
		j := hostProtoDecode(tp, tn, ptr(msg), uint32(len(msg)), ptr(hsOut[:]), uint32(len(hsOut)))
		if j < 0 {
			return fail(string(hsOut[:-j]))
		}
		w := hostProtoEncode(tp, tn, ptr(hsOut[:]), uint32(j), ptr(hsBuf[:]), uint32(len(hsBuf)))
		if w < 0 {
			return fail(string(hsBuf[:-w]))
		}
		o := strconv.AppendInt(out[:0], int64(k), 10)
		o = append(append(o, ' '), hsOut[:j]...)
		return answer(hx(append(o, ' '), hsBuf[:w]))
	}
	return fail("no tool " + name)
}
